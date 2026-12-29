package sqlite_test

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/internal/sqlitetest"
	"github.com/deploykitdev/deploykit/sqlite"
)

var metricNoon = time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)

func metricMinute(at time.Time, cpu float64) *deploykit.ServerMetrics {
	return &deploykit.ServerMetrics{
		Time: at, Samples: 30, Cores: 4, CPU: cpu, CPUPeak: cpu,
		MemoryUsed: 5 << 30, MemoryPeak: 6 << 30, MemoryTotal: 8 << 30,
		DiskUsed: 98 << 30, DiskTotal: 160 << 30,
		NetworkInPerSecond: 1, NetworkInPerSecondPeak: 2, NetworkOutPerSecond: 3, NetworkOutPerSecondPeak: 4,
	}
}

func mustCreateMetrics(tb testing.TB, s *sqlite.MetricService, server *deploykit.Server, minutes ...*deploykit.ServerMetrics) {
	tb.Helper()
	if err := s.CreateMetricMinutes(context.Background(), server.OrganizationID, server.ID, minutes); err != nil {
		tb.Fatal(err)
	}
}

func mustFindMetrics(tb testing.TB, s *sqlite.MetricService, server *deploykit.Server, from, to time.Time, step time.Duration) []*deploykit.ServerMetrics {
	tb.Helper()
	got, err := s.FindMetrics(context.Background(), server.OrganizationID, server.ID, deploykit.MetricFilter{From: from, To: to, Step: step})
	if err != nil {
		tb.Fatal(err)
	}
	return got
}

func mustMetricServer(tb testing.TB) (*sqlite.DB, *sqlite.MetricService, *deploykit.Server) {
	tb.Helper()
	db := sqlitetest.MustOpenDB(tb)
	org, conn := mustOrganizationWithConnection(tb, db, "jo@example.com")
	server := mustServer(tb, db, org.ID, conn.ID, "web-1")
	db.Now = func() time.Time { return metricNoon }
	return db, sqlite.NewMetricService(db), server
}

