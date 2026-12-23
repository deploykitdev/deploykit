package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/deploykitdev/deploykit"
)

var _ deploykit.SessionService = (*SessionService)(nil)

type SessionService struct {
	db *DB
}

func NewSessionService(db *DB) *SessionService {
	return &SessionService{db: db}
}

func (s *SessionService) CreateSession(ctx context.Context, session *deploykit.Session) (string, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()

	token, err := createSession(ctx, tx, session)
	if err != nil {
		return "", err
	}
	return token, tx.Commit()
}

// It runs on the read pool, so finding the session that authenticates a
// request never waits for the writer; TouchSession, which writes, is
// needed only every SessionActiveInterval.
func (s *SessionService) FindSessionByToken(ctx context.Context, token string) (*deploykit.Session, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	session, err := findSessionByToken(ctx, tx, token)
	if err != nil {
		return nil, err
	}
	if session.User, err = findUserByID(ctx, tx, session.UserID); err != nil {
		return nil, err
	}
	return session, nil
}

func (s *SessionService) FindSessions(ctx context.Context, userID deploykit.UserID, filter deploykit.SessionFilter) ([]*deploykit.Session, int, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, 0, err
	}
	defer tx.Rollback()

	return findSessions(ctx, tx, []string{"user_id = ?", "expires_at > ?"}, []any{nullID(&userID), (*NullTime)(&tx.now)}, filter)
}

func (s *SessionService) TouchSession(ctx context.Context, session *deploykit.Session) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if err := touchSession(ctx, tx, session); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *SessionService) ConfirmSession(ctx context.Context, session *deploykit.Session) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if err := confirmSession(ctx, tx, session); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *SessionService) DeleteSession(ctx context.Context, userID deploykit.UserID, id deploykit.SessionID) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if err := deleteSession(ctx, tx, userID, id); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *SessionService) DeleteUserSessions(ctx context.Context, userID deploykit.UserID, except deploykit.SessionID) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if err := deleteUserSessions(ctx, tx, userID, except); err != nil {
		return err
	}
	return tx.Commit()
}

func createSession(ctx context.Context, tx *Tx, session *deploykit.Session) (string, error) {
	if _, err := findUserByID(ctx, tx, session.UserID); err != nil {
		return "", err
	}
	session.ID = newID[deploykit.Session](tx)
	session.UserAgent = truncate(session.UserAgent, deploykit.MaxSessionUserAgentLen)
	session.CreatedAt = tx.now
	session.ActiveAt = tx.now
	session.ExpiresAt = tx.now.Add(deploykit.SessionLifetime)
	session.ConfirmedAt = tx.now
	token := deploykit.NewSessionToken()

	_, err := tx.ExecContext(ctx, `
		INSERT INTO sessions (id, user_id, token_hash, client, user_agent, created_at, active_at, expires_at, confirmed_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
	`,
		nullID(&session.ID),
		nullID(&session.UserID),
		deploykit.HashToken(token),
		session.Client,
		session.UserAgent,
		(*NullTime)(&session.CreatedAt),
		(*NullTime)(&session.ActiveAt),
		(*NullTime)(&session.ExpiresAt),
		(*NullTime)(&session.ConfirmedAt),
	)
	if err != nil {
		return "", fmt.Errorf("insert session: %w", err)
	}
	return token, nil
}

func findSessions(ctx context.Context, tx *Tx, where []string, args []any, filter deploykit.SessionFilter) ([]*deploykit.Session, int, error) {
	// Sessions active in the same millisecond keep one order: the newest
	// first, as IDs sort by creation.
	rows, err := tx.QueryContext(ctx, `
		SELECT id, user_id, client, user_agent, created_at, active_at, expires_at, confirmed_at, COUNT(*) OVER()
		FROM sessions
		WHERE `+strings.Join(where, " AND ")+`
		ORDER BY active_at DESC, id DESC
		`+formatLimitOffset(filter.Limit, filter.Offset),
		args...,
	)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	var sessions []*deploykit.Session
	var n int
	for rows.Next() {
		var session deploykit.Session
		if err := rows.Scan(
			nullID(&session.ID),
			nullID(&session.UserID),
			&session.Client,
			&session.UserAgent,
			(*NullTime)(&session.CreatedAt),
			(*NullTime)(&session.ActiveAt),
			(*NullTime)(&session.ExpiresAt),
			(*NullTime)(&session.ConfirmedAt),
			&n,
		); err != nil {
			return nil, 0, err
		}
		sessions = append(sessions, &session)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	return sessions, n, nil
}

func findSessionByToken(ctx context.Context, tx *Tx, token string) (*deploykit.Session, error) {
	sessions, _, err := findSessions(ctx, tx, []string{"token_hash = ?", "expires_at > ?"}, []any{deploykit.HashToken(token), (*NullTime)(&tx.now)}, deploykit.SessionFilter{})
	if err != nil {
		return nil, fmt.Errorf("select session: %w", err)
	}
	if len(sessions) == 0 {
		return nil, deploykit.Errorf(deploykit.ENOTFOUND, "Session not found.")
	}
	return sessions[0], nil
}

func touchSession(ctx context.Context, tx *Tx, session *deploykit.Session) error {
	activeAt, expiresAt := tx.now, tx.now.Add(deploykit.SessionLifetime)
	result, err := tx.ExecContext(ctx, `
		UPDATE sessions SET active_at = ?, expires_at = ?
		WHERE id = ? AND expires_at > ?
	`, (*NullTime)(&activeAt), (*NullTime)(&expiresAt), nullID(&session.ID), (*NullTime)(&tx.now))
	if err != nil {
		return fmt.Errorf("touch session: %w", err)
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return deploykit.Errorf(deploykit.ENOTFOUND, "Session not found.")
	}
	session.ActiveAt, session.ExpiresAt = activeAt, expiresAt
	return nil
}

func confirmSession(ctx context.Context, tx *Tx, session *deploykit.Session) error {
	result, err := tx.ExecContext(ctx, `
		UPDATE sessions SET confirmed_at = ?
		WHERE id = ? AND user_id = ? AND expires_at > ?
	`, (*NullTime)(&tx.now), nullID(&session.ID), nullID(&session.UserID), (*NullTime)(&tx.now))
	if err != nil {
		return fmt.Errorf("confirm session: %w", err)
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return deploykit.Errorf(deploykit.ENOTFOUND, "Session not found.")
	}
	session.ConfirmedAt = tx.now
	return nil
}

func deleteSession(ctx context.Context, tx *Tx, userID deploykit.UserID, id deploykit.SessionID) error {
	result, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE id = ? AND user_id = ?`, nullID(&id), nullID(&userID))
	if err != nil {
		return fmt.Errorf("delete session: %w", err)
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return deploykit.Errorf(deploykit.ENOTFOUND, "Session not found.")
	}
	return nil
}

// The zero
// except goes in as NULL, which no session's id is, so then all go; the
// zero userID, as NULL too, matches no session.
func deleteUserSessions(ctx context.Context, tx *Tx, userID deploykit.UserID, except deploykit.SessionID) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ? AND id IS NOT ?`, nullID(&userID), nullID(&except)); err != nil {
		return fmt.Errorf("delete user sessions: %w", err)
	}
	return nil
}

// truncate cuts s to at most n bytes, without splitting a character.
func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}
