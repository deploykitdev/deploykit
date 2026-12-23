package ssh

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"golang.org/x/crypto/ssh"

	"github.com/deploykitdev/deploykit"
)

func startJob(t *testing.T, d *testDeploykit, a *testAgent, srv *deploykit.Server) *deploykit.Job {
	t.Helper()
	job := &deploykit.Job{ServerID: srv.ID, Argv: []string{"deploy"}}
	if err := d.StartJob(context.Background(), org, job); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the agent to have the job", func() bool { return a.jobs.has(job.ID) })
	return job
}

func waitJob(t *testing.T, st *store, id deploykit.JobID, state deploykit.JobState) *deploykit.Job {
	t.Helper()
	waitFor(t, "the job to be "+string(state), func() bool { return st.job(id).State == state })
	return st.job(id)
}

func TestAgentService_StartJob(t *testing.T) {
	t.Parallel()
	d := newDeploykit(t, newStore(), deploykit.Keyring{Current: deploykit.NewKey()})
	d.JobOutputInterval = 50 * time.Millisecond
	srv, join := d.newServer(t, nil)
	a := newAgent(t, join, nil)
	a.run(t)
	job := startJob(t, d, a, srv)

	a.jobs.write(job.ID, "one\n")
	waitFor(t, "the output so far to be stored", func() bool { return d.st.job(job.ID).OutputLen == 4 })
	a.jobs.write(job.ID, "two\n")
	a.jobs.omit(job.ID, 1234)
	a.jobs.finish(job.ID, 3)
	got := waitJob(t, d.st, job.ID, deploykit.JobFailed)
	if got.ExitCode == nil || *got.ExitCode != 3 || got.OutputLen != 8 || got.OutputOmitted != 1234 || !got.Started || got.EndedAt.IsZero() {
		t.Errorf("the job ended as %+v", got)
	}
	if out := d.st.output(job.ID); out != "one\ntwo\n" {
		t.Errorf("its output is %q", out)
	}
}

func TestAgentService_StartJob_WaitsForTheAgent(t *testing.T) {
	t.Parallel()
	d := newDeploykit(t, newStore(), deploykit.Keyring{Current: deploykit.NewKey()})
	srv, join := d.newServer(t, nil)
	job := &deploykit.Job{ServerID: srv.ID, Argv: []string{"deploy"}}
	if err := d.StartJob(context.Background(), org, job); err != nil {
		t.Fatal(err)
	}
	a := newAgent(t, join, nil)
	a.run(t)
	waitFor(t, "the agent to have the job", func() bool { return a.jobs.has(job.ID) })
	a.jobs.finish(job.ID, 0)
	waitJob(t, d.st, job.ID, deploykit.JobSucceeded)
}

func TestAgentService_StartJob_FollowedAfterARestart(t *testing.T) {
	t.Parallel()
	st, keys := newStore(), deploykit.Keyring{Current: deploykit.NewKey()}
	d1 := newDeploykit(t, st, keys)
	d1.JobOutputInterval = 50 * time.Millisecond
	srv, join := d1.newServer(t, nil)
	a := newAgent(t, join, nil)
	a.run(t)
	job := startJob(t, d1, a, srv)
	a.jobs.write(job.ID, "before\n")
	waitFor(t, "the output to be stored", func() bool { return st.job(job.ID).OutputLen == 7 })
	addr := d1.addr()
	d1.stop()

	a.jobs.write(job.ID, "between\n")
	newDeploykitAt(t, st, keys, addr)
	a.jobs.write(job.ID, "after\n")
	a.jobs.finish(job.ID, 0)
	waitJob(t, st, job.ID, deploykit.JobSucceeded)
	if out := st.output(job.ID); out != "before\nbetween\nafter\n" {
		t.Errorf("its output is %q", out)
	}
	if n := a.jobs.startCount(); n != 1 {
		t.Errorf("the job started %d times", n)
	}
}

func TestAgentService_StartJob_OutputSurvivesAFailedWrite(t *testing.T) {
	t.Parallel()
	d := newDeploykit(t, newStore(), deploykit.Keyring{Current: deploykit.NewKey()})
	srv, join := d.newServer(t, nil)
	a := newAgent(t, join, nil)
	a.run(t)
	d.st.mu.Lock()
	d.st.failAppends = 1
	d.st.mu.Unlock()
	job := startJob(t, d, a, srv)
	a.jobs.write(job.ID, "one\n")
	a.jobs.finish(job.ID, 0)
	waitJob(t, d.st, job.ID, deploykit.JobSucceeded)
	if out := d.st.output(job.ID); out != "one\n" {
		t.Errorf("its output is %q", out)
	}
}

