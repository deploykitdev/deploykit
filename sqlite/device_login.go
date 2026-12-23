package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/deploykitdev/deploykit"
)

var _ deploykit.DeviceLoginService = (*DeviceLoginService)(nil)

type DeviceLoginService struct {
	db *DB
}

func NewDeviceLoginService(db *DB) *DeviceLoginService {
	return &DeviceLoginService{db: db}
}

func (s *DeviceLoginService) CreateDeviceLogin(ctx context.Context, login *deploykit.DeviceLogin) (secret, code string, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", "", err
	}
	defer tx.Rollback()

	secret, code, err = createDeviceLogin(ctx, tx, login)
	if err != nil {
		return "", "", err
	}
	return secret, code, tx.Commit()
}

func (s *DeviceLoginService) FindPendingDeviceLogin(ctx context.Context, code string) (*deploykit.DeviceLogin, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	return findPendingDeviceLogin(ctx, tx, code)
}

func (s *DeviceLoginService) ApproveDeviceLogin(ctx context.Context, userID deploykit.UserID, code string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if err := approveDeviceLogin(ctx, tx, userID, code); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *DeviceLoginService) RefuseDeviceLogin(ctx context.Context, code string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	login, err := findPendingDeviceLogin(ctx, tx, code)
	if err != nil {
		return err
	}
	if err := deleteDeviceLogin(ctx, tx, login.ID); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *DeviceLoginService) CollectDeviceLogin(ctx context.Context, secret string) (deploykit.DeviceLoginResult, error) {
	approved, err := s.isApproved(ctx, secret)
	if err != nil || !approved {
		return deploykit.DeviceLoginResult{}, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return deploykit.DeviceLoginResult{}, err
	}
	defer tx.Rollback()

	result, err := collectDeviceLogin(ctx, tx, secret)
	if err != nil {
		return deploykit.DeviceLoginResult{}, err
	}
	return result, tx.Commit()
}

func (s *DeviceLoginService) isApproved(ctx context.Context, secret string) (bool, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return false, err
	}
	defer tx.Rollback()

	login, err := findDeviceLoginBySecret(ctx, tx, secret)
	if err != nil {
		return false, err
	}
	return !login.ApprovedBy.IsZero(), nil
}

var (
	errDeviceCodeNotFound  = deploykit.Errorf(deploykit.ENOTFOUND, "That code isn't right, has expired or was already used.")
	errDeviceLoginNotFound = deploykit.Errorf(deploykit.ENOTFOUND, "This login was refused or has expired. Log in again.")
)

func createDeviceLogin(ctx context.Context, tx *Tx, login *deploykit.DeviceLogin) (secret, code string, err error) {
	login.Name = strings.TrimSpace(login.Name)
	if err := login.Validate(); err != nil {
		return "", "", err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM device_logins WHERE expires_at <= ?`, (*NullTime)(&tx.now)); err != nil {
		return "", "", fmt.Errorf("delete expired device logins: %w", err)
	}
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM device_logins`).Scan(&n); err != nil {
		return "", "", fmt.Errorf("count device logins: %w", err)
	}
	if n >= deploykit.MaxPendingDeviceLogins {
		return "", "", deploykit.TooManyRequests(time.Minute)
	}

	login.ID = newID[deploykit.DeviceLogin](tx)
	login.CreatedAt = tx.now
	login.ExpiresAt = tx.now.Add(deploykit.DeviceLoginLifetime)
	secret, code = deploykit.NewDeviceLoginSecret(), deploykit.NewDeviceCode()
	codeHash, _ := deploykit.HashDeviceCode(code)
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO device_logins (id, secret_hash, code_hash, name, client, approved_by, created_at, expires_at)
		VALUES (?, ?, ?, ?, ?, NULL, ?, ?)
	`,
		nullID(&login.ID),
		deploykit.HashToken(secret),
		codeHash,
		login.Name,
		login.Client,
		(*NullTime)(&login.CreatedAt),
		(*NullTime)(&login.ExpiresAt),
	); err != nil {
		return "", "", fmt.Errorf("insert device login: %w", err)
	}
	return secret, code, nil
}

func findPendingDeviceLogin(ctx context.Context, tx *Tx, code string) (*deploykit.DeviceLogin, error) {
	hash, ok := deploykit.HashDeviceCode(code)
	if !ok {
		return nil, errDeviceCodeNotFound
	}
	login, err := findDeviceLogin(ctx, tx, "code_hash = ? AND approved_by IS NULL", hash)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errDeviceCodeNotFound
	}
	return login, err
}

func findDeviceLoginBySecret(ctx context.Context, tx *Tx, secret string) (*deploykit.DeviceLogin, error) {
	if len(secret) != deploykit.DeviceLoginSecretLen {
		return nil, errDeviceLoginNotFound
	}
	login, err := findDeviceLogin(ctx, tx, "secret_hash = ?", deploykit.HashToken(secret))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errDeviceLoginNotFound
	}
	return login, err
}

func findDeviceLogin(ctx context.Context, tx *Tx, where, arg string) (*deploykit.DeviceLogin, error) {
	var login deploykit.DeviceLogin
	err := tx.QueryRowContext(ctx, `
		SELECT id, name, client, approved_by, created_at, expires_at
		FROM device_logins
		WHERE expires_at > ? AND `+where,
		(*NullTime)(&tx.now), arg,
	).Scan(
		nullID(&login.ID),
		&login.Name,
		&login.Client,
		nullID(&login.ApprovedBy),
		(*NullTime)(&login.CreatedAt),
		(*NullTime)(&login.ExpiresAt),
	)
	if err != nil {
		return nil, fmt.Errorf("select device login: %w", err)
	}
	return &login, nil
}

func approveDeviceLogin(ctx context.Context, tx *Tx, userID deploykit.UserID, code string) error {
	login, err := findPendingDeviceLogin(ctx, tx, code)
	if err != nil {
		return err
	}
	if _, err := findUserByID(ctx, tx, userID); err != nil {
		return err
	}
	if err := checkAccessTokenRoom(ctx, tx, userID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE device_logins SET approved_by = ? WHERE id = ?`, nullID(&userID), nullID(&login.ID)); err != nil {
		return fmt.Errorf("approve device login: %w", err)
	}
	return nil
}

func collectDeviceLogin(ctx context.Context, tx *Tx, secret string) (deploykit.DeviceLoginResult, error) {
	login, err := findDeviceLoginBySecret(ctx, tx, secret)
	if err != nil {
		return deploykit.DeviceLoginResult{}, err
	}
	if err := deleteDeviceLogin(ctx, tx, login.ID); err != nil {
		return deploykit.DeviceLoginResult{}, err
	}
	token := &deploykit.AccessToken{
		UserID:    login.ApprovedBy,
		Name:      login.Name,
		ExpiresAt: tx.now.Add(deploykit.DeviceLoginTokenLifetime),
	}
	tokenSecret, err := createAccessToken(ctx, tx, token)
	if err != nil {
		return deploykit.DeviceLoginResult{}, err
	}
	return deploykit.DeviceLoginResult{Token: token, Secret: tokenSecret}, nil
}

func deleteDeviceLogin(ctx context.Context, tx *Tx, id deploykit.DeviceLoginID) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM device_logins WHERE id = ?`, nullID(&id)); err != nil {
		return fmt.Errorf("delete device login: %w", err)
	}
	return nil
}
