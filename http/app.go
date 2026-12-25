package http

import (
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strconv"

	"github.com/deploykitdev/deploykit"
)

const (
	defaultLogTail = 200
	maxLogTail     = 1000
	maxLogBytes    = 4 << 20

	maxDeploymentsPerPage = 100
)

var errRemoveApps = deploykit.Errorf(deploykit.EFORBIDDEN, "Only owners and admins can remove apps.")

type appResponse struct {
	*deploykit.App
	State       *appStateResponse `json:"state,omitempty"`
	SendProblem *errorBody        `json:"sendProblem,omitempty"`
}

type appStateResponse struct {
	DeploymentID deploykit.DeploymentID     `json:"deploymentId,omitzero"`
	Phase        deploykit.AppPhase         `json:"phase"`
	Problem      *appProblemBody            `json:"problem,omitempty"`
	Containers   []deploykit.ContainerState `json:"containers"`
	WentBackTo   []deploykit.ContainerState `json:"wentBackTo,omitempty"`
}

type appProblemBody struct {
	Code      deploykit.AppProblemCode `json:"code"`
	Message   string                   `json:"message"`
	Params    map[string]any           `json:"params,omitempty"`
	Container string                   `json:"container,omitempty"`
	Output    string                   `json:"output,omitempty"`
}

func newAppResponse(app *deploykit.App, sendProblem *deploykit.Error) appResponse {
	resp := appResponse{App: app, SendProblem: problemBody(sendProblem)}
	if s := app.State; s != nil {
		resp.State = &appStateResponse{
			DeploymentID: s.DeploymentID,
			Phase:        s.Phase,
			Problem:      newAppProblemBody(s.Problem),
			Containers:   append([]deploykit.ContainerState{}, s.Containers...),
			WentBackTo:   s.WentBackTo,
		}
	}
	return resp
}

func newAppProblemBody(p *deploykit.AppProblem) *appProblemBody {
	if p == nil {
		return nil
	}
	text, params := p.Message()
	return &appProblemBody{
		Code:      p.Code,
		Message:   text.Format(params),
		Params:    wireParams(params),
		Container: p.Container,
		Output:    p.Detail,
	}
}

type deploymentResponse struct {
	*deploykit.Deployment
	Problem *appProblemBody `json:"problem,omitempty"`
}

func newDeploymentResponse(d *deploykit.Deployment) deploymentResponse {
	return deploymentResponse{Deployment: d, Problem: newAppProblemBody(d.Problem)}
}

func handleAppIndex(logger *slog.Logger, apps deploykit.AppService, deployer deploykit.DeployService) http.Handler {
	type response struct {
		Apps []appResponse `json:"apps"`
		N    int           `json:"n"`
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		list, n, err := apps.FindApps(r.Context(), memberFromContext(r.Context()).OrganizationID, deploykit.AppFilter{})
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		resp := response{Apps: make([]appResponse, len(list)), N: n}
		for i, app := range list {
			resp.Apps[i] = newAppResponse(app, deployer.SendProblem(app.ServerID))
		}
		if err := encode(w, r, http.StatusOK, resp); err != nil {
			logger.ErrorContext(r.Context(), "encode response", "err", err)
		}
	})
}

func handleAppCreate(logger *slog.Logger, deployer deploykit.DeployService) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		member := memberFromContext(r.Context())
		install, err := decode[deploykit.AppInstall](w, r)
		if err != nil {
			writeError(w, r, logger, deploykit.Errorf(deploykit.EINVALID, "Invalid JSON body."))
			return
		}
		app, _, err := deployer.InstallApp(r.Context(), member.OrganizationID, member.UserID, &install)
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		if err := encode(w, r, http.StatusCreated, newAppResponse(app, deployer.SendProblem(app.ServerID))); err != nil {
			logger.ErrorContext(r.Context(), "encode response", "err", err)
		}
	})
}