func TestAgentService_StartJob_StoresEachByteOnce(t *testing.T) {
	t.Parallel()
	d := newDeploykit(t, newStore(), deploykit.Keyring{Current: deploykit.NewKey()})
	d.JobOutputInterval = 5 * time.Millisecond
	srv, join := d.newServer(t, nil)
	a := newAgent(t, join, nil)
	a.run(t)
	job := startJob(t, d, a, srv)
	const lines = 40
	for range lines {
		a.jobs.write(job.ID, strings.Repeat("x", 32<<10))
		time.Sleep(5 * time.Millisecond)
	}
	a.jobs.finish(job.ID, 0)
	got := waitJob(t, d.st, job.ID, deploykit.JobSucceeded)
	d.st.mu.Lock()
	defer d.st.mu.Unlock()
	if want := int64(lines * 32 << 10); got.OutputLen != want || d.st.appended != want {
		t.Errorf("%d bytes of output took %d bytes of writes, want %d of each", got.OutputLen, d.st.appended, want)
	}
}

func TestAgentService_EndedJobsLeaveTheServer(t *testing.T) {
	t.Parallel()
	t.Run("OnceStored", func(t *testing.T) {
		d := newDeploykit(t, newStore(), deploykit.Keyring{Current: deploykit.NewKey()})
		srv, join := d.newServer(t, nil)
		a := newAgent(t, join, nil)
		a.run(t)
		ended, running := startJob(t, d, a, srv), startJob(t, d, a, srv)
		a.jobs.write(ended.ID, "done\n")
		a.jobs.finish(ended.ID, 0)
		waitFor(t, "the ended job to be deleted", func() bool { return !a.jobs.has(ended.ID) })
		if got := d.st.job(ended.ID); got.State != deploykit.JobSucceeded || d.st.output(ended.ID) != "done\n" {
			t.Errorf("deleted from the server while deploykit had it as %s with output %q", got.State, d.st.output(ended.ID))
		}
		if !a.jobs.has(running.ID) {
			t.Error("the running job was deleted too")
		}
	})

	t.Run("OnTheNextConnect", func(t *testing.T) {
		d := newDeploykit(t, newStore(), deploykit.Keyring{Current: deploykit.NewKey()})
		srv, join := d.newServer(t, nil)
		a := newAgent(t, join, nil)
		ctx := context.Background()
		newJob := func() *deploykit.Job {
			job := &deploykit.Job{ServerID: srv.ID, Argv: []string{"deploy"}}
			if err := d.st.CreateJob(ctx, org, job); err != nil {
				t.Fatal(err)
			}
			a.jobs.StartJob(ctx, job.ID, job.Argv)
			a.jobs.finish(job.ID, 0)
			return job
		}
		unstored, stored := newJob(), newJob()
		state := deploykit.JobSucceeded
		if _, err := d.st.UpdateJob(ctx, org, stored.ID, deploykit.JobUpdate{State: &state}); err != nil {
			t.Fatal(err)
		}
		forgotten := deploykit.NewID[deploykit.Job](&deploykit.IDGenerator{}, time.Now())
		a.jobs.StartJob(ctx, forgotten, []string{"deploy"})
		a.jobs.finish(forgotten, 0)

		a.run(t)
		waitFor(t, "the ended jobs to be deleted", func() bool { return !a.jobs.has(stored.ID) && !a.jobs.has(forgotten) })
		if !a.jobs.has(unstored.ID) {
			t.Error("a job whose end deploykit hasn't recorded was deleted")
		}
	})
}

func TestAgentService_StartJob_OutputIsCapped(t *testing.T) {
	t.Parallel()
	d := newDeploykit(t, newStore(), deploykit.Keyring{Current: deploykit.NewKey()})
	d.MaxJobOutput = 5
	srv, join := d.newServer(t, nil)
	a := newAgent(t, join, nil)
	a.run(t)
	job := startJob(t, d, a, srv)
	a.jobs.write(job.ID, "0123456789")
	a.jobs.finish(job.ID, 0)
	got := waitJob(t, d.st, job.ID, deploykit.JobSucceeded)
	if out := d.st.output(job.ID); out != "01234" || got.OutputLen != 5 {
		t.Errorf("its output is %q, length %d", out, got.OutputLen)
	}
}

