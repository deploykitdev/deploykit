package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/deploykitdev/deploykit"
)

var _ deploykit.AccessTokenService = (*AccessTokenService)(nil)

type AccessTokenService struct {
	db *DB
}

func NewAccessTokenService(db *DB) *AccessTokenService {
	return &AccessTokenService{db: db}
}

func (s *AccessTokenService) CreateAccessToken(ctx context.Context, token *deploykit.AccessToken) (string, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()

	secret, err := createAccessToken(ctx, tx, token)
	if err != nil {
		return "", err
	}
	return secret, tx.Commit()
}

// It runs on the read pool, so authenticating a request never waits for
// the writer.
func (s *AccessTokenService) FindAccessTokenBySecret(ctx context.Context, secret string) (*deploykit.AccessToken, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	token, err := findAccessTokenBySecret(ctx, tx, secret)
	if err != nil {
		return nil, err
	}
	if token.User, err = findUserByID(ctx, tx, token.UserID); err != nil {
		return nil, err
	}
	return token, nil
}

func (s *AccessTokenService) FindAccessTokens(ctx context.Context, userID deploykit.UserID, filter deploykit.AccessTokenFilter) ([]*deploykit.AccessToken, int, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, 0, err
	}
	defer tx.Rollback()

	return findAccessTokens(ctx, tx, []string{"user_id = ?"}, []any{nullID(&userID)}, filter)
}

func (s *AccessTokenService) TouchAccessToken(ctx context.Context, token *deploykit.AccessToken) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	usedAt, err := touchAccessToken(ctx, tx, token.ID)
	if err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	token.UsedAt = usedAt
	return nil
}

func (s *AccessTokenService) DeleteAccessToken(ctx context.Context, userID deploykit.UserID, id deploykit.AccessTokenID) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if err := deleteAccessToken(ctx, tx, userID, id); err != nil {
		return err
	}
	return tx.Commit()
}

var errAccessTokenNotFound = deploykit.Errorf(deploykit.ENOTFOUND, "Token not found.")

// The count and the insert share the write transaction, so two racing
// creations can't both take the last place.
func createAccessToken(ctx context.Context, tx *Tx, token *deploykit.AccessToken) (string, error) {
	token.Name = strings.TrimSpace(token.Name)
	if err := token.Validate(tx.now); err != nil {
		return "", err
	}
	if _, err := findUserByID(ctx, tx, token.UserID); err != nil {
		return "", err
	}
	if err := checkAccessTokenRoom(ctx, tx, token.UserID); err != nil {
		return "", err
	}

	token.ID = newID[deploykit.AccessToken](tx)
	token.CreatedAt = tx.now
	token.ExpiresAt = storedTime(token.ExpiresAt)
	secret, hint := deploykit.NewAccessTokenSecret()
	token.Hint = hint
	_, err := tx.ExecContext(ctx, `
		INSERT INTO access_tokens (id, user_id, secret_hash, name, hint, created_at, used_at, expires_at)
		VALUES (?, ?, ?, ?, ?, ?, NULL, ?)
	`,
		nullID(&token.ID),
		nullID(&token.UserID),
		deploykit.HashToken(secret),
		token.Name,
		token.Hint,
		(*NullTime)(&token.CreatedAt),
		(*NullTime)(&token.ExpiresAt),
	)
	if err != nil {
		return "", fmt.Errorf("insert access token: %w", err)
	}
	return secret, nil
}

func checkAccessTokenRoom(ctx context.Context, tx *Tx, userID deploykit.UserID) error {
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM access_tokens WHERE user_id = ?`, nullID(&userID)).Scan(&n); err != nil {
		return fmt.Errorf("count access tokens: %w", err)
	}
	if n >= deploykit.MaxAccessTokens {
		return deploykit.Errorf(deploykit.ECONFLICT, "You have as many tokens as you can. Delete one first.")
	}
	return nil
}

func findAccessTokens(ctx context.Context, tx *Tx, where []string, args []any, filter deploykit.AccessTokenFilter) ([]*deploykit.AccessToken, int, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT id, user_id, name, hint, created_at, used_at, expires_at, COUNT(*) OVER()
		FROM access_tokens
		WHERE `+strings.Join(where, " AND ")+`
		ORDER BY id DESC
		`+formatLimitOffset(filter.Limit, filter.Offset),
		args...,
	)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	var tokens []*deploykit.AccessToken
	var n int
	for rows.Next() {
		var token deploykit.AccessToken
		if err := rows.Scan(
			nullID(&token.ID),
			nullID(&token.UserID),
			&token.Name,
			&token.Hint,
			(*NullTime)(&token.CreatedAt),
			(*NullTime)(&token.UsedAt),
			(*NullTime)(&token.ExpiresAt),
			&n,
		); err != nil {
			return nil, 0, err
		}
		tokens = append(tokens, &token)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	return tokens, n, nil
}

func findAccessTokenBySecret(ctx context.Context, tx *Tx, secret string) (*deploykit.AccessToken, error) {
	tokens, _, err := findAccessTokens(ctx, tx,
		[]string{"secret_hash = ?", "(expires_at IS NULL OR expires_at > ?)"},
		[]any{deploykit.HashToken(secret), (*NullTime)(&tx.now)},
		deploykit.AccessTokenFilter{})
	if err != nil {
		return nil, fmt.Errorf("select access token: %w", err)
	}
	if len(tokens) == 0 {
		return nil, errAccessTokenNotFound
	}
	return tokens[0], nil
}

func touchAccessToken(ctx context.Context, tx *Tx, id deploykit.AccessTokenID) (time.Time, error) {
	result, err := tx.ExecContext(ctx, `
		UPDATE access_tokens SET used_at = ?
		WHERE id = ? AND (expires_at IS NULL OR expires_at > ?)
	`, (*NullTime)(&tx.now), nullID(&id), (*NullTime)(&tx.now))
	if err != nil {
		return time.Time{}, fmt.Errorf("touch access token: %w", err)
	}
	n, err := result.RowsAffected()
	if err != nil {
		return time.Time{}, err
	}
	if n == 0 {
		return time.Time{}, errAccessTokenNotFound
	}
	return tx.now, nil
}

func deleteAccessToken(ctx context.Context, tx *Tx, userID deploykit.UserID, id deploykit.AccessTokenID) error {
	result, err := tx.ExecContext(ctx, `DELETE FROM access_tokens WHERE id = ? AND user_id = ?`, nullID(&id), nullID(&userID))
	if err != nil {
		return fmt.Errorf("delete access token: %w", err)
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return errAccessTokenNotFound
	}
	return nil
}