func handleAppView(logger *slog.Logger, apps deploykit.AppService, deployer deploykit.DeployService) http.Handler {
	return withApp(logger, apps, func(w http.ResponseWriter, r *http.Request, app *deploykit.App) {
		if err := encode(w, r, http.StatusOK, newAppResponse(app, deployer.SendProblem(app.ServerID))); err != nil {
			logger.ErrorContext(r.Context(), "encode response", "err", err)
		}
	})
}

func handleAppUpdate(logger *slog.Logger, deployer deploykit.DeployService) http.Handler {
	type request struct {
		Name *string            `json:"name"`
		Want *deploykit.AppWant `json:"want"`
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, err := deploykit.ParseID[deploykit.App](r.PathValue("app"))
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		req, err := decode[request](w, r)
		if err != nil {
			writeError(w, r, logger, deploykit.Errorf(deploykit.EINVALID, "Invalid JSON body."))
			return
		}
		if req.Want != nil && *req.Want != deploykit.WantRunning && *req.Want != deploykit.WantStopped {
			var v deploykit.Invalid
			v.Add("want", deploykit.FieldInvalid, "Choose running or stopped.")
			writeError(w, r, logger, v.Err())
			return
		}
		app, err := deployer.UpdateApp(r.Context(), memberFromContext(r.Context()).OrganizationID, id, deploykit.AppUpdate{Name: req.Name, Want: req.Want})
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		if err := encode(w, r, http.StatusOK, newAppResponse(app, deployer.SendProblem(app.ServerID))); err != nil {
			logger.ErrorContext(r.Context(), "encode response", "err", err)
		}
	})
}

func handleAppDelete(logger *slog.Logger, deployer deploykit.DeployService) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		member := memberFromContext(r.Context())
		if !deploykit.CanRemoveApp(member) {
			writeError(w, r, logger, errRemoveApps)
			return
		}
		id, err := deploykit.ParseID[deploykit.App](r.PathValue("app"))
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		deleteVolumes, err := parseDeleteVolumes(r.URL.Query())
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		app, err := deployer.UpdateApp(r.Context(), member.OrganizationID, id, deploykit.AppUpdate{
			Want:          new(deploykit.WantRemoved),
			DeleteVolumes: &deleteVolumes,
		})
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		if err := encode(w, r, http.StatusAccepted, newAppResponse(app, deployer.SendProblem(app.ServerID))); err != nil {
			logger.ErrorContext(r.Context(), "encode response", "err", err)
		}
	})
}

func parseDeleteVolumes(q url.Values) (bool, error) {
	switch q.Get("deleteVolumes") {
	case "", "false":
		return false, nil
	case "true":
		return true, nil
	}
	var v deploykit.Invalid
	v.Add("deleteVolumes", deploykit.FieldInvalid, "Use true or false.")
	return false, v.Err()
}

