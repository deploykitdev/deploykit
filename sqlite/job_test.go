package sqlite_test

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/internal/sqlitetest"
	"github.com/deploykitdev/deploykit/sqlite"
)

func TestJobService_CreateJob(t *testing.T) {
	t.Parallel()

	t.Run("OK", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		org, conn := mustOrganizationWithConnection(t, db, "jo@example.com")
		server := mustServer(t, db, org.ID, conn.ID, "web-1")
		s := sqlite.NewJobService(db)

		job := &deploykit.Job{ServerID: server.ID, Argv: []string{"docker", "pull", "nginx"}, State: deploykit.JobSucceeded}
		if err := s.CreateJob(ctx, org.ID, job); err != nil {
			t.Fatal(err)
		}
		if job.ID.IsZero() || job.OrganizationID != org.ID || job.State != deploykit.JobRunning || job.CreatedAt.IsZero() {
			t.Fatalf("job=%+v, want ID, organization, running and CreatedAt set", job)
		}
		mustJobUnchanged(t, s, job)
	})

	t.Run("ErrServerNotFound", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		a, _ := mustOrganizationWithConnection(t, db, "jo@example.com")
		b, inB := mustOrganizationWithConnection(t, db, "bo@example.com")
		serverB := mustServer(t, db, b.ID, inB.ID, "web-1")
		s := sqlite.NewJobService(db)

		for _, orgID := range []deploykit.OrganizationID{a.ID, {}} {
			err := s.CreateJob(ctx, orgID, &deploykit.Job{ServerID: serverB.ID, Argv: []string{"true"}})
			if deploykit.ErrorCode(err) != deploykit.ENOTFOUND || deploykit.ErrorMessage(err) != "Server not found." {
				t.Fatalf("org %q: err=%v, want ENOTFOUND, Server not found.", orgID, err)
			}
		}
		if n := sqlitetest.MustCountRows(t, db, "jobs"); n != 0 {
			t.Fatalf("jobs=%d, want none", n)
		}
	})
}

func TestJobService_FindJobByID(t *testing.T) {
	t.Parallel()

	db := sqlitetest.MustOpenDB(t)
	ctx := context.Background()
	a, _ := mustOrganizationWithConnection(t, db, "jo@example.com")
	b, inB := mustOrganizationWithConnection(t, db, "bo@example.com")
	s := sqlite.NewJobService(db)
	jobB := mustJob(t, db, b.ID, mustServer(t, db, b.ID, inB.ID, "web-1").ID)

	for _, orgID := range []deploykit.OrganizationID{a.ID, {}} {
		if got, err := s.FindJobByID(ctx, orgID, jobB.ID); deploykit.ErrorCode(err) != deploykit.ENOTFOUND || got != nil {
			t.Fatalf("org %q: got %+v, %v; want ENOTFOUND", orgID, got, err)
		}
	}
	mustJobUnchanged(t, s, jobB)
}

func TestJobService_FindJobs(t *testing.T) {
	t.Parallel()

	db := sqlitetest.MustOpenDB(t)
	ctx := context.Background()
	a, inA := mustOrganizationWithConnection(t, db, "jo@example.com")
	b, inB := mustOrganizationWithConnection(t, db, "bo@example.com")
	web, data := mustServer(t, db, a.ID, inA.ID, "web-1"), mustServer(t, db, a.ID, inA.ID, "db-1")
	s := sqlite.NewJobService(db)
	first := mustJob(t, db, a.ID, web.ID)
	updates := &deploykit.Job{ServerID: web.ID, Kind: deploykit.JobUpdates, Argv: []string{"true"}}
	if err := s.CreateJob(ctx, a.ID, updates); err != nil {
		t.Fatal(err)
	}
	mustJobUnchanged(t, s, updates)
	updates = mustUpdateJob(t, s, a.ID, updates.ID, deploykit.JobUpdate{State: ptr(deploykit.JobSucceeded)})
	onData := mustJob(t, db, a.ID, data.ID)
	theirs := mustJob(t, db, b.ID, mustServer(t, db, b.ID, inB.ID, "web-1").ID)

	for name, tt := range map[string]struct {
		orgID  deploykit.OrganizationID
		filter deploykit.JobFilter
		want   []deploykit.JobID
		n      int
	}{
		"NewestFirst":          {a.ID, deploykit.JobFilter{}, []deploykit.JobID{onData.ID, updates.ID, first.ID}, 3},
		"Server":               {a.ID, deploykit.JobFilter{ServerID: &web.ID}, []deploykit.JobID{updates.ID, first.ID}, 2},
		"Kind":                 {a.ID, deploykit.JobFilter{Kind: ptr(deploykit.JobUpdates)}, []deploykit.JobID{updates.ID}, 1},
		"State":                {a.ID, deploykit.JobFilter{ServerID: &web.ID, State: ptr(deploykit.JobRunning)}, []deploykit.JobID{first.ID}, 1},
		"Page":                 {a.ID, deploykit.JobFilter{Offset: 1, Limit: 1}, []deploykit.JobID{updates.ID}, 3},
		"AnotherOrganizations": {a.ID, deploykit.JobFilter{ServerID: &theirs.ServerID}, nil, 0},
		"ZeroOrganization":     {deploykit.OrganizationID{}, deploykit.JobFilter{}, nil, 0},
		"ZeroServer":           {a.ID, deploykit.JobFilter{ServerID: &deploykit.ServerID{}}, nil, 0},
	} {
		t.Run(name, func(t *testing.T) {
			jobs, n, err := s.FindJobs(ctx, tt.orgID, tt.filter)
			if err != nil || n != tt.n {
				t.Fatalf("n=%d, %v; want %d", n, err, tt.n)
			}
			mustJobIDs(t, jobs, tt.want...)
		})
	}
}

