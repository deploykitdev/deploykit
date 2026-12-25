package ssh

import (
	"context"
	"encoding/json"
	"errors"
	"io"

	"golang.org/x/crypto/ssh"

	"github.com/deploykitdev/deploykit"
)

const (
	codeMidTask            = "mid_task"
	codeInstallingPackages = "installing_packages"
)

var (
	errMidTask            = deploykit.Errorf(deploykit.ECONFLICT, "An app on this server is running a task that can't be interrupted, such as a migration. Try again once it has finished.")
	errInstallingPackages = deploykit.Errorf(deploykit.ECONFLICT, "The server is installing packages, and stopping that halfway could break it. Try again once it has finished.")
	errInstallingUpdates  = deploykit.Errorf(deploykit.ECONFLICT, "Updates are already being installed on this server.")
	errJobRunning         = deploykit.Errorf(deploykit.ECONFLICT, "Something is still running on this server. Try again once it has finished.")
)

func (s *AgentService) Upkeep(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID) (*deploykit.Upkeep, error) {
	sess, err := s.session(ctx, orgID, id)
	if err != nil {
		return nil, err
	}
	var upkeep *deploykit.Upkeep
	report := jsonLines(func(u *deploykit.Upkeep) error {
		upkeep = u
		return nil
	})
	if err := sess.call(ctx, opUpkeep, nil, nil, report, nil, nil); err != nil {
		return nil, refusal(err, nil)
	}
	if upkeep == nil {
		return nil, errors.New("the agent sent no upkeep report")
	}
	s.markOwnKeys(upkeep.SSHLogins)
	return upkeep, nil
}

func (s *AgentService) markOwnKeys(logins []*deploykit.SSHLogin) {
	own := map[string]bool{}
	for _, kp := range s.keys {
		own[ssh.FingerprintSHA256(kp.tunnel.PublicKey())] = true
		own[ssh.FingerprintSHA256(kp.root.PublicKey())] = true
	}
	for _, login := range logins {
		for _, key := range login.Keys {
			key.Deploykit = own[key.Fingerprint]
		}
	}
}

func (s *AgentService) InstallUpdates(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID) (*deploykit.Job, error) {
	sess, err := s.session(ctx, orgID, id)
	if err != nil {
		return nil, err
	}
	kind, running := deploykit.JobUpdates, deploykit.JobRunning
	if _, n, err := s.jobs.FindJobs(ctx, orgID, deploykit.JobFilter{ServerID: &id, Kind: &kind, State: &running, Limit: 1}); err != nil {
		return nil, err
	} else if n > 0 {
		return nil, errInstallingUpdates
	}
	if err := sess.call(ctx, opUpdatesCheck, nil, nil, nil, nil, nil); err != nil {
		return nil, refusal(err, nil)
	}
	job := &deploykit.Job{ServerID: id, Kind: kind, Argv: []string{agentBin, InstallUpdatesCommand}}
	if err := s.StartJob(ctx, orgID, job); err != nil {
		return nil, err
	}
	return job, nil
}

func (s *AgentService) Reboot(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID) error {
	sess, err := s.session(ctx, orgID, id)
	if err != nil {
		return err
	}
	running := deploykit.JobRunning
	if _, n, err := s.jobs.FindJobs(ctx, orgID, deploykit.JobFilter{ServerID: &id, State: &running, Limit: 1}); err != nil {
		return err
	} else if n > 0 {
		return errJobRunning
	}
	if err := sess.call(ctx, opReboot, nil, nil, nil, nil, nil); err != nil {
		return refusal(err, nil)
	}
	s.Logger.Info("server rebooting", "server", id)
	return nil
}

const InstallUpdatesCommand = "install-updates"

func (a *Agent) sendUpkeep(ctx context.Context, w io.Writer) error {
	return json.NewEncoder(w).Encode(a.machine.Upkeep(ctx))
}

func (a *Agent) checkNoAppMidTask(ctx context.Context) error {
	errSeen := errors.New("seen every app's latest state")
	err := a.apps.WatchApps(ctx, func(states []*deploykit.AppState) error {
		for _, state := range states {
			if state.IsMidTask() {
				return &opError{Code: codeMidTask, Message: state.AppID.String()}
			}
		}
		return errSeen
	})
	if errors.Is(err, errSeen) {
		return nil
	}
	return err
}

func (a *Agent) checkCanInstallUpdates(ctx context.Context) error {
	if err := a.checkNotFixing(); err != nil {
		return err
	}
	return a.checkNoAppMidTask(ctx)
}

func (a *Agent) reboot(ctx context.Context) error {
	if err := a.checkCanInstallUpdates(ctx); err != nil {
		return err
	}
	err := a.machine.Reboot(ctx)
	if deploykit.ErrorCode(err) == deploykit.ECONFLICT {
		return &opError{Code: codeInstallingPackages, Message: err.Error()}
	}
	if err == nil {
		a.Logger.Info("rebooting, as deploykit asked")
	}
	return err
}
