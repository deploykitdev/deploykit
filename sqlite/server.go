package sqlite

import (
	"bytes"
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"net/netip"
	"strings"
	"time"

	"github.com/deploykitdev/deploykit"
)

var (
	_ deploykit.ServerService      = (*ServerService)(nil)
	_ deploykit.ServerAgentService = (*ServerAgentService)(nil)
)

type ServerService struct {
	db *DB
}

func NewServerService(db *DB) *ServerService {
	return &ServerService{db: db}
}

func (s *ServerService) FindServerByID(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID) (*deploykit.Server, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	return findServerByID(ctx, tx, orgID, id)
}

func (s *ServerService) FindServers(ctx context.Context, orgID deploykit.OrganizationID, filter deploykit.ServerFilter) ([]*deploykit.Server, int, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, 0, err
	}
	defer tx.Rollback()

	where, args := []string{"organization_id = ?"}, []any{nullID(&orgID)}
	return findServers(ctx, tx, where, args, filter)
}

func (s *ServerService) FindServersInProgress(ctx context.Context) ([]*deploykit.Server, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	servers, _, err := findServers(ctx, tx,
		[]string{"status IN (?, ?, ?)"},
		[]any{deploykit.ServerCreating, deploykit.ServerStarting, deploykit.ServerDeleting},
		deploykit.ServerFilter{},
	)
	return servers, err
}

func (s *ServerService) CreateServer(ctx context.Context, orgID deploykit.OrganizationID, server *deploykit.Server) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if err := createServer(ctx, tx, orgID, server); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *ServerService) UpdateServer(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID, upd deploykit.ServerUpdate) (*deploykit.Server, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	server, err := updateServer(ctx, tx, orgID, id, upd)
	if err != nil {
		return server, err
	}
	return server, tx.Commit()
}

func (s *ServerService) DeleteServer(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID, status deploykit.ServerStatus) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if err := deleteServer(ctx, tx, orgID, id, status); err != nil {
		return err
	}
	return tx.Commit()
}

func createServer(ctx context.Context, tx *Tx, orgID deploykit.OrganizationID, server *deploykit.Server) error {
	server.OrganizationID = orgID
	server.CreatedAt = tx.now
	server.UpdatedAt = server.CreatedAt
	if server.Status != deploykit.ServerFailed {
		server.Problem = nil
	}

	if err := server.Validate(); err != nil {
		return err
	}
	if !server.ConnectionID.IsZero() {
		if _, err := findConnectionByID(ctx, tx, orgID, server.ConnectionID); err != nil {
			return err
		}
	}
	problem, err := encodeProblem(server.Problem)
	if err != nil {
		return err
	}
	carriers, err := encodeCarriers(server.Carriers)
	if err != nil {
		return err
	}
	pins, err := encodeStrings(server.AgentPins)
	if err != nil {
		return err
	}
	if server.NetworkAddress, err = nextServerAddress(ctx, tx, orgID); err != nil {
		return err
	}
	server.Network = nil
	server.ID = newID[deploykit.Server](tx)

	_, err = tx.ExecContext(ctx, `
		INSERT INTO servers (
			id, organization_id, connection_id, name, region, size, status, cloud_id, ipv4, ipv6, problem, attempts, next_attempt_at,
			ssh_port, listen_port, agent_version, failed_agent_version, connected_at, via, carriers, agent_key, agent_pins, join_nonce, join_expires_at,
			ssh_host_key, security_updates, network_address, created_at, updated_at
		)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`,
		nullID(&server.ID),
		nullID(&server.OrganizationID),
		nullID(&server.ConnectionID),
		server.Name,
		server.Region,
		server.Size,
		server.Status,
		server.CloudID,
		(*nullAddr)(&server.IPv4),
		(*nullAddr)(&server.IPv6),
		problem,
		server.Attempts,
		(*NullTime)(&server.NextAttemptAt),
		server.SSHPort,
		server.ListenPort,
		server.AgentVersion,
		server.FailedAgentVersion,
		(*NullTime)(&server.ConnectedAt),
		server.Via,
		carriers,
		(*nullString)(&server.AgentKey),
		pins,
		nullBytes(server.JoinNonce),
		(*NullTime)(&server.JoinExpiresAt),
		server.SSHHostKey,
		server.SecurityUpdates,
		(*nullAddr)(&server.NetworkAddress),
		(*NullTime)(&server.CreatedAt),
		(*NullTime)(&server.UpdatedAt),
	)
	if isAgentKeyTaken(err) {
		return errAgentKeyTaken
	}
	if isUniqueViolation(err) {
		return deploykit.Taken("name", "Another server in this organization has this name.")
	}
	if err != nil {
		return fmt.Errorf("insert server: %w", err)
	}
	return nil
}

