package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/deploykitdev/deploykit"
)

var _ deploykit.UserService = (*UserService)(nil)

type UserService struct {
	db *DB
}

func NewUserService(db *DB) *UserService {
	return &UserService{db: db}
}

func (s *UserService) FindUserByID(ctx context.Context, id deploykit.UserID) (*deploykit.User, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	return findUserByID(ctx, tx, id)
}

func (s *UserService) FindUsers(ctx context.Context, filter deploykit.UserFilter) ([]*deploykit.User, int, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, 0, err
	}
	defer tx.Rollback()

	return findUsers(ctx, tx, filter)
}

func (s *UserService) CreateUser(ctx context.Context, user *deploykit.User) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if err := createUser(ctx, tx, user); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *UserService) CreateFirstUser(ctx context.Context, user *deploykit.User) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var exists bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM users)`).Scan(&exists); err != nil {
		return fmt.Errorf("count users: %w", err)
	}
	if exists {
		return deploykit.Errorf(deploykit.EFORBIDDEN, "Registration is closed.")
	}
	if err := createUser(ctx, tx, user); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *UserService) UpdateUser(ctx context.Context, id deploykit.UserID, upd deploykit.UserUpdate) (*deploykit.User, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	user, err := updateUser(ctx, tx, id, upd)
	if err != nil {
		return user, err
	}
	return user, tx.Commit()
}

func (s *UserService) SetUserAvatar(ctx context.Context, id deploykit.UserID, key, url string) (*deploykit.User, string, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, "", err
	}
	defer tx.Rollback()

	user, replaced, err := setUserAvatar(ctx, tx, id, key, url)
	if err != nil {
		return nil, "", err
	}
	if err := tx.Commit(); err != nil {
		return nil, "", err
	}
	return user, replaced, nil
}

func (s *UserService) DeleteUser(ctx context.Context, id deploykit.UserID) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if err := deleteUser(ctx, tx, id); err != nil {
		return err
	}
	return tx.Commit()
}

func createUser(ctx context.Context, tx *Tx, user *deploykit.User) error {
	user.Name = strings.TrimSpace(user.Name)
	user.Email = strings.TrimSpace(user.Email)
	user.CreatedAt = tx.now
	user.UpdatedAt = user.CreatedAt

	if err := user.Validate(); err != nil {
		return err
	}
	user.ID = newID[deploykit.User](tx)

	_, err := tx.ExecContext(ctx, `
		INSERT INTO users (id, name, email, avatar_key, avatar_url, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
	`, nullID(&user.ID), user.Name, user.Email, user.AvatarKey, user.AvatarURL, (*NullTime)(&user.CreatedAt), (*NullTime)(&user.UpdatedAt))
	if isUniqueViolation(err) {
		return deploykit.Taken("email", "This email address already has an account.")
	}
	if err != nil {
		return fmt.Errorf("insert user: %w", err)
	}
	return nil
}

func findUsers(ctx context.Context, tx *Tx, filter deploykit.UserFilter) ([]*deploykit.User, int, error) {
	where, args := []string{"1 = 1"}, []any{}
	if v := filter.ID; v != nil {
		where, args = append(where, "id = ?"), append(args, nullID(v))
	}
	if v := filter.Email; v != nil {
		where, args = append(where, "email = ?"), append(args, *v)
	}

	rows, err := tx.QueryContext(ctx, `
		SELECT id, name, email, avatar_key, avatar_url, created_at, updated_at, COUNT(*) OVER()
		FROM users
		WHERE `+strings.Join(where, " AND ")+`
		ORDER BY id ASC
		`+formatLimitOffset(filter.Limit, filter.Offset),
		args...,
	)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	var users []*deploykit.User
	var n int
	for rows.Next() {
		var user deploykit.User
		if err := rows.Scan(
			nullID(&user.ID),
			&user.Name,
			&user.Email,
			&user.AvatarKey,
			&user.AvatarURL,
			(*NullTime)(&user.CreatedAt),
			(*NullTime)(&user.UpdatedAt),
			&n,
		); err != nil {
			return nil, 0, err
		}
		users = append(users, &user)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	return users, n, nil
}

func findUserByID(ctx context.Context, tx *Tx, id deploykit.UserID) (*deploykit.User, error) {
	users, _, err := findUsers(ctx, tx, deploykit.UserFilter{ID: &id})
	if err != nil {
		return nil, err
	}
	if len(users) == 0 {
		return nil, deploykit.Errorf(deploykit.ENOTFOUND, "User not found.")
	}
	return users[0], nil
}

func updateUser(ctx context.Context, tx *Tx, id deploykit.UserID, upd deploykit.UserUpdate) (*deploykit.User, error) {
	user, err := findUserByID(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if v := upd.Name; v != nil {
		user.Name = strings.TrimSpace(*v)
	}
	if v := upd.Email; v != nil {
		user.Email = strings.TrimSpace(*v)
	}
	user.UpdatedAt = tx.now

	if err := user.Validate(); err != nil {
		return user, err
	}

	_, err = tx.ExecContext(ctx, `
		UPDATE users SET name = ?, email = ?, updated_at = ?
		WHERE id = ?
	`, user.Name, user.Email, (*NullTime)(&user.UpdatedAt), nullID(&user.ID))
	if isUniqueViolation(err) {
		return user, deploykit.Taken("email", "This email address already has an account.")
	}
	if err != nil {
		return user, fmt.Errorf("update user: %w", err)
	}
	return user, nil
}

// setUserAvatar reads the key of the user's avatar and replaces it in
// the one write transaction, so a change racing this one either sees the
// key this one sets or has already set the key this one replaces.
func setUserAvatar(ctx context.Context, tx *Tx, id deploykit.UserID, key, url string) (*deploykit.User, string, error) {
	user, err := findUserByID(ctx, tx, id)
	if err != nil {
		return nil, "", err
	}
	replaced := user.AvatarKey
	user.AvatarKey, user.AvatarURL, user.UpdatedAt = key, url, tx.now

	if _, err := tx.ExecContext(ctx, `
		UPDATE users SET avatar_key = ?, avatar_url = ?, updated_at = ?
		WHERE id = ?
	`, user.AvatarKey, user.AvatarURL, (*NullTime)(&user.UpdatedAt), nullID(&user.ID)); err != nil {
		return nil, "", fmt.Errorf("update user avatar: %w", err)
	}
	return user, replaced, nil
}

func deleteUser(ctx context.Context, tx *Tx, id deploykit.UserID) error {
	if _, err := findUserByID(ctx, tx, id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM users WHERE id = ?`, nullID(&id)); err != nil {
		return fmt.Errorf("delete user: %w", err)
	}
	return nil
}