func TestJobService_FindRunningJobs(t *testing.T) {
	t.Parallel()

	db := sqlitetest.MustOpenDB(t)
	ctx := context.Background()
	a, inA := mustOrganizationWithConnection(t, db, "jo@example.com")
	b, inB := mustOrganizationWithConnection(t, db, "bo@example.com")
	serverA := mustServer(t, db, a.ID, inA.ID, "web-1")
	serverB := mustServer(t, db, b.ID, inB.ID, "web-1")
	s := sqlite.NewJobService(db)
	first := mustJob(t, db, a.ID, serverA.ID)
	second := mustJob(t, db, b.ID, serverB.ID)
	ended := mustJob(t, db, a.ID, serverA.ID)
	mustUpdateJob(t, s, a.ID, ended.ID, deploykit.JobUpdate{State: ptr(deploykit.JobLost)})
	third := mustJob(t, db, a.ID, serverA.ID)

	jobs, err := s.FindRunningJobs(ctx)
	if err != nil {
		t.Fatal(err)
	}
	mustJobIDs(t, jobs, first.ID, second.ID, third.ID)
	if jobs[1].OrganizationID != b.ID {
		t.Fatalf("OrganizationID=%q, want B's", jobs[1].OrganizationID)
	}
}

func TestJobService_UpdateJob(t *testing.T) {
	t.Parallel()

	t.Run("OK", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		org, conn := mustOrganizationWithConnection(t, db, "jo@example.com")
		s := sqlite.NewJobService(db)
		job := mustJob(t, db, org.ID, mustServer(t, db, org.ID, conn.ID, "web-1").ID)

		got := mustUpdateJob(t, s, org.ID, job.ID, deploykit.JobUpdate{AgentKey: ptr("ssh-ed25519 AAAA")})
		if got.AgentKey != "ssh-ed25519 AAAA" || got.Started {
			t.Fatalf("got %+v, want the agent recorded, not yet started", got)
		}
		mustJobUnchanged(t, s, got)
		got = mustUpdateJob(t, s, org.ID, job.ID, deploykit.JobUpdate{Started: ptr(true)})
		mustJobUnchanged(t, s, got)

		ended := job.CreatedAt.Add(time.Minute)
		got = mustUpdateJob(t, s, org.ID, job.ID, deploykit.JobUpdate{State: ptr(deploykit.JobFailed), ExitCode: ptr(2), OutputOmitted: ptr(int64(1024)), EndedAt: &ended})
		if got.State != deploykit.JobFailed || got.ExitCode == nil || *got.ExitCode != 2 || got.OutputOmitted != 1024 || !got.EndedAt.Equal(ended) || !got.Started {
			t.Fatalf("got %+v, want failed with exit code 2", got)
		}
		mustJobUnchanged(t, s, got)
	})

	t.Run("ErrDone", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		org, conn := mustOrganizationWithConnection(t, db, "jo@example.com")
		s := sqlite.NewJobService(db)
		job := mustJob(t, db, org.ID, mustServer(t, db, org.ID, conn.ID, "web-1").ID)
		job = mustUpdateJob(t, s, org.ID, job.ID, deploykit.JobUpdate{State: ptr(deploykit.JobSucceeded), ExitCode: ptr(0)})

		for _, upd := range []deploykit.JobUpdate{
			{State: ptr(deploykit.JobRunning)},
			{State: ptr(deploykit.JobLost)},
			{Started: ptr(true)},
		} {
			got, err := s.UpdateJob(ctx, org.ID, job.ID, upd)
			if deploykit.ErrorCode(err) != deploykit.ECONFLICT || !reflect.DeepEqual(got, job) {
				t.Fatalf("update %+v: got %+v, %v; want ECONFLICT and the job as it is", upd, got, err)
			}
			mustJobUnchanged(t, s, job)
		}
	})

	t.Run("OtherOrganization", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		a, _ := mustOrganizationWithConnection(t, db, "jo@example.com")
		b, inB := mustOrganizationWithConnection(t, db, "bo@example.com")
		s := sqlite.NewJobService(db)
		jobB := mustJob(t, db, b.ID, mustServer(t, db, b.ID, inB.ID, "web-1").ID)

		for _, orgID := range []deploykit.OrganizationID{a.ID, {}} {
			if got, err := s.UpdateJob(ctx, orgID, jobB.ID, deploykit.JobUpdate{State: ptr(deploykit.JobCancelled)}); deploykit.ErrorCode(err) != deploykit.ENOTFOUND || got != nil {
				t.Fatalf("org %q: got %+v, %v; want ENOTFOUND", orgID, got, err)
			}
		}
		mustJobUnchanged(t, s, jobB)
	})
}

