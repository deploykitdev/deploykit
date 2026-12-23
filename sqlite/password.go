package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/deploykitdev/deploykit"
)

var _ deploykit.PasswordService = (*PasswordService)(nil)

type PasswordService struct {
	db *DB
}

func NewPasswordService(db *DB) *PasswordService {
	return &PasswordService{db: db}
}

func (s *PasswordService) FindPasswordHash(ctx context.Context, userID deploykit.UserID) (string, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return "", err
	}
	defer tx.Rollback()

	return findPasswordHash(ctx, tx, userID)
}

func (s *PasswordService) SetPasswordHash(ctx context.Context, userID deploykit.UserID, hash string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if err := setPasswordHash(ctx, tx, userID, hash); err != nil {
		return err
	}
	return tx.Commit()
}

func findPasswordHash(ctx context.Context, tx *Tx, userID deploykit.UserID) (string, error) {
	var hash string
	err := tx.QueryRowContext(ctx, `SELECT hash FROM passwords WHERE user_id = ?`, nullID(&userID)).Scan(&hash)
	if errors.Is(err, sql.ErrNoRows) {
		return "", deploykit.Errorf(deploykit.ENOTFOUND, "Password not found.")
	}
	if err != nil {
		return "", fmt.Errorf("select password: %w", err)
	}
	return hash, nil
}

func setPasswordHash(ctx context.Context, tx *Tx, userID deploykit.UserID, hash string) error {
	if _, err := findUserByID(ctx, tx, userID); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `
		INSERT INTO passwords (user_id, hash, updated_at) VALUES (?, ?, ?)
		ON CONFLICT (user_id) DO UPDATE SET hash = excluded.hash, updated_at = excluded.updated_at
	`, nullID(&userID), hash, (*NullTime)(&tx.now))
	if err != nil {
		return fmt.Errorf("upsert password: %w", err)
	}
	return nil
}
