package http

import (
	"log/slog"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/deploykitdev/deploykit"
)

var (
	errChangeServers        = deploykit.Errorf(deploykit.EFORBIDDEN, "Only owners and admins can make and delete servers.")
	errChangeServerSettings = deploykit.Errorf(deploykit.EFORBIDDEN, "Only owners and admins can change a server's settings.")
	errChangeAgents         = deploykit.Errorf(deploykit.EFORBIDDEN, "Only owners and admins can install and upgrade agents.")
)

type CreateServerRequest struct {
	ConnectionID deploykit.ConnectionID `json:"connectionId,omitzero"`
	Name         string                 `json:"name"`
	Region       string                 `json:"region,omitempty"`
	Size         string                 `json:"size,omitempty"`
	Address      string                 `json:"address,omitempty"`
	SSHPort      *int                   `json:"sshPort,omitempty"`
	ListenPort   *int                   `json:"listenPort,omitempty"`

	SecurityUpdates *bool `json:"securityUpdates,omitempty"`
}

type ServerResponse struct {
	*deploykit.Server
	Connected bool                    `json:"connected"`
	Carriers  []carrierResponse       `json:"carriers"`
	Baseline  []BaselineResponse      `json:"baseline"`
	Network   *NetworkResponse        `json:"network,omitempty"`
	Problem   *errorBody              `json:"problem,omitempty"`
	Install   *deploykit.AgentInstall `json:"install,omitempty"`
}

func newServerResponse(s *deploykit.Server) ServerResponse {
	return ServerResponse{
		Server:    s,
		Connected: !s.ConnectedAt.IsZero(),
		Carriers:  newCarrierResponses(s.Carriers),
		Baseline:  newBaselineResponses(s.Baseline),
		Network:   newNetworkResponse(s.Network),
		Problem:   problemBody(s.Problem),
	}
}

type BaselineResponse struct {
	*deploykit.BaselineReport
	Problem *baselineProblem `json:"problem,omitempty"`
}

type baselineProblem struct {
	Code    deploykit.BaselineProblem `json:"code"`
	Message deploykit.Text            `json:"message"`
}

func newBaselineResponses(reports []*deploykit.BaselineReport) []BaselineResponse {
	resp := make([]BaselineResponse, len(reports))
	for i, r := range reports {
		resp[i].BaselineReport = r
		if r.Problem != "" {
			resp[i].Problem = &baselineProblem{Code: r.Problem, Message: r.Problem.Message()}
		}
	}
	return resp
}

type NetworkResponse struct {
	Problem *networkProblem `json:"problem,omitempty"`
	Output  string          `json:"output,omitempty"`
	Peers   []peerResponse  `json:"peers"`
}

type networkProblem struct {
	Code    deploykit.NetworkProblem `json:"code"`
	Message string                   `json:"message"`
	Params  map[string]any           `json:"params,omitempty"`
}

type peerResponse struct {
	ServerID deploykit.ServerID  `json:"serverId"`
	State    deploykit.PeerState `json:"state"`
	Since    time.Time           `json:"since"`
}

func newNetworkResponse(r *deploykit.NetworkReport) *NetworkResponse {
	if r == nil {
		return nil
	}
	resp := &NetworkResponse{Output: r.Output, Peers: make([]peerResponse, len(r.Peers))}
	if r.Problem != "" {
		text, params := r.Problem.Message()
		resp.Problem = &networkProblem{Code: r.Problem, Message: text.Format(params), Params: wireParams(params)}
	}
	for i, p := range r.Peers {
		resp.Peers[i] = peerResponse{ServerID: p.ServerID, State: p.State, Since: p.Since}
	}
	return resp
}

type carrierResponse struct {
	Carrier   deploykit.Carrier `json:"carrier"`
	Available bool              `json:"available"`
	Problem   *errorBody        `json:"problem,omitempty"`
}

func newCarrierResponses(carriers []deploykit.CarrierStatus) []carrierResponse {
	resp := make([]carrierResponse, len(carriers))
	for i, c := range carriers {
		resp[i] = carrierResponse{Carrier: c.Carrier, Available: c.Available, Problem: problemBody(c.Problem)}
	}
	return resp
}

func problemBody(e *deploykit.Error) *errorBody {
	if e == nil {
		return nil
	}
	body := newErrorBody(e)
	return &body
}