func TestAgentService_CancelJob(t *testing.T) {
	t.Parallel()
	d := newDeploykit(t, newStore(), deploykit.Keyring{Current: deploykit.NewKey()})
	srv, join := d.newServer(t, nil)
	a := newAgent(t, join, nil)
	a.run(t)
	ctx := context.Background()

	t.Run("OK", func(t *testing.T) {
		job := startJob(t, d, a, srv)
		got, err := d.CancelJob(ctx, org, job.ID)
		if err != nil || got.State != deploykit.JobCancelled {
			t.Fatalf("cancel: %+v, %v", got, err)
		}
	})
	t.Run("BeforeAnAgentHasIt", func(t *testing.T) {
		far, _ := d.newServer(t, nil)
		job := &deploykit.Job{ServerID: far.ID, Argv: []string{"deploy"}}
		if err := d.StartJob(ctx, org, job); err != nil {
			t.Fatal(err)
		}
		got, err := d.CancelJob(ctx, org, job.ID)
		if err != nil || got.State != deploykit.JobCancelled {
			t.Fatalf("cancel: %+v, %v", got, err)
		}
	})
	t.Run("ErrNotFoundInAnotherOrganization", func(t *testing.T) {
		job := startJob(t, d, a, srv)
		if _, err := d.CancelJob(ctx, other, job.ID); deploykit.ErrorCode(err) != deploykit.ENOTFOUND {
			t.Fatalf("cancel under another organization: %v", err)
		}
		if got := d.st.job(job.ID); got.State != deploykit.JobRunning {
			t.Errorf("the job is %s", got.State)
		}
	})
}

func TestAgentService_JobNeverStartsOnAnotherAgent(t *testing.T) {
	t.Parallel()
	d := newDeploykit(t, newStore(), deploykit.Keyring{Current: deploykit.NewKey()})
	srv, join := d.newServer(t, nil)
	ctx := context.Background()
	old := newAgent(t, join, nil)
	stopOld := old.run(t)
	job := startJob(t, d, old, srv)

	srv2, err := d.ReissueJoin(ctx, org, srv.ID)
	if err != nil {
		t.Fatal(err)
	}
	stopOld()
	in, err := d.Install(srv2, "")
	if err != nil {
		t.Fatal(err)
	}
	replacement := newAgent(t, in.Join, nil)
	replacement.run(t)
	waitJob(t, d.st, job.ID, deploykit.JobLost)
	if replacement.jobs.has(job.ID) {
		t.Error("the job started on the agent that replaced the one it was given to")
	}
}

func TestAgentService_JobGivenButNotAcknowledgedNeverStartsOnAnotherAgent(t *testing.T) {
	t.Parallel()
	st, keys := newStore(), deploykit.Keyring{Current: deploykit.NewKey()}
	d1 := newDeploykit(t, st, keys)
	srv, join := d1.newServer(t, nil)
	ctx := context.Background()
	if err := newAgent(t, join, nil).check(ctx, d1.url); err != nil {
		t.Fatal(err)
	}
	given := st.server(srv.ID).AgentKey
	srv2, err := d1.ReissueJoin(ctx, org, srv.ID)
	if err != nil {
		t.Fatal(err)
	}
	in, err := d1.Install(srv2, "")
	if err != nil {
		t.Fatal(err)
	}
	addr := d1.addr()
	d1.stop()
	job := &deploykit.Job{ServerID: srv.ID, Argv: []string{"deploy"}}
	if err := st.CreateJob(ctx, org, job); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpdateJob(ctx, org, job.ID, deploykit.JobUpdate{AgentKey: &given}); err != nil {
		t.Fatal(err)
	}

	newDeploykitAt(t, st, keys, addr)
	replacement := newAgent(t, in.Join, nil)
	replacement.run(t)
	waitJob(t, st, job.ID, deploykit.JobLost)
	if replacement.jobs.has(job.ID) {
		t.Error("the job started on an agent it wasn't given to")
	}
}

func TestAgentService_JobOfADeletedServerEndsLost(t *testing.T) {
	t.Parallel()
	d := newDeploykit(t, newStore(), deploykit.Keyring{Current: deploykit.NewKey()})
	d.jobServerCheck = 100 * time.Millisecond
	srv, _ := d.newServer(t, nil)
	ctx := context.Background()
	job := &deploykit.Job{ServerID: srv.ID, Argv: []string{"true"}}
	if err := d.StartJob(ctx, org, job); err != nil {
		t.Fatal(err)
	}
	if err := d.st.DeleteServer(ctx, org, srv.ID, deploykit.ServerRunning); err != nil {
		t.Fatal(err)
	}
	d.Disconnect(org, srv.ID)
	waitJob(t, d.st, job.ID, deploykit.JobLost)
	waitFor(t, "its follower to end", func() bool { return d.follower(job.ID) == nil })
}