// where is never empty: every caller scopes the read.
func findServers(ctx context.Context, tx *Tx, where []string, args []any, filter deploykit.ServerFilter) ([]*deploykit.Server, int, error) {
	if v := filter.ID; v != nil {
		where, args = append(where, "id = ?"), append(args, nullID(v))
	}
	if v := filter.ConnectionID; v != nil {
		where, args = append(where, "connection_id = ?"), append(args, nullID(v))
	}

	rows, err := tx.QueryContext(ctx, `
		SELECT
			id, organization_id, connection_id, name, region, size, status, cloud_id, ipv4, ipv6, problem, attempts, next_attempt_at,
			ssh_port, listen_port, agent_version, failed_agent_version, connected_at, via, carriers, agent_key, agent_pins, join_nonce, join_expires_at,
			ssh_host_key, security_updates, baseline, network_address, network, network_sighting, created_at, updated_at, COUNT(*) OVER()
		FROM servers
		WHERE `+strings.Join(where, " AND ")+`
		ORDER BY id ASC
		`+formatLimitOffset(filter.Limit, filter.Offset),
		args...,
	)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	var servers []*deploykit.Server
	var n int
	for rows.Next() {
		var server deploykit.Server
		var problem, baseline, network, sighting sql.NullString
		var carriers, pins string
		if err := rows.Scan(
			nullID(&server.ID),
			nullID(&server.OrganizationID),
			nullID(&server.ConnectionID),
			&server.Name,
			&server.Region,
			&server.Size,
			&server.Status,
			&server.CloudID,
			(*nullAddr)(&server.IPv4),
			(*nullAddr)(&server.IPv6),
			&problem,
			&server.Attempts,
			(*NullTime)(&server.NextAttemptAt),
			&server.SSHPort,
			&server.ListenPort,
			&server.AgentVersion,
			&server.FailedAgentVersion,
			(*NullTime)(&server.ConnectedAt),
			&server.Via,
			&carriers,
			(*nullString)(&server.AgentKey),
			&pins,
			&server.JoinNonce,
			(*NullTime)(&server.JoinExpiresAt),
			&server.SSHHostKey,
			&server.SecurityUpdates,
			&baseline,
			(*nullAddr)(&server.NetworkAddress),
			&network,
			&sighting,
			(*NullTime)(&server.CreatedAt),
			(*NullTime)(&server.UpdatedAt),
			&n,
		); err != nil {
			return nil, 0, err
		}
		if server.Problem, err = decodeProblem(problem); err != nil {
			return nil, 0, fmt.Errorf("server %s: %w", server.ID, err)
		}
		if server.Carriers, err = decodeCarriers(carriers); err != nil {
			return nil, 0, fmt.Errorf("server %s: %w", server.ID, err)
		}
		if server.AgentPins, err = decodeStrings(pins); err != nil {
			return nil, 0, fmt.Errorf("server %s: agent pins: %w", server.ID, err)
		}
		if baseline.Valid {
			if err := json.Unmarshal([]byte(baseline.String), &server.Baseline); err != nil {
				return nil, 0, fmt.Errorf("server %s: baseline: %w", server.ID, err)
			}
		}
		if network.Valid {
			if err := json.Unmarshal([]byte(network.String), &server.Network); err != nil {
				return nil, 0, fmt.Errorf("server %s: network: %w", server.ID, err)
			}
		}
		if sighting.Valid {
			if server.NetworkSighting, err = netip.ParseAddrPort(sighting.String); err != nil {
				return nil, 0, fmt.Errorf("server %s: network sighting: %w", server.ID, err)
			}
		}
		servers = append(servers, &server)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	return servers, n, nil
}

func findServerByID(ctx context.Context, tx *Tx, orgID deploykit.OrganizationID, id deploykit.ServerID) (*deploykit.Server, error) {
	servers, _, err := findServers(ctx, tx, []string{"organization_id = ?"}, []any{nullID(&orgID)}, deploykit.ServerFilter{ID: &id})
	if err != nil {
		return nil, err
	}
	if len(servers) == 0 {
		return nil, deploykit.Errorf(deploykit.ENOTFOUND, "Server not found.")
	}
	return servers[0], nil
}

var errStatusChanged = deploykit.Errorf(deploykit.ECONFLICT, "The server's status changed meanwhile. Try again.")

func updateServer(ctx context.Context, tx *Tx, orgID deploykit.OrganizationID, id deploykit.ServerID, upd deploykit.ServerUpdate) (*deploykit.Server, error) {
	server, err := findServerByID(ctx, tx, orgID, id)
	if err != nil {
		return nil, err
	}
	if v := upd.IfStatus; v != nil && *v != server.Status {
		return server, errStatusChanged
	}
	if v := upd.Status; v != nil && *v == deploykit.ServerDeleting && *v != server.Status {
		if err := checkNoApps(ctx, tx, orgID, id); err != nil {
			return server, err
		}
	}
	if v := upd.Status; v != nil && *v != server.Status {
		server.Status = *v
		server.Attempts, server.NextAttemptAt = 0, time.Time{}
	}
	if v := upd.CloudID; v != nil {
		server.CloudID = *v
	}
	if v := upd.IPv4; v != nil {
		server.IPv4 = *v
	}
	if v := upd.IPv6; v != nil {
		server.IPv6 = *v
	}
	if v := upd.Problem; v != nil {
		server.Problem = v
	}
	if server.Status != deploykit.ServerFailed {
		server.Problem = nil
	}
	if v := upd.Attempts; v != nil {
		server.Attempts = *v
	}
	if v := upd.NextAttemptAt; v != nil {
		server.NextAttemptAt = *v
	}
	if v := upd.SSHPort; v != nil {
		server.SSHPort = *v
	}
	if v := upd.ListenPort; v != nil {
		server.ListenPort = *v
	}
	if v := upd.AgentVersion; v != nil {
		server.AgentVersion = *v
	}
	if v := upd.FailedAgentVersion; v != nil {
		server.FailedAgentVersion = *v
	}
	if v := upd.ConnectedAt; v != nil {
		server.ConnectedAt = *v
	}
	if v := upd.Via; v != nil {
		server.Via = *v
	}
	if v := upd.Carriers; v != nil {
		server.Carriers = *v
	}
	if v := upd.AgentPins; v != nil {
		server.AgentPins = *v
	}
	if v := upd.SSHHostKey; v != nil {
		server.SSHHostKey = *v
	}
	if v := upd.SecurityUpdates; v != nil {
		server.SecurityUpdates = *v
	}
	server.UpdatedAt = tx.now

	if err := server.Validate(); err != nil {
		return server, err
	}
	problem, err := encodeProblem(server.Problem)
	if err != nil {
		return server, err
	}
	carriers, err := encodeCarriers(server.Carriers)
	if err != nil {
		return server, err
	}
	pins, err := encodeStrings(server.AgentPins)
	if err != nil {
		return server, err
	}

	if _, err := tx.ExecContext(ctx, `
		UPDATE servers SET
			status = ?, cloud_id = ?, ipv4 = ?, ipv6 = ?, problem = ?, attempts = ?, next_attempt_at = ?,
			ssh_port = ?, listen_port = ?, agent_version = ?, failed_agent_version = ?, connected_at = ?, via = ?, carriers = ?, agent_pins = ?,
			ssh_host_key = ?, security_updates = ?, updated_at = ?
		WHERE id = ? AND organization_id = ?
	`,
		server.Status,
		server.CloudID,
		(*nullAddr)(&server.IPv4),
		(*nullAddr)(&server.IPv6),
		problem,
		server.Attempts,
		(*NullTime)(&server.NextAttemptAt),
		server.SSHPort,
		server.ListenPort,
		server.AgentVersion,
		server.FailedAgentVersion,
		(*NullTime)(&server.ConnectedAt),
		server.Via,
		carriers,
		pins,
		server.SSHHostKey,
		server.SecurityUpdates,
		(*NullTime)(&server.UpdatedAt),
		nullID(&server.ID),
		nullID(&orgID),
	); err != nil {
		return server, fmt.Errorf("update server: %w", err)
	}
	return server, nil
}

func deleteServer(ctx context.Context, tx *Tx, orgID deploykit.OrganizationID, id deploykit.ServerID, status deploykit.ServerStatus) error {
	server, err := findServerByID(ctx, tx, orgID, id)
	if err != nil {
		return err
	}
	if server.Status != status {
		return errStatusChanged
	}
	if err := checkNoApps(ctx, tx, orgID, id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM servers WHERE id = ? AND organization_id = ?`, nullID(&id), nullID(&orgID)); err != nil {
		return fmt.Errorf("delete server: %w", err)
	}
	return nil
}

type storedProblem struct {
	Code   string         `json:"code"`
	Text   deploykit.Text `json:"text"`
	Params map[string]any `json:"params,omitempty"`
}

func newStoredProblem(p *deploykit.Error) *storedProblem {
	if p == nil {
		return nil
	}
	return &storedProblem{Code: p.Code, Text: p.Text, Params: p.Params}
}

func encodeProblem(p *deploykit.Error) (any, error) {
	if p == nil {
		return nil, nil
	}
	buf, err := json.Marshal(newStoredProblem(p))
	if err != nil {
		return nil, fmt.Errorf("encode problem: %w", err)
	}
	return string(buf), nil
}

func decodeProblem(s sql.NullString) (*deploykit.Error, error) {
	if !s.Valid {
		return nil, nil
	}
	var stored storedProblem
	if err := decodeJSON(s.String, &stored); err != nil {
		return nil, fmt.Errorf("decode problem: %w", err)
	}
	return stored.error()
}

func decodeJSON(s string, v any) error {
	dec := json.NewDecoder(strings.NewReader(s))
	dec.UseNumber()
	return dec.Decode(v)
}

func (stored *storedProblem) error() (*deploykit.Error, error) {
	if stored == nil {
		return nil, nil
	}
	p := &deploykit.Error{Code: stored.Code, Text: stored.Text}
	if len(stored.Params) > 0 {
		p.Params = make(deploykit.Params, len(stored.Params))
	}
	for k, v := range stored.Params {
		switch v := v.(type) {
		case json.Number:
			n, err := v.Int64()
			if err != nil {
				return nil, fmt.Errorf("decode problem param %s: %w", k, err)
			}
			p.Params[k] = n
		case string:
			p.Params[k] = deploykit.Verbatim(v)
		default:
			return nil, fmt.Errorf("decode problem param %s: unsupported type %T", k, v)
		}
	}
	return p, nil
}

type storedCarrier struct {
	Carrier   deploykit.Carrier `json:"carrier"`
	Available bool              `json:"available"`
	Problem   *storedProblem    `json:"problem,omitempty"`
}

func encodeCarriers(carriers []deploykit.CarrierStatus) (string, error) {
	stored := make([]storedCarrier, len(carriers))
	for i, c := range carriers {
		stored[i] = storedCarrier{Carrier: c.Carrier, Available: c.Available, Problem: newStoredProblem(c.Problem)}
	}
	buf, err := json.Marshal(stored)
	if err != nil {
		return "", fmt.Errorf("encode carriers: %w", err)
	}
	return string(buf), nil
}

func decodeCarriers(s string) ([]deploykit.CarrierStatus, error) {
	var stored []storedCarrier
	if err := decodeJSON(s, &stored); err != nil {
		return nil, fmt.Errorf("decode carriers: %w", err)
	}
	if len(stored) == 0 {
		return nil, nil
	}
	carriers := make([]deploykit.CarrierStatus, len(stored))
	for i, c := range stored {
		problem, err := c.Problem.error()
		if err != nil {
			return nil, fmt.Errorf("carrier %s: %w", c.Carrier, err)
		}
		carriers[i] = deploykit.CarrierStatus{Carrier: c.Carrier, Available: c.Available, Problem: problem}
	}
	return carriers, nil
}

var errAgentKeyTaken = deploykit.Errorf(deploykit.ECONFLICT, "Another server's agent has this key.")

func isAgentKeyTaken(err error) bool {
	return isUniqueViolation(err) && strings.Contains(err.Error(), "servers.agent_key")
}

// nullAddr converts a netip.Addr to and from a TEXT column, storing the
// zero Addr as NULL.
type nullAddr netip.Addr

func (n *nullAddr) Scan(value any) error {
	var s string
	switch v := value.(type) {
	case nil:
		*n = nullAddr{}
		return nil
	case string:
		s = v
	case []byte:
		s = string(v)
	default:
		return fmt.Errorf("scan address: unsupported type %T", value)
	}
	addr, err := netip.ParseAddr(s)
	if err != nil {
		return fmt.Errorf("scan address: %w", err)
	}
	*n = nullAddr(addr)
	return nil
}

func (n nullAddr) Value() (driver.Value, error) {
	addr := netip.Addr(n)
	if !addr.IsValid() {
		return nil, nil
	}
	return addr.String(), nil
}

type ServerAgentService struct {
	db *DB
}

func NewServerAgentService(db *DB) *ServerAgentService {
	return &ServerAgentService{db: db}
}

func (s *ServerAgentService) FindAgentServer(ctx context.Context, id deploykit.ServerID) (*deploykit.Server, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	servers, _, err := findServers(ctx, tx, []string{"id = ?"}, []any{nullID(&id)}, deploykit.ServerFilter{})
	if err != nil {
		return nil, err
	}
	if len(servers) == 0 {
		return nil, deploykit.Errorf(deploykit.ENOTFOUND, "Server not found.")
	}
	return servers[0], nil
}

func (s *ServerAgentService) FindAgentServers(ctx context.Context, now time.Time) ([]*deploykit.Server, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	servers, _, err := findServers(ctx, tx,
		[]string{"(agent_key IS NOT NULL OR (join_nonce IS NOT NULL AND join_expires_at > ?))"},
		[]any{(*NullTime)(&now)},
		deploykit.ServerFilter{},
	)
	return servers, err
}

func (s *ServerAgentService) EnrollAgent(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID, nonce []byte, key string, now time.Time) (*deploykit.Server, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	server, err := enrollAgent(ctx, tx, orgID, id, nonce, key, now)
	if err != nil {
		return nil, err
	}
	return server, tx.Commit()
}

func (s *ServerAgentService) ReissueJoin(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID, nonce []byte, expires time.Time) (*deploykit.Server, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	server, err := reissueJoin(ctx, tx, orgID, id, nonce, expires)
	if err != nil {
		return nil, err
	}
	return server, tx.Commit()
}

func enrollAgent(ctx context.Context, tx *Tx, orgID deploykit.OrganizationID, id deploykit.ServerID, nonce []byte, key string, now time.Time) (*deploykit.Server, error) {
	result, err := tx.ExecContext(ctx, `
		UPDATE servers SET agent_key = ?, join_nonce = NULL, join_expires_at = NULL, updated_at = ?
		WHERE id = ? AND organization_id = ? AND agent_key IS NULL AND join_nonce = ? AND join_expires_at > ?
	`, key, (*NullTime)(&tx.now), nullID(&id), nullID(&orgID), nullBytes(nonce), (*NullTime)(&now))
	if isAgentKeyTaken(err) {
		return nil, errAgentKeyTaken
	}
	if err != nil {
		return nil, fmt.Errorf("enroll agent: %w", err)
	}
	n, err := result.RowsAffected()
	if err != nil {
		return nil, err
	}

	server, err := findServerByID(ctx, tx, orgID, id)
	if err != nil {
		return nil, err
	}
	if n == 0 {
		if server.AgentKey == "" && len(nonce) > 0 && bytes.Equal(server.JoinNonce, nonce) {
			return nil, deploykit.Errorf(deploykit.ECONFLICT, "This join token has expired.")
		}
		return nil, deploykit.Errorf(deploykit.ECONFLICT, "This join token is no longer valid.")
	}
	return server, nil
}

func reissueJoin(ctx context.Context, tx *Tx, orgID deploykit.OrganizationID, id deploykit.ServerID, nonce []byte, expires time.Time) (*deploykit.Server, error) {
	if _, err := findServerByID(ctx, tx, orgID, id); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE servers SET join_nonce = ?, join_expires_at = ?, agent_key = NULL, baseline = NULL, network = NULL, network_sighting = NULL, updated_at = ?
		WHERE id = ? AND organization_id = ?
	`, nullBytes(nonce), (*NullTime)(&expires), (*NullTime)(&tx.now), nullID(&id), nullID(&orgID)); err != nil {
		return nil, fmt.Errorf("reissue join: %w", err)
	}
	return findServerByID(ctx, tx, orgID, id)
}