func handleAppForget(logger *slog.Logger, apps deploykit.AppService) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		member := memberFromContext(r.Context())
		if !deploykit.CanRemoveApp(member) {
			writeError(w, r, logger, errRemoveApps)
			return
		}
		id, err := deploykit.ParseID[deploykit.App](r.PathValue("app"))
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		if err := apps.ForgetApp(r.Context(), member.OrganizationID, id); err != nil {
			writeError(w, r, logger, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

func handleAppSettingsView(logger *slog.Logger, apps deploykit.AppService, deployments deploykit.DeploymentService) http.Handler {
	type template struct {
		Domains []deploykit.TemplateDomain `json:"domains"`
		Ports   []deploykit.TemplatePort   `json:"ports"`
	}
	type response struct {
		DeploymentID deploykit.DeploymentID  `json:"deploymentId"`
		Domains      []deploykit.AppDomain   `json:"domains"`
		Ports        []deploykit.AppPort     `json:"ports"`
		Questions    []deploykit.AppQuestion `json:"questions"`
		Template     template                `json:"template"`
	}
	return withApp(logger, apps, func(w http.ResponseWriter, r *http.Request, app *deploykit.App) {
		plan, err := deployments.FindDeploymentPlan(r.Context(), app.OrganizationID, app.ID, app.DeploymentID)
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		if err := encode(w, r, http.StatusOK, response{
			DeploymentID: app.DeploymentID,
			Domains:      app.Domains,
			Ports:        app.Ports,
			Questions:    plan.Questions(),
			Template: template{
				Domains: append([]deploykit.TemplateDomain{}, plan.Template.Domains...),
				Ports:   append([]deploykit.TemplatePort{}, plan.Template.Ports...),
			},
		}); err != nil {
			logger.ErrorContext(r.Context(), "encode response", "err", err)
		}
	})
}

func handleAppFirstStepsView(logger *slog.Logger, apps deploykit.AppService, deployments deploykit.DeploymentService) http.Handler {
	type response struct {
		Steps []deploykit.AppStep `json:"steps"`
	}
	return withApp(logger, apps, func(w http.ResponseWriter, r *http.Request, app *deploykit.App) {
		plan, err := deployments.FindDeploymentPlan(r.Context(), app.OrganizationID, app.ID, app.DeploymentID)
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		if err := encode(w, r, http.StatusOK, response{Steps: plan.FirstSteps(app.Domains)}); err != nil {
			logger.ErrorContext(r.Context(), "encode response", "err", err)
		}
	})
}

func handleAppLogsView(logger *slog.Logger, apps deploykit.AppService, agents deploykit.AgentService) http.Handler {
	type response struct {
		Lines     []*deploykit.LogLine `json:"lines"`
		Truncated bool                 `json:"truncated,omitempty"`
	}
	return withApp(logger, apps, func(w http.ResponseWriter, r *http.Request, app *deploykit.App) {
		filter, err := parseLogFilter(r.URL.Query())
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		var newest newestLines
		if err := agents.Apps(app.OrganizationID, app.ServerID).ReadLogs(r.Context(), app.ID, filter, func(line *deploykit.LogLine) error {
			newest.add(line)
			return nil
		}); err != nil {
			writeError(w, r, logger, err)
			return
		}
		newest.trim()
		resp := response{Lines: append([]*deploykit.LogLine{}, newest.lines...), Truncated: newest.dropped}
		if err := encodeGzipped(w, r, http.StatusOK, resp); err != nil {
			logger.ErrorContext(r.Context(), "encode response", "err", err)
		}
	})
}

type newestLines struct {
	lines   []*deploykit.LogLine
	size    int
	dropped bool
}

func (n *newestLines) add(line *deploykit.LogLine) {
	n.lines = append(n.lines, line)
	if n.size += len(line.Text); n.size > 2*maxLogBytes {
		n.trim()
	}
}

func (n *newestLines) trim() {
	slices.SortStableFunc(n.lines, func(a, b *deploykit.LogLine) int { return a.Time.Compare(b.Time) })
	oldest := 0
	for ; n.size > maxLogBytes; oldest++ {
		n.size -= len(n.lines[oldest].Text)
		n.dropped = true
	}
	n.lines = slices.Delete(n.lines, 0, oldest)
}

func parseLogFilter(q url.Values) (deploykit.LogFilter, error) {
	var v deploykit.Invalid
	filter := deploykit.LogFilter{Container: q.Get("container"), Tail: parseCount(&v, q, "tail", defaultLogTail, maxLogTail)}
	if q.Has("after") {
		filter.After = parseTime(&v, q, "after")
	}
	return filter, v.Err()
}

func parseCount(v *deploykit.Invalid, q url.Values, field string, missing, most int) int {
	if !q.Has(field) {
		return missing
	}
	n, err := strconv.Atoi(q.Get(field))
	if err != nil || n < 1 || n > most {
		v.Add(field, deploykit.FieldInvalid, "Use a number from {min} to {max}.", deploykit.Params{"min": 1, "max": most})
	}
	return n
}

func handleDeploymentIndex(logger *slog.Logger, apps deploykit.AppService, deployments deploykit.DeploymentService) http.Handler {
	type response struct {
		Deployments []deploymentResponse `json:"deployments"`
		N           int                  `json:"n"`
	}
	return withApp(logger, apps, func(w http.ResponseWriter, r *http.Request, app *deploykit.App) {
		var v deploykit.Invalid
		q := r.URL.Query()
		filter := deploykit.DeploymentFilter{Limit: parseCount(&v, q, "limit", maxDeploymentsPerPage, maxDeploymentsPerPage)}
		if q.Has("offset") {
			offset, err := strconv.Atoi(q.Get("offset"))
			if err != nil || offset < 0 {
				v.Add("offset", deploykit.FieldInvalid, "Use a number from 0.")
			}
			filter.Offset = offset
		}
		if err := v.Err(); err != nil {
			writeError(w, r, logger, err)
			return
		}
		list, n, err := deployments.FindDeployments(r.Context(), app.OrganizationID, app.ID, filter)
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		resp := response{Deployments: make([]deploymentResponse, len(list)), N: n}
		for i, d := range list {
			resp.Deployments[i] = newDeploymentResponse(d)
		}
		if err := encode(w, r, http.StatusOK, resp); err != nil {
			logger.ErrorContext(r.Context(), "encode response", "err", err)
		}
	})
}

func handleDeploymentCreate(logger *slog.Logger, deployer deploykit.DeployService) http.Handler {
	type request struct {
		After      deploykit.DeploymentID `json:"after"`
		RollbackTo deploykit.DeploymentID `json:"rollbackTo"`
		deploykit.AppSettings
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		member := memberFromContext(r.Context())
		id, err := deploykit.ParseID[deploykit.App](r.PathValue("app"))
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		req, err := decode[request](w, r)
		if err != nil {
			writeError(w, r, logger, deploykit.Errorf(deploykit.EINVALID, "Invalid JSON body."))
			return
		}
		if req.After.IsZero() {
			var v deploykit.Invalid
			v.Add("after", deploykit.FieldRequired, "Name the deployment you saw last.")
			writeError(w, r, logger, v.Err())
			return
		}
		var next *deploykit.Deployment
		changesSettings := req.Domains != nil || req.Ports != nil || req.Answers != nil
		switch {
		case req.RollbackTo.IsZero():
			next, err = deployer.ChangeSettings(r.Context(), member.OrganizationID, member.UserID, id, req.After, &req.AppSettings)
		case changesSettings:
			err = deploykit.Errorf(deploykit.EINVALID, "Go back to a deployment or change settings, not both at once.")
		default:
			next, err = deployer.RollBack(r.Context(), member.OrganizationID, member.UserID, id, req.After, req.RollbackTo)
		}
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		if err := encode(w, r, http.StatusCreated, newDeploymentResponse(next)); err != nil {
			logger.ErrorContext(r.Context(), "encode response", "err", err)
		}
	})
}

func handleDeploymentView(logger *slog.Logger, apps deploykit.AppService, deployments deploykit.DeploymentService) http.Handler {
	return withApp(logger, apps, func(w http.ResponseWriter, r *http.Request, app *deploykit.App) {
		id, err := deploykit.ParseID[deploykit.Deployment](r.PathValue("deployment"))
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		d, err := deployments.FindDeploymentByID(r.Context(), app.OrganizationID, app.ID, id)
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		if err := encode(w, r, http.StatusOK, newDeploymentResponse(d)); err != nil {
			logger.ErrorContext(r.Context(), "encode response", "err", err)
		}
	})
}

func withApp(logger *slog.Logger, apps deploykit.AppService, next func(w http.ResponseWriter, r *http.Request, app *deploykit.App)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, err := deploykit.ParseID[deploykit.App](r.PathValue("app"))
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		app, err := apps.FindAppByID(r.Context(), memberFromContext(r.Context()).OrganizationID, id)
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		next(w, r, app)
	})
}