func handleServerIndex(logger *slog.Logger, servers deploykit.ServerService) http.Handler {
	type response struct {
		Servers []ServerResponse `json:"servers"`
		N       int              `json:"n"`
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		list, n, err := servers.FindServers(r.Context(), memberFromContext(r.Context()).OrganizationID, deploykit.ServerFilter{})
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		resp := response{Servers: make([]ServerResponse, len(list)), N: n}
		for i, s := range list {
			resp.Servers[i] = newServerResponse(s)
		}
		if err := encode(w, r, http.StatusOK, resp); err != nil {
			logger.ErrorContext(r.Context(), "encode response", "err", err)
		}
	})
}

func handleServerCreate(logger *slog.Logger, clouds deploykit.CloudService, agents deploykit.AgentService) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		member := memberFromContext(r.Context())
		if !deploykit.CanChangeServers(member) {
			writeError(w, r, logger, errChangeServers)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxLoginBodyBytes)
		req, err := decode[CreateServerRequest](w, r)
		if err != nil {
			writeError(w, r, logger, deploykit.Errorf(deploykit.EINVALID, "Invalid JSON body."))
			return
		}

		server := &deploykit.Server{ConnectionID: req.ConnectionID, Name: req.Name, Region: req.Region, Size: req.Size}
		server.SecurityUpdates = req.SecurityUpdates == nil || *req.SecurityUpdates
		brought := req.ConnectionID.IsZero()
		if brought {
			if err := setBrought(server, req.Address, req.SSHPort, req.ListenPort); err != nil {
				writeError(w, r, logger, err)
				return
			}
		}
		if err := clouds.CreateServer(r.Context(), member.OrganizationID, server); err != nil {
			writeError(w, r, logger, err)
			return
		}
		resp := newServerResponse(server)
		if brought {
			install, err := agents.Install(server, requestOrigin(r))
			if err != nil {
				writeError(w, r, logger, err)
				return
			}
			resp.Install = install
		}
		if err := encode(w, r, http.StatusCreated, resp); err != nil {
			logger.ErrorContext(r.Context(), "encode response", "err", err)
		}
	})
}

func setBrought(server *deploykit.Server, address string, sshPort, listenPort *int) error {
	var v deploykit.Invalid
	if address = strings.TrimSpace(address); address != "" {
		addr, err := netip.ParseAddr(address)
		switch {
		case err != nil || addr.Zone() != "":
			v.Add("address", deploykit.FieldInvalid, "Enter an IPv4 or IPv6 address.")
		case addr.Unmap().Is4():
			server.IPv4 = addr.Unmap()
		default:
			server.IPv6 = addr
		}
		server.SSHPort = 22
	}
	if sshPort != nil {
		server.SSHPort = *sshPort
	}
	if listenPort != nil {
		server.ListenPort = *listenPort
	}
	if v.Err() == nil {
		return nil
	}
	check := *server
	check.Name, check.Status = strings.TrimSpace(check.Name), deploykit.ServerRunning
	v.Merge(check.Validate())
	return v.Err()
}

func handleServerJoinCreate(logger *slog.Logger, agents deploykit.AgentService) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		member := memberFromContext(r.Context())
		if !deploykit.CanChangeServers(member) {
			writeError(w, r, logger, errChangeAgents)
			return
		}
		id, err := deploykit.ParseID[deploykit.Server](r.PathValue("server"))
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		server, err := agents.ReissueJoin(r.Context(), member.OrganizationID, id)
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		install, err := agents.Install(server, requestOrigin(r))
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		resp := newServerResponse(server)
		resp.Install = install
		if err := encode(w, r, http.StatusOK, resp); err != nil {
			logger.ErrorContext(r.Context(), "encode response", "err", err)
		}
	})
}

func handleServerUpgrade(logger *slog.Logger, agents deploykit.AgentService) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		member := memberFromContext(r.Context())
		if !deploykit.CanChangeServers(member) {
			writeError(w, r, logger, errChangeAgents)
			return
		}
		id, err := deploykit.ParseID[deploykit.Server](r.PathValue("server"))
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		if err := http.NewResponseController(w).SetWriteDeadline(time.Now().Add(deploykit.AgentUpgradeTimeout)); err != nil {
			writeError(w, r, logger, err)
			return
		}
		if err := agents.Upgrade(r.Context(), member.OrganizationID, id); err != nil {
			writeError(w, r, logger, err)
			return
		}
		w.WriteHeader(http.StatusAccepted)
	})
}

