package ssh

import (
	"context"
	"encoding/json"
	"io"

	"github.com/deploykitdev/deploykit"
)

const networkPath = "/var/lib/deploykit-agent/network.json"

func (s *AgentService) WatchNetwork(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID, report func(*deploykit.NetworkReport) error) error {
	sess, err := s.session(ctx, orgID, id)
	if err != nil {
		return err
	}
	return refusal(sess.call(ctx, opNetworkWatch, nil, nil, jsonLines(report), nil, nil), nil)
}

func (a *Agent) sendNetwork(ctx context.Context, w io.Writer) error {
	enc := json.NewEncoder(w)
	return a.network.WatchNetwork(ctx, func(report *deploykit.NetworkReport) error {
		return enc.Encode(report)
	})
}