func TestJobService_AppendJobOutput(t *testing.T) {
	t.Parallel()

	t.Run("OK", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		org, conn := mustOrganizationWithConnection(t, db, "jo@example.com")
		s := sqlite.NewJobService(db)
		job := mustJob(t, db, org.ID, mustServer(t, db, org.ID, conn.ID, "web-1").ID)

		mustAppendJobOutput(t, s, job, 0, "one\n")
		mustAppendJobOutput(t, s, job, 4, "")
		mustAppendJobOutput(t, s, job, 4, "two\n")
		job.OutputLen = 8
		mustJobUnchanged(t, s, job)
		for offset, want := range map[int64]string{-1: "", 0: "one\ntwo\n", 2: "e\ntwo\n", 4: "two\n", 7: "\n", 8: "", 9: ""} {
			if got, err := s.FindJobOutput(ctx, org.ID, job.ID, offset); err != nil || string(got) != want {
				t.Errorf("from %d: %q, %v; want %q", offset, got, err, want)
			}
		}
	})

	t.Run("PastTheLargestFile", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		org, conn := mustOrganizationWithConnection(t, db, "jo@example.com")
		s := sqlite.NewJobService(db)
		job := mustJob(t, db, org.ID, mustServer(t, db, org.ID, conn.ID, "web-1").ID)
		chunk := strings.Repeat("x", 1<<20)
		for offset := int64(0); offset < deploykit.MaxJobOutput; offset += int64(len(chunk)) {
			mustAppendJobOutput(t, s, job, offset, chunk)
		}
		mustJobOutput(t, s, job, strings.Repeat("x", deploykit.MaxJobOutput))
	})

	t.Run("ErrNotAtItsEnd", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		org, conn := mustOrganizationWithConnection(t, db, "jo@example.com")
		s := sqlite.NewJobService(db)
		job := mustJob(t, db, org.ID, mustServer(t, db, org.ID, conn.ID, "web-1").ID)
		mustAppendJobOutput(t, s, job, 0, "one\n")
		for _, offset := range []int64{0, 3, 5} {
			if err := s.AppendJobOutput(context.Background(), org.ID, job.ID, offset, []byte("two\n")); err == nil {
				t.Errorf("appended at %d of 4 bytes", offset)
			}
		}
		mustJobOutput(t, s, job, "one\n")
	})

	t.Run("ErrDone", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		org, conn := mustOrganizationWithConnection(t, db, "jo@example.com")
		s := sqlite.NewJobService(db)
		job := mustJob(t, db, org.ID, mustServer(t, db, org.ID, conn.ID, "web-1").ID)
		mustAppendJobOutput(t, s, job, 0, "one\n")
		mustUpdateJob(t, s, org.ID, job.ID, deploykit.JobUpdate{State: ptr(deploykit.JobSucceeded)})
		err := s.AppendJobOutput(context.Background(), org.ID, job.ID, 4, []byte("two\n"))
		if deploykit.ErrorCode(err) != deploykit.ECONFLICT {
			t.Fatalf("err=%v, want ECONFLICT", err)
		}
		mustJobOutput(t, s, job, "one\n")
	})

	t.Run("OtherOrganization", func(t *testing.T) {
		db := sqlitetest.MustOpenDB(t)
		ctx := context.Background()
		a, _ := mustOrganizationWithConnection(t, db, "jo@example.com")
		b, inB := mustOrganizationWithConnection(t, db, "bo@example.com")
		s := sqlite.NewJobService(db)
		jobB := mustJob(t, db, b.ID, mustServer(t, db, b.ID, inB.ID, "web-1").ID)
		mustAppendJobOutput(t, s, jobB, 0, "one\n")

		for _, orgID := range []deploykit.OrganizationID{a.ID, {}} {
			if err := s.AppendJobOutput(ctx, orgID, jobB.ID, 4, []byte("two\n")); deploykit.ErrorCode(err) != deploykit.ENOTFOUND {
				t.Errorf("append under org %q: %v, want ENOTFOUND", orgID, err)
			}
			if got, err := s.FindJobOutput(ctx, orgID, jobB.ID, 0); deploykit.ErrorCode(err) != deploykit.ENOTFOUND || got != nil {
				t.Errorf("read under org %q: %q, %v; want ENOTFOUND", orgID, got, err)
			}
		}
		mustJobOutput(t, s, jobB, "one\n")
	})
}