func handleServerAgentView(logger *slog.Logger, agents deploykit.AgentService) http.Handler {
	type response struct {
		*deploykit.AgentInfo
		Carriers []carrierResponse `json:"carriers"`
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, err := deploykit.ParseID[deploykit.Server](r.PathValue("server"))
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		info, err := agents.Info(r.Context(), memberFromContext(r.Context()).OrganizationID, id)
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		if err := encode(w, r, http.StatusOK, response{AgentInfo: info, Carriers: newCarrierResponses(info.Carriers)}); err != nil {
			logger.ErrorContext(r.Context(), "encode response", "err", err)
		}
	})
}

func handleServerView(logger *slog.Logger, servers deploykit.ServerService) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, err := deploykit.ParseID[deploykit.Server](r.PathValue("server"))
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		server, err := servers.FindServerByID(r.Context(), memberFromContext(r.Context()).OrganizationID, id)
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		if err := encode(w, r, http.StatusOK, newServerResponse(server)); err != nil {
			logger.ErrorContext(r.Context(), "encode response", "err", err)
		}
	})
}

func handleServerUpdate(logger *slog.Logger, clouds deploykit.CloudService) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		member := memberFromContext(r.Context())
		if !deploykit.CanChangeServers(member) {
			writeError(w, r, logger, errChangeServerSettings)
			return
		}
		id, err := deploykit.ParseID[deploykit.Server](r.PathValue("server"))
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxLoginBodyBytes)
		change, err := decode[deploykit.ServerChange](w, r)
		if err != nil {
			writeError(w, r, logger, deploykit.Errorf(deploykit.EINVALID, "Invalid JSON body."))
			return
		}
		server, err := clouds.ChangeServer(r.Context(), member.OrganizationID, id, change)
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		if err := encode(w, r, http.StatusOK, newServerResponse(server)); err != nil {
			logger.ErrorContext(r.Context(), "encode response", "err", err)
		}
	})
}

// The server is deleted at its provider after the response, so it
// answers 202 with the server marked deleting.
func handleServerDelete(logger *slog.Logger, clouds deploykit.CloudService) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		member := memberFromContext(r.Context())
		if !deploykit.CanChangeServers(member) {
			writeError(w, r, logger, errChangeServers)
			return
		}
		id, err := deploykit.ParseID[deploykit.Server](r.PathValue("server"))
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		server, err := clouds.DeleteServer(r.Context(), member.OrganizationID, id)
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		if err := encode(w, r, http.StatusAccepted, newServerResponse(server)); err != nil {
			logger.ErrorContext(r.Context(), "encode response", "err", err)
		}
	})
}

func handleServerForget(logger *slog.Logger, clouds deploykit.CloudService) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		member := memberFromContext(r.Context())
		if !deploykit.CanChangeServers(member) {
			writeError(w, r, logger, errChangeServers)
			return
		}
		id, err := deploykit.ParseID[deploykit.Server](r.PathValue("server"))
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		if err := clouds.ForgetServer(r.Context(), member.OrganizationID, id); err != nil {
			writeError(w, r, logger, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

// Only those who may make servers are offered their options, since
// listing them calls the provider with the connection's credentials.
func handleServerOptionsView(logger *slog.Logger, clouds deploykit.CloudService) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		member := memberFromContext(r.Context())
		if !deploykit.CanChangeServers(member) {
			writeError(w, r, logger, errChangeServers)
			return
		}
		id, err := deploykit.ParseID[deploykit.Connection](r.PathValue("connection"))
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		opts, err := clouds.ServerOptions(r.Context(), member.OrganizationID, id)
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		if opts.Regions == nil {
			opts.Regions = []deploykit.Region{}
		}
		if opts.Sizes == nil {
			opts.Sizes = []deploykit.Size{}
		}
		for i := range opts.Sizes {
			if opts.Sizes[i].Regions == nil {
				opts.Sizes[i].Regions = []deploykit.SizeRegion{}
			}
		}
		if err := encode(w, r, http.StatusOK, opts); err != nil {
			logger.ErrorContext(r.Context(), "encode response", "err", err)
		}
	})
}