func TestMetricService_CreateMetricMinutes(t *testing.T) {
	t.Parallel()

	t.Run("OK", func(t *testing.T) {
		_, s, server := mustMetricServer(t)
		if last, err := s.FindLastMetricMinute(context.Background(), server.OrganizationID, server.ID); err != nil || !last.IsZero() {
			t.Fatalf("last=%s, %v; want none yet", last, err)
		}
		a, b := metricMinute(metricNoon.Add(-3*time.Minute), 0.25), metricMinute(metricNoon.Add(-time.Minute), 1)
		mustCreateMetrics(t, s, server, a, b)

		if got := mustFindMetrics(t, s, server, a.Time, metricNoon, time.Minute); !reflect.DeepEqual(got, []*deploykit.ServerMetrics{a, b}) {
			t.Fatalf("got %d minutes, want both as they were, and none for the one missing between", len(got))
		}
		if got := mustFindMetrics(t, s, server, a.Time, b.Time, time.Minute); len(got) != 1 {
			t.Fatalf("got %d minutes, want To left out", len(got))
		}
		if last, err := s.FindLastMetricMinute(context.Background(), server.OrganizationID, server.ID); err != nil || !last.Equal(b.Time) {
			t.Fatalf("last=%s, %v; want %s", last, err, b.Time)
		}
	})

	t.Run("KeepsTheFirstOfAMinute", func(t *testing.T) {
		db, s, server := mustMetricServer(t)
		at := metricNoon.Add(-time.Minute)
		mustCreateMetrics(t, s, server, metricMinute(at, 0.25))
		mustCreateMetrics(t, s, server, metricMinute(at, 0.75), metricMinute(metricNoon, 0.5))
		if got := mustFindMetrics(t, s, server, at, metricNoon, time.Minute); len(got) != 1 || got[0].CPU != 0.25 {
			t.Fatalf("got %+v, want the first write", got)
		}
		if n := sqlitetest.MustCountRows(t, db, "server_metric_minutes"); n != 2 {
			t.Fatalf("minutes=%d, want 2", n)
		}
	})

	t.Run("FoldsOldMinutesIntoHours", func(t *testing.T) {
		db, s, server := mustMetricServer(t)
		hour := metricNoon.Add(-7 * 24 * time.Hour)
		mustCreateMetrics(t, s, server, metricMinute(hour, 0.2), metricMinute(hour.Add(59*time.Minute), 0.4), metricMinute(hour.Add(time.Hour), 0.8))
		if n := sqlitetest.MustCountRows(t, db, "server_metric_hours"); n != 0 {
			t.Fatalf("hours=%d while every minute is kept, want 0", n)
		}
		before := mustFindMetrics(t, s, server, hour, metricNoon, time.Hour)

		db.Now = func() time.Time { return metricNoon.Add(59 * time.Minute) }
		mustCreateMetrics(t, s, server)
		if n := sqlitetest.MustCountRows(t, db, "server_metric_minutes"); n != 3 {
			t.Fatalf("minutes=%d within the hour, want all 3", n)
		}

		db.Now = func() time.Time { return metricNoon.Add(time.Hour) }
		mustCreateMetrics(t, s, server)
		if n := sqlitetest.MustCountRows(t, db, "server_metric_minutes"); n != 1 {
			t.Fatalf("minutes=%d, want the 1 younger than a week", n)
		}
		after := mustFindMetrics(t, s, server, hour, metricNoon, time.Hour)
		if len(after) != 2 || after[0].Samples != 60 || after[0].CPU != 0.3 || after[0].CPUPeak != 0.4 || !reflect.DeepEqual(before, after) {
			t.Fatalf("hours before %+v and after %+v, want the same two", before, after)
		}

		db.Now = func() time.Time { return hour.Add(366 * 24 * time.Hour) }
		mustCreateMetrics(t, s, server)
		if got := mustFindMetrics(t, s, server, hour, db.Now(), time.Hour); len(got) != 0 {
			t.Fatalf("got %d hours older than a year, want none", len(got))
		}
	})

	t.Run("LeavesOtherServersAlone", func(t *testing.T) {
		db, s, server := mustMetricServer(t)
		other := mustBroughtServer(t, db, server.OrganizationID, "web-2", []byte("n"), metricNoon)
		old, recent := metricNoon.Add(-8*24*time.Hour), metricNoon.Add(-time.Minute)
		otherMinute := metricMinute(old, 0.5)
		db.Now = func() time.Time { return old.Add(time.Minute) }
		mustCreateMetrics(t, s, other, otherMinute)
		db.Now = func() time.Time { return metricNoon }
		mustCreateMetrics(t, s, server, metricMinute(old, 0.9), metricMinute(recent, 0.9))

		if n := sqlitetest.MustCountRows(t, db, "server_metric_minutes"); n != 2 {
			t.Errorf("minutes=%d, want the server's recent one and the other's old one", n)
		}
		if last, err := s.FindLastMetricMinute(context.Background(), other.OrganizationID, other.ID); err != nil || !last.Equal(old) {
			t.Errorf("other's last=%s, %v; want %s", last, err, old)
		}
		if got := mustFindMetrics(t, s, other, old, metricNoon, time.Minute); !reflect.DeepEqual(got, []*deploykit.ServerMetrics{otherMinute}) {
			t.Errorf("got %d minutes of the other, want its own 1", len(got))
		}

		mustCreateMetrics(t, s, other)
		if got := mustFindMetrics(t, s, other, old, metricNoon, time.Hour); len(got) != 1 || got[0].CPU != 0.5 {
			t.Errorf("got %d hours of the other, want its own 1", len(got))
		}
		db.Now = func() time.Time { return old.Add(366 * 24 * time.Hour) }
		mustCreateMetrics(t, s, server)
		if n := sqlitetest.MustCountRows(t, db, "server_metric_hours"); n != 2 {
			t.Errorf("hours=%d, want the server's recent one and the other's old one", n)
		}
	})

	t.Run("ErrServerNotFound", func(t *testing.T) {
		db, s, server := mustMetricServer(t)
		other, _ := mustOrganizationWithConnection(t, db, "bo@example.com")
		ctx := context.Background()
		kept := metricMinute(metricNoon.Add(-time.Minute), 0.5)
		mustCreateMetrics(t, s, server, kept)
		for _, orgID := range []deploykit.OrganizationID{other.ID, {}} {
			_, lastErr := s.FindLastMetricMinute(ctx, orgID, server.ID)
			_, findErr := s.FindMetrics(ctx, orgID, server.ID, deploykit.MetricFilter{From: kept.Time, To: metricNoon, Step: time.Minute})
			createErr := s.CreateMetricMinutes(ctx, orgID, server.ID, []*deploykit.ServerMetrics{metricMinute(metricNoon, 1)})
			for _, err := range []error{lastErr, findErr, createErr} {
				if deploykit.ErrorCode(err) != deploykit.ENOTFOUND {
					t.Fatalf("org %q: err=%v, want ENOTFOUND", orgID, err)
				}
			}
		}
		if n := sqlitetest.MustCountRows(t, db, "server_metric_minutes"); n != 1 {
			t.Fatalf("minutes=%d, want the server's own 1", n)
		}
	})

	t.Run("DeletedWithTheirServer", func(t *testing.T) {
		db, s, server := mustMetricServer(t)
		mustCreateMetrics(t, s, server, metricMinute(metricNoon.Add(-8*24*time.Hour), 0.5), metricMinute(metricNoon, 0.5))
		if m, h := sqlitetest.MustCountRows(t, db, "server_metric_minutes"), sqlitetest.MustCountRows(t, db, "server_metric_hours"); m != 1 || h != 1 {
			t.Fatalf("minutes=%d hours=%d, want 1 of each", m, h)
		}
		if err := sqlite.NewServerService(db).DeleteServer(context.Background(), server.OrganizationID, server.ID, server.Status); err != nil {
			t.Fatal(err)
		}
		if m, h := sqlitetest.MustCountRows(t, db, "server_metric_minutes"), sqlitetest.MustCountRows(t, db, "server_metric_hours"); m != 0 || h != 0 {
			t.Fatalf("minutes=%d hours=%d, want none", m, h)
		}
	})
}
