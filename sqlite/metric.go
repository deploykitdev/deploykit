package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/deploykitdev/deploykit"
)

var _ deploykit.MetricService = (*MetricService)(nil)

type MetricService struct {
	db *DB
}

func NewMetricService(db *DB) *MetricService {
	return &MetricService{db: db}
}

func (s *MetricService) FindLastMetricMinute(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID) (time.Time, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return time.Time{}, err
	}
	defer tx.Rollback()

	return findLastMetricMinute(ctx, tx, orgID, id)
}

func (s *MetricService) FindMetrics(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID, filter deploykit.MetricFilter) ([]*deploykit.ServerMetrics, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	return findMetrics(ctx, tx, orgID, id, filter)
}

func (s *MetricService) CreateMetricMinutes(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID, minutes []*deploykit.ServerMetrics) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if err := createMetricMinutes(ctx, tx, orgID, id, minutes); err != nil {
		return err
	}
	return tx.Commit()
}

func findLastMetricMinute(ctx context.Context, tx *Tx, orgID deploykit.OrganizationID, id deploykit.ServerID) (time.Time, error) {
	if _, err := findServerByID(ctx, tx, orgID, id); err != nil {
		return time.Time{}, err
	}
	var start sql.NullInt64
	if err := tx.QueryRowContext(ctx, `SELECT MAX(start) FROM server_metric_minutes WHERE server_id = ?`, nullID(&id)).Scan(&start); err != nil {
		return time.Time{}, fmt.Errorf("select last metric minute: %w", err)
	}
	if !start.Valid {
		return time.Time{}, nil
	}
	return time.Unix(start.Int64, 0).UTC(), nil
}

func findMetrics(ctx context.Context, tx *Tx, orgID deploykit.OrganizationID, id deploykit.ServerID, filter deploykit.MetricFilter) ([]*deploykit.ServerMetrics, error) {
	if _, err := findServerByID(ctx, tx, orgID, id); err != nil {
		return nil, err
	}
	from, to := filter.From.Truncate(filter.Step), filter.To
	minutes, err := selectMetrics(ctx, tx, metricMinutes, id, from, to)
	if err != nil || filter.Step == time.Minute {
		return minutes, err
	}
	hours, err := selectMetrics(ctx, tx, metricHours, id, from, to)
	if err != nil {
		return nil, err
	}
	return append(hours, deploykit.FoldMetrics(minutes, filter.Step)...), nil
}

func createMetricMinutes(ctx context.Context, tx *Tx, orgID deploykit.OrganizationID, id deploykit.ServerID, minutes []*deploykit.ServerMetrics) error {
	if _, err := findServerByID(ctx, tx, orgID, id); err != nil {
		return err
	}
	if err := insertMetrics(ctx, tx, metricMinutes, id, minutes); err != nil {
		return err
	}
	return foldOldMetricMinutes(ctx, tx, id)
}

func foldOldMetricMinutes(ctx context.Context, tx *Tx, id deploykit.ServerID) error {
	oldest := deploykit.OldestMetricMinute(tx.now)
	old, err := selectMetrics(ctx, tx, metricMinutes, id, time.Unix(0, 0), oldest)
	if err != nil || len(old) == 0 {
		return err
	}
	if err := insertMetrics(ctx, tx, metricHours, id, deploykit.FoldMetrics(old, time.Hour)); err != nil {
		return err
	}
	if err := deleteMetricsBefore(ctx, tx, metricMinutes, id, oldest); err != nil {
		return err
	}
	return deleteMetricsBefore(ctx, tx, metricHours, id, deploykit.OldestMetricHour(tx.now))
}

type metricTable string

const (
	metricMinutes metricTable = "server_metric_minutes"
	metricHours   metricTable = "server_metric_hours"
)

const metricColumns = `start, samples, cores, cpu, cpu_peak, memory_used, memory_peak, memory_total, disk_used, disk_total,
	network_in, network_in_peak, network_out, network_out_peak`

func selectMetrics(ctx context.Context, tx *Tx, table metricTable, id deploykit.ServerID, from, to time.Time) ([]*deploykit.ServerMetrics, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT `+metricColumns+`
		FROM `+string(table)+`
		WHERE server_id = ? AND start >= ? AND start < ?
		ORDER BY start ASC
	`, nullID(&id), from.Unix(), to.Unix())
	if err != nil {
		return nil, fmt.Errorf("select %s: %w", table, err)
	}
	defer rows.Close()

	var metrics []*deploykit.ServerMetrics
	for rows.Next() {
		var m deploykit.ServerMetrics
		var start int64
		if err := rows.Scan(
			&start,
			&m.Samples,
			&m.Cores,
			&m.CPU,
			&m.CPUPeak,
			&m.MemoryUsed,
			&m.MemoryPeak,
			&m.MemoryTotal,
			&m.DiskUsed,
			&m.DiskTotal,
			&m.NetworkInPerSecond,
			&m.NetworkInPerSecondPeak,
			&m.NetworkOutPerSecond,
			&m.NetworkOutPerSecondPeak,
		); err != nil {
			return nil, err
		}
		m.Time = time.Unix(start, 0).UTC()
		metrics = append(metrics, &m)
	}
	return metrics, rows.Err()
}

func insertMetrics(ctx context.Context, tx *Tx, table metricTable, id deploykit.ServerID, metrics []*deploykit.ServerMetrics) error {
	for _, m := range metrics {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO `+string(table)+` (server_id, `+metricColumns+`)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT DO NOTHING
		`,
			nullID(&id),
			m.Time.Unix(),
			m.Samples,
			m.Cores,
			m.CPU,
			m.CPUPeak,
			m.MemoryUsed,
			m.MemoryPeak,
			m.MemoryTotal,
			m.DiskUsed,
			m.DiskTotal,
			m.NetworkInPerSecond,
			m.NetworkInPerSecondPeak,
			m.NetworkOutPerSecond,
			m.NetworkOutPerSecondPeak,
		); err != nil {
			return fmt.Errorf("insert %s: %w", table, err)
		}
	}
	return nil
}

func deleteMetricsBefore(ctx context.Context, tx *Tx, table metricTable, id deploykit.ServerID, before time.Time) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM `+string(table)+` WHERE server_id = ? AND start < ?`, nullID(&id), before.Unix()); err != nil {
		return fmt.Errorf("delete %s: %w", table, err)
	}
	return nil
}
