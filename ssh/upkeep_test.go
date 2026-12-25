package ssh

import (
	"errors"
	"slices"
	"testing"

	"golang.org/x/crypto/ssh"

	"github.com/deploykitdev/deploykit"
)

func midTask(problem deploykit.AppProblemCode) *deploykit.AppState {
	state := &deploykit.AppState{
		AppID:      newID[deploykit.App](),
		Phase:      deploykit.AppStarting,
		Containers: []deploykit.ContainerState{{Name: "migrate", RunOnce: true, Status: deploykit.ContainerRunning}},
	}
	if problem != "" {
		state.Problem = &deploykit.AppProblem{Code: problem}
	}
	return state
}

func TestAgentService_Upkeep(t *testing.T) {
	t.Parallel()
	d, srv, a := connectedApps(t)
	root := ssh.FingerprintSHA256(d.keys[0].root.PublicKey())
	a.machine.upkeep = &deploykit.Upkeep{
		RebootNeeded:   true,
		RebootPackages: []string{"libc6"},
		SSHLogins: []*deploykit.SSHLogin{{User: "root", Keys: []*deploykit.SSHKey{
			{Type: "ssh-ed25519", Fingerprint: root},
			{Type: "ssh-ed25519", Fingerprint: "SHA256:jo", Comment: "jo@laptop", Deploykit: true},
		}}},
		Ports: []*deploykit.OpenPort{},
	}
	got, err := d.Upkeep(t.Context(), org, srv.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !got.RebootNeeded || got.Updates != nil || got.Ports == nil {
		t.Errorf("got %+v, want what couldn't be read kept apart from what is empty", got)
	}
	keys := got.SSHLogins[0].Keys
	if !keys[0].Deploykit || keys[1].Deploykit {
		t.Errorf("keys=%+v %+v, want only deploykit's own marked, whatever the server says", keys[0], keys[1])
	}
}

func TestAgentService_InstallUpdates(t *testing.T) {
	t.Parallel()
	d, srv, a := connectedApps(t)

	a.apps.states = []*deploykit.AppState{midTask("")}
	if _, err := d.InstallUpdates(t.Context(), org, srv.ID); !errors.Is(err, errMidTask) {
		t.Fatalf("err=%v, want %v", err, errMidTask)
	}
	if jobs, _, _ := d.st.FindJobs(t.Context(), org, deploykit.JobFilter{}); len(jobs) != 0 {
		t.Fatalf("jobs=%+v, want none for a refusal", jobs)
	}

	a.apps.states = nil
	job, err := d.InstallUpdates(t.Context(), org, srv.ID)
	if err != nil {
		t.Fatal(err)
	}
	if job.ID.IsZero() || job.ServerID != srv.ID || job.Kind != deploykit.JobUpdates || !slices.Equal(job.Argv, []string{agentBin, InstallUpdatesCommand}) {
		t.Fatalf("job=%+v", job)
	}
	if _, err := d.InstallUpdates(t.Context(), org, srv.ID); !errors.Is(err, errInstallingUpdates) {
		t.Fatalf("err=%v, want %v", err, errInstallingUpdates)
	}
	if err := d.Reboot(t.Context(), org, srv.ID); !errors.Is(err, errJobRunning) {
		t.Fatalf("err=%v, want %v", err, errJobRunning)
	}
	if n := a.machine.rebootCount(); n != 0 {
		t.Fatalf("rebooted %d times while updates were being installed", n)
	}
}

func TestAgentService_Reboot(t *testing.T) {
	t.Parallel()
	d, srv, a := connectedApps(t)

	a.apps.states = []*deploykit.AppState{midTask("")}
	if err := d.Reboot(t.Context(), org, srv.ID); !errors.Is(err, errMidTask) {
		t.Errorf("err=%v, want %v", err, errMidTask)
	}

	a.apps.states = []*deploykit.AppState{midTask(deploykit.ProblemNoEngine)}
	a.machine.rebootErr = deploykit.Errorf(deploykit.ECONFLICT, "The server is installing packages.")
	if err := d.Reboot(t.Context(), org, srv.ID); !errors.Is(err, errInstallingPackages) {
		t.Errorf("err=%v, want %v", err, errInstallingPackages)
	}
	if n := a.machine.rebootCount(); n != 0 {
		t.Fatalf("rebooted %d times in spite of a refusal", n)
	}

	a.machine.rebootErr = nil
	if err := d.Reboot(t.Context(), org, srv.ID); err != nil {
		t.Fatalf("err=%v: a Docker that doesn't answer must not stand in the way of a reboot", err)
	}
	if n := a.machine.rebootCount(); n != 1 {
		t.Fatalf("rebooted %d times, want once", n)
	}
}

func TestAgentService_Upkeep_Scope(t *testing.T) {
	t.Parallel()
	d, srv, a := connectedApps(t)
	a.machine.upkeep = &deploykit.Upkeep{}
	for _, orgID := range []deploykit.OrganizationID{other, {}} {
		_, upkeepErr := d.Upkeep(t.Context(), orgID, srv.ID)
		_, updatesErr := d.InstallUpdates(t.Context(), orgID, srv.ID)
		errs := map[string]error{"Upkeep": upkeepErr, "InstallUpdates": updatesErr, "Reboot": d.Reboot(t.Context(), orgID, srv.ID)}
		for name, err := range errs {
			if deploykit.ErrorCode(err) != deploykit.ENOTFOUND {
				t.Errorf("%s under organization %q: err=%v, want ENOTFOUND", name, orgID, err)
			}
		}
	}
	if n := a.machine.rebootCount(); n != 0 || a.jobs.startCount() != 0 {
		t.Errorf("another organization reached the server: %d reboots, %d jobs", n, a.jobs.startCount())
	}
}