func TestJobService_ServerDeleted(t *testing.T) {
	t.Parallel()

	db := sqlitetest.MustOpenDB(t)
	ctx := context.Background()
	org, conn := mustOrganizationWithConnection(t, db, "jo@example.com")
	server := mustServer(t, db, org.ID, conn.ID, "web-1")
	kept := mustServer(t, db, org.ID, conn.ID, "web-2")
	gone := mustJob(t, db, org.ID, server.ID)
	other := mustJob(t, db, org.ID, kept.ID)
	mustAppendJobOutput(t, sqlite.NewJobService(db), gone, 0, "gone\n")
	mustAppendJobOutput(t, sqlite.NewJobService(db), other, 0, "kept\n")

	if err := sqlite.NewServerService(db).DeleteServer(ctx, org.ID, server.ID, server.Status); err != nil {
		t.Fatal(err)
	}
	jobs, err := sqlite.NewJobService(db).FindRunningJobs(ctx)
	if err != nil {
		t.Fatal(err)
	}
	mustJobIDs(t, jobs, other.ID)
	if n := sqlitetest.MustCountRows(t, db, "job_output"); n != 1 {
		t.Errorf("%d pieces of output are left, want the kept server's 1", n)
	}
}

func TestJobService_ServerOfAnotherOrganization(t *testing.T) {
	t.Parallel()

	db := sqlitetest.MustOpenDB(t)
	a, inA := mustOrganizationWithConnection(t, db, "jo@example.com")
	b, inB := mustOrganizationWithConnection(t, db, "bo@example.com")
	job := mustJob(t, db, a.ID, mustServer(t, db, a.ID, inA.ID, "web-1").ID)
	serverB := mustServer(t, db, b.ID, inB.ID, "web-1")

	err := execTx(db, `UPDATE jobs SET server_id = ? WHERE id = ?`, serverB.ID.String(), job.ID.String())
	if err == nil || !strings.Contains(err.Error(), "FOREIGN KEY constraint failed") {
		t.Fatalf("err=%v, want a FOREIGN KEY constraint", err)
	}
}

func mustJob(tb testing.TB, db *sqlite.DB, orgID deploykit.OrganizationID, serverID deploykit.ServerID) *deploykit.Job {
	tb.Helper()
	job := &deploykit.Job{ServerID: serverID, Argv: []string{"true"}}
	if err := sqlite.NewJobService(db).CreateJob(context.Background(), orgID, job); err != nil {
		tb.Fatal(err)
	}
	return job
}

func mustUpdateJob(tb testing.TB, s *sqlite.JobService, orgID deploykit.OrganizationID, id deploykit.JobID, upd deploykit.JobUpdate) *deploykit.Job {
	tb.Helper()
	job, err := s.UpdateJob(context.Background(), orgID, id, upd)
	if err != nil {
		tb.Fatal(err)
	}
	return job
}

func mustAppendJobOutput(tb testing.TB, s *sqlite.JobService, job *deploykit.Job, offset int64, output string) {
	tb.Helper()
	if err := s.AppendJobOutput(context.Background(), job.OrganizationID, job.ID, offset, []byte(output)); err != nil {
		tb.Fatal(err)
	}
}

func mustJobOutput(tb testing.TB, s *sqlite.JobService, job *deploykit.Job, want string) {
	tb.Helper()
	got, err := s.FindJobOutput(context.Background(), job.OrganizationID, job.ID, 0)
	if err != nil {
		tb.Fatal(err)
	}
	if string(got) != want {
		tb.Fatalf("%d bytes of output, want %d and the same", len(got), len(want))
	}
}

func mustJobUnchanged(tb testing.TB, s *sqlite.JobService, want *deploykit.Job) {
	tb.Helper()
	found, err := s.FindJobByID(context.Background(), want.OrganizationID, want.ID)
	if err != nil {
		tb.Fatal(err)
	}
	if !reflect.DeepEqual(found, want) {
		tb.Fatalf("stored %+v, want %+v", found, want)
	}
}

func mustJobIDs(tb testing.TB, jobs []*deploykit.Job, want ...deploykit.JobID) {
	tb.Helper()
	var got, w []string
	for _, j := range jobs {
		got = append(got, j.ID.String())
	}
	for _, id := range want {
		w = append(w, id.String())
	}
	if strings.Join(got, ",") != strings.Join(w, ",") {
		tb.Fatalf("jobs=%v, want %v", got, w)
	}
}
