package ssh

import (
	"context"
	"encoding/json"
	"io"

	"github.com/deploykitdev/deploykit"
)

const (
	baselinePath      = "/var/lib/deploykit-agent/baseline.json"
	baselineFixesPath = "/var/lib/deploykit-agent/baseline-fixes"
)

func (s *AgentService) WatchBaseline(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID, report func([]*deploykit.BaselineReport) error) error {
	sess, err := s.session(ctx, orgID, id)
	if err != nil {
		return err
	}
	lines := jsonLines(func(reports *[]*deploykit.BaselineReport) error {
		return report(*reports)
	})
	return refusal(sess.call(ctx, opBaselineWatch, nil, nil, lines, nil, nil), nil)
}

func (a *Agent) sendBaseline(ctx context.Context, w io.Writer) error {
	enc := json.NewEncoder(w)
	return a.baseline.WatchBaseline(ctx, func(reports []*deploykit.BaselineReport) error {
		return enc.Encode(reports)
	})
}

func (a *Agent) checkNotFixing() error {
	if a.baseline.IsFixing() {
		return &opError{Code: codeInstallingPackages, Message: "the server is being put right"}
	}
	return nil
}
