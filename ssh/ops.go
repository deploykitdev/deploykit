package ssh

import (
	"context"
	"io"

	"github.com/deploykitdev/deploykit"
)

func (s *AgentService) Info(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID) (*deploykit.AgentInfo, error) {
	sess, err := s.session(ctx, orgID, id)
	if err != nil {
		return nil, err
	}
	var in info
	if err := sess.call(ctx, opInfo, nil, nil, nil, nil, &in); err != nil {
		return nil, refusal(err, nil)
	}
	return &deploykit.AgentInfo{
		Hostname:     in.Hostname,
		OS:           in.OS,
		Kernel:       in.Kernel,
		Arch:         in.Arch,
		AgentVersion: in.AgentVersion,
		Protocol:     in.Protocol,
		Docker:       in.Docker,
		Carriers:     withCarrier(reportedCarriers(in.Carriers), deploykit.CarrierStatus{Carrier: sess.via, Available: true}),
	}, nil
}

var (
	errExecRefused    = deploykit.Errorf(deploykit.EINVALID, "The server couldn't run the command.")
	errPutRefused     = deploykit.Errorf(deploykit.EINVALID, "The server refused the file.")
	errUpgradeRefused = deploykit.Errorf(deploykit.EINVALID, "The server's agent refused its new build.")
	errUpgrading      = deploykit.Errorf(deploykit.ECONFLICT, "The server's agent is already being upgraded.")
)

func (s *AgentService) Exec(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID, argv []string, stdout, stderr io.Writer) (int, error) {
	sess, err := s.session(ctx, orgID, id)
	if err != nil {
		return 0, err
	}
	var res execResult
	if err := sess.call(ctx, opExec, execArgs{Argv: argv}, nil, into(stdout), into(stderr), &res); err != nil {
		return 0, refusal(err, errExecRefused)
	}
	return res.ExitCode, nil
}

func (s *AgentService) Put(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID, u *deploykit.Upload) error {
	sess, err := s.session(ctx, orgID, id)
	if err != nil {
		return err
	}
	args := putArgs{Path: u.Path, Mode: uint32(u.Mode.Perm()), Size: u.Size, SHA256: u.SHA256}
	if err := sess.call(ctx, opPut, args, io.LimitReader(u.Body, u.Size), nil, nil, nil); err != nil {
		return refusal(err, errPutRefused)
	}
	return nil
}

func (s *AgentService) Upgrade(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID) error {
	sess, err := s.session(ctx, orgID, id)
	if err != nil {
		return err
	}
	if sess.version == s.Version {
		return nil
	}
	s.mu.Lock()
	busy := s.upgrading[id]
	s.upgrading[id] = true
	s.mu.Unlock()
	if busy {
		return errUpgrading
	}
	defer func() {
		s.mu.Lock()
		delete(s.upgrading, id)
		s.mu.Unlock()
	}()
	var in info
	if err := sess.call(ctx, opInfo, nil, nil, nil, nil, &in); err != nil {
		return refusal(err, nil)
	}
	build, ok := s.Builds[in.Arch]
	if !ok {
		return deploykit.Errorf(deploykit.ECONFLICT, "There is no build of the agent for {arch} to upgrade to.", deploykit.Params{"arch": deploykit.Verbatim(in.Arch)})
	}
	sum, err := buildSHA256(build)
	if err != nil {
		return err
	}
	args := upgradeArgs{Version: s.Version, Size: build.Size(), SHA256: sum}
	if err := sess.call(ctx, opUpgrade, args, fromStart(build), nil, nil, nil); err != nil {
		return refusal(err, errUpgradeRefused)
	}
	s.Logger.Info("agent upgrading", "server", id, "from", sess.version, "to", s.Version)
	return nil
}