func TestAgentService_Upgrade(t *testing.T) {
	t.Parallel()
	d := newDeploykit(t, newStore(), deploykit.Keyring{Current: deploykit.NewKey()})
	srv, join := d.newServer(t, nil)
	a := newAgent(t, join, nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- a.Run(ctx) }()
	waitFor(t, "a session", func() bool { return d.status(org, srv.ID).Connected })

	if err := d.Upgrade(ctx, other, srv.ID); deploykit.ErrorCode(err) != deploykit.ENOTFOUND {
		t.Errorf("upgrade under another organization: %v", err)
	}
	if err := d.Upgrade(ctx, org, srv.ID); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if !errors.Is(err, ErrUpgraded) {
			t.Fatalf("the agent's Run returned %v, want ErrUpgraded", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the agent didn't stop after its upgrade")
	}
	if !slices.Equal(a.updater.versions, []string{"1.0.0"}) || string(a.updater.builds[0]) != "build "+runtime.GOARCH {
		t.Errorf("the agent was upgraded to %v with %q", a.updater.versions, a.updater.builds)
	}

	t.Run("RefusedBuild", func(t *testing.T) {
		srv, join := d.newServer(t, nil)
		b := newAgent(t, join, nil)
		b.updater.err = deploykit.Errorf(deploykit.EINVALID, "The new build doesn't report the version it was sent as.")
		b.run(t)
		waitFor(t, "a session", func() bool { return d.status(org, srv.ID).Connected })
		if err := d.Upgrade(context.Background(), org, srv.ID); !errors.Is(err, errUpgradeRefused) || deploykit.ErrorCode(err) != deploykit.EINVALID {
			t.Fatalf("Upgrade: %v, want errUpgradeRefused as EINVALID", err)
		}
	})

	t.Run("SameVersion", func(t *testing.T) {
		b := agentOn(t, a.paths, &fakeMachine{}, newFakeJobs(), &fakeUpdater{})
		b.Agent.version = "1.0.0"
		b.run(t)
		waitFor(t, "a session", func() bool { return d.status(org, srv.ID).Version == "1.0.0" })
		if err := d.Upgrade(context.Background(), org, srv.ID); err != nil || len(b.updater.versions) != 0 {
			t.Errorf("upgrading to the version running: %v, upgrades %v", err, b.updater.versions)
		}
	})
}

func TestAgent_UpgradeIsConfirmedOnlyOnceDeploykitAccepts(t *testing.T) {
	t.Parallel()
	d := newDeploykit(t, newStore(), deploykit.Keyring{Current: deploykit.NewKey()})
	_, join := d.newServer(t, nil)
	a := newAgent(t, join, nil)

	cfg, _ := loadConfig(a.paths.Config)
	kp := d.keys[0]
	silent := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		conn := websocket.NetConn(r.Context(), ws, websocket.MessageBinary)
		if _, err := readPreamble(conn); err != nil {
			return
		}
		sc := &ssh.ServerConfig{PublicKeyCallback: func(ssh.ConnMetadata, ssh.PublicKey) (*ssh.Permissions, error) { return &ssh.Permissions{}, nil }}
		sc.AddHostKey(kp.session)
		c, chans, reqs, err := ssh.NewServerConn(conn, sc)
		if err != nil {
			return
		}
		go ssh.DiscardRequests(reqs)
		go func() {
			for nc := range chans {
				nc.Reject(ssh.Prohibited, "")
			}
		}()
		c.Wait()
	}))
	defer silent.Close()
	cfg.URL = silent.URL
	if err := a.saveConfig(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	b := agentOn(t, a.paths, &fakeMachine{}, newFakeJobs(), &fakeUpdater{})
	stop := b.run(t)
	waitFor(t, "a session with the silent deploykit", b.live)
	time.Sleep(300 * time.Millisecond)
	stop()
	if n := b.updater.confirmations(); n != 0 {
		t.Fatalf("an upgrade was confirmed by a session deploykit never accepted")
	}

	cfg.URL = d.url
	if err := a.saveConfig(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	c := agentOn(t, a.paths, &fakeMachine{}, newFakeJobs(), &fakeUpdater{})
	c.run(t)
	waitFor(t, "the upgrade to be confirmed", func() bool { return c.updater.confirmations() == 1 })
}

func TestAgentService_StartJob_LeavesTheCallersJobAlone(t *testing.T) {
	t.Parallel()
	d := newDeploykit(t, newStore(), deploykit.Keyring{Current: deploykit.NewKey()})
	srv, join := d.newServer(t, nil)
	a := newAgent(t, join, nil)
	a.run(t)
	waitFor(t, "a session", func() bool { return d.status(org, srv.ID).Connected })
	job := &deploykit.Job{ServerID: srv.ID, Argv: []string{"deploy"}}
	if err := d.StartJob(context.Background(), org, job); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the job started", func() bool {
		got, err := d.jobs.FindJobByID(context.Background(), org, job.ID)
		return err == nil && got.Started && !job.Started
	})
}
