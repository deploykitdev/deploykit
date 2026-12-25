package main

import (
	"context"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/sqlite"
)

type appBody struct {
	deploykit.App
	State *struct {
		DeploymentID deploykit.DeploymentID     `json:"deploymentId"`
		Phase        deploykit.AppPhase         `json:"phase"`
		Problem      *appProblem                `json:"problem"`
		Containers   []deploykit.ContainerState `json:"containers"`
	} `json:"state"`
	SendProblem *apiError `json:"sendProblem"`
}

type appProblem struct {
	Code      deploykit.AppProblemCode `json:"code"`
	Message   string                   `json:"message"`
	Container string                   `json:"container"`
	Output    string                   `json:"output"`
}

type deploymentBody struct {
	deploykit.Deployment
	Problem *appProblem `json:"problem"`
}

type settingsBody struct {
	DeploymentID deploykit.DeploymentID  `json:"deploymentId"`
	Domains      []deploykit.AppDomain   `json:"domains"`
	Questions    []deploykit.AppQuestion `json:"questions"`
	Template     struct {
		Domains []deploykit.TemplateDomain `json:"domains"`
	} `json:"template"`
}

func TestAppLifecycle(t *testing.T) {
	t.Parallel()
	a := startApps(t)
	member := mustLogIn(t, a.url, "cy@example.com", password)
	admin := mustLogIn(t, a.url, "ana@example.com", password)

	resp := mustDo(t, member, http.MethodPost, a.apps, a.install("outline", "Wiki", 3000, `{"OIDC_CLIENT_ID":"deploykit","OIDC_CLIENT_SECRET":"hunter2"}`))
	mustStatus(t, resp, http.StatusCreated)
	var app appBody
	mustDecode(t, resp, &app)
	if app.Name != "Wiki" || app.Template != "outline" || app.Want != deploykit.WantRunning || app.DeploymentID.IsZero() || app.State != nil {
		t.Fatalf("app=%+v, want it to be running, with nothing reported yet", app)
	}
	url := a.apps + "/" + app.ID.String()

	var list struct {
		Apps []appBody `json:"apps"`
		N    int       `json:"n"`
	}
	mustDecode(t, mustDo(t, member, http.MethodGet, a.apps, ""), &list)
	if list.N != 1 || len(list.Apps) != 1 || list.Apps[0].ID != app.ID {
		t.Fatalf("apps=%+v, want the one", list)
	}

	settingsText := mustBody(t, mustDo(t, member, http.MethodGet, url+"/settings", ""))
	if strings.Contains(settingsText, "hunter2") || !strings.Contains(settingsText, `"answer":"deploykit"`) {
		t.Fatalf("settings=%s, want the answers but no password", settingsText)
	}
	var settings settingsBody
	mustDecode(t, mustDo(t, member, http.MethodGet, url+"/settings", ""), &settings)
	if settings.DeploymentID != app.DeploymentID || len(settings.Domains) != 1 || len(settings.Template.Domains) != 1 || len(settings.Questions) != 5 {
		t.Fatalf("settings=%+v", settings)
	}

	if !strings.Contains(settingsText, `"ports":[]}`) {
		t.Errorf("settings=%s, want an empty list for the ports the entry doesn't have", settingsText)
	}

	first := app.DeploymentID
	a.mustRecord(t, &deploykit.AppState{AppID: app.ID, DeploymentID: first, Phase: deploykit.AppRunning})

	deployments := url + "/deployments"
	resp = mustDo(t, member, http.MethodPost, deployments, `{"after":"`+first.String()+`","domains":[{"name":"web","host":"10.0.0.5","hostPort":3100}]}`)
	mustStatus(t, resp, http.StatusCreated)
	var second deploymentBody
	mustDecode(t, resp, &second)
	if second.Status != deploykit.DeploymentInProgress || second.Domains[0].HostPort != 3100 || second.CreatedBy != a.member.UserID {
		t.Fatalf("deployment=%+v", second)
	}
	plan := a.mustPlan(t, app.ID, second.ID)
	if plan.Answers["OIDC_CLIENT_SECRET"] != "hunter2" {
		t.Error("a password that wasn't sent again was lost")
	}

	exitCode := 1
	a.mustRecord(t, &deploykit.AppState{
		AppID: app.ID, DeploymentID: second.ID, Phase: deploykit.AppFailed,
		Problem:    &deploykit.AppProblem{Code: deploykit.ProblemExited, Container: "outline", ExitCode: &exitCode, Detail: "boom"},
		Containers: []deploykit.ContainerState{{Name: "outline", Status: deploykit.ContainerExited, ExitCode: &exitCode}},
	})
	want := appProblem{Code: deploykit.ProblemExited, Message: "outline ended with code 1.", Container: "outline", Output: "boom"}
	var failed appBody
	mustDecode(t, mustDo(t, member, http.MethodGet, url, ""), &failed)
	if s := failed.State; s == nil || s.Phase != deploykit.AppFailed || s.DeploymentID != second.ID || s.Problem == nil || *s.Problem != want || len(s.Containers) != 1 {
		t.Fatalf("state=%+v, want the failure", s)
	}
	mustDecode(t, mustDo(t, member, http.MethodGet, deployments+"/"+second.ID.String(), ""), &second)
	if second.Status != deploykit.DeploymentFailed || second.Problem == nil || *second.Problem != want {
		t.Fatalf("deployment=%+v, want it failed", second)
	}

	mustError(t, mustDo(t, member, http.MethodPost, deployments, `{"after":"`+second.ID.String()+`","rollbackTo":"`+second.ID.String()+`"}`), http.StatusConflict, "This deployment hasn't succeeded, so there is nothing to go back to.")
	resp = mustDo(t, member, http.MethodPost, deployments, `{"after":"`+second.ID.String()+`","rollbackTo":"`+first.String()+`"}`)
	mustStatus(t, resp, http.StatusCreated)
	var back deploymentBody
	mustDecode(t, resp, &back)
	if back.RollbackTo != first || back.Domains[0].HostPort != 3000 {
		t.Fatalf("deployment=%+v, want the first one's address", back)
	}

	var history struct {
		Deployments []deploymentBody `json:"deployments"`
		N           int              `json:"n"`
	}
	mustDecode(t, mustDo(t, member, http.MethodGet, deployments+"?limit=2", ""), &history)
	if history.N != 3 || len(history.Deployments) != 2 || history.Deployments[0].ID != back.ID || history.Deployments[1].ID != second.ID {
		t.Fatalf("history=%+v, want the newest 2 of 3", history)
	}

	mustDecode(t, mustDo(t, member, http.MethodPatch, url, `{"name":" Docs ","want":"stopped"}`), &app)
	if app.Name != "Docs" || app.Want != deploykit.WantStopped {
		t.Fatalf("app=%+v, want it renamed and stopped", app)
	}

	mustError(t, mustDo(t, admin, http.MethodPost, url+"/forget", ""), http.StatusConflict, "Remove this app before you forget it.")
	resp = mustDo(t, admin, http.MethodDelete, url+"?deleteVolumes=true", "")
	mustStatus(t, resp, http.StatusAccepted)
	mustDecode(t, resp, &app)
	if app.Want != deploykit.WantRemoved || !app.DeleteVolumes {
		t.Fatalf("app=%+v, want it being removed with its data", app)
	}
	mustError(t, mustDo(t, member, http.MethodPatch, url, `{"want":"running"}`), http.StatusConflict, "This app is being removed.")
	mustStatus(t, mustDo(t, admin, http.MethodPost, url+"/forget", ""), http.StatusNoContent)
	mustError(t, mustDo(t, admin, http.MethodGet, url, ""), http.StatusNotFound, "App not found.")
}

func TestAppDelete_KeepsDataUnlessAsked(t *testing.T) {
	t.Parallel()
	a := startApps(t)
	admin := mustLogIn(t, a.url, "ana@example.com", password)
	app := a.mustInstall(t, admin, "Wiki", 3000)
	url := a.apps + "/" + app.ID.String()

	e := mustError(t, mustDo(t, admin, http.MethodDelete, url+"?deleteVolumes=yes", ""), http.StatusBadRequest, "Check the fields below.")
	mustFieldErrors(t, e, map[string][]string{"deleteVolumes": {deploykit.FieldInvalid}})

	mustDecode(t, mustDo(t, admin, http.MethodDelete, url, ""), &app)
	if app.Want != deploykit.WantRemoved || app.DeleteVolumes {
		t.Fatalf("app=%+v, want it being removed and its data kept", app)
	}
}

func TestAppView_BeforeAnyContainer(t *testing.T) {
	t.Parallel()
	a := startApps(t)
	member := mustLogIn(t, a.url, "cy@example.com", password)
	app := a.mustInstall(t, member, "Wiki", 3000)
	a.mustRecord(t, &deploykit.AppState{AppID: app.ID, DeploymentID: app.DeploymentID, Phase: deploykit.AppPulling})
	if body := mustBody(t, mustDo(t, member, http.MethodGet, a.apps+"/"+app.ID.String(), "")); !strings.Contains(body, `"containers":[]`) {
		t.Fatalf("body=%s, want an empty list of containers", body)
	}
}

func TestAppFirstSteps(t *testing.T) {
	t.Parallel()
	a := startApps(t)
	member := mustLogIn(t, a.url, "cy@example.com", password)
	resp := mustDo(t, member, http.MethodPost, a.apps, `{"serverId":"`+a.server.ID.String()+`","template":"nextcloud","name":"Files","domains":[{"name":"web","host":"10.0.0.5","hostPort":3000}]}`)
	mustStatus(t, resp, http.StatusCreated)
	var app appBody
	mustDecode(t, resp, &app)

	resp = mustDo(t, member, http.MethodGet, a.apps+"/"+app.ID.String()+"/first-steps", "")
	if got := resp.Header.Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control=%q, want no-store: the answer has a password", got)
	}
	var body struct{ Steps []deploykit.AppStep }
	mustDecode(t, resp, &body)
	password := a.mustPlan(t, app.ID, app.DeploymentID).Secrets["ADMIN_PASSWORD"]
	if len(body.Steps) != 1 || body.Steps[0].Open != "http://10.0.0.5:3000" || len(body.Steps[0].Show) != 1 || password == "" || body.Steps[0].Show[0].Value != password {
		t.Fatalf("steps=%+v, want where to log in and the password", body.Steps)
	}
}

func TestApps_ErrInvalid(t *testing.T) {
	t.Parallel()
	a := startApps(t)
	admin := mustLogIn(t, a.url, "ana@example.com", password)
	app := a.mustInstall(t, admin, "Wiki", 3000)
	url := a.apps + "/" + app.ID.String()

	for _, tt := range []struct {
		name, method, url, body string
		status                  int
		fields                  map[string][]string
	}{
		{"InstallNothing", http.MethodPost, a.apps, `{"template":"outline"}`, http.StatusBadRequest, map[string][]string{
			"serverId": {deploykit.FieldRequired}, "name": {deploykit.FieldRequired}, "domains.web.host": {deploykit.FieldRequired}, "domains.web.hostPort": {deploykit.FieldRequired},
		}},
		{"PortTaken", http.MethodPost, a.apps, a.install("uptime-kuma", "Status", 3000, `{}`), http.StatusConflict, map[string][]string{"domains.web.hostPort": {deploykit.FieldTaken}}},
		{"NameTaken", http.MethodPost, a.apps, a.install("uptime-kuma", "Wiki", 3001, `{}`), http.StatusConflict, map[string][]string{"name": {deploykit.FieldTaken}}},
		{"RemoveThroughUpdate", http.MethodPatch, url, `{"want":"removed"}`, http.StatusBadRequest, map[string][]string{"want": {deploykit.FieldInvalid}}},
		{"DeployAfterNothing", http.MethodPost, url + "/deployments", `{}`, http.StatusBadRequest, map[string][]string{"after": {deploykit.FieldRequired}}},
		{"UnknownAnswer", http.MethodPost, url + "/deployments", `{"after":"` + app.DeploymentID.String() + `","answers":{"NOPE":"x"}}`, http.StatusBadRequest, map[string][]string{"answers.NOPE": {deploykit.FieldInvalid}}},
		{"Page", http.MethodGet, url + "/deployments?limit=1000&offset=-1", "", http.StatusBadRequest, map[string][]string{"limit": {deploykit.FieldInvalid}, "offset": {deploykit.FieldInvalid}}},
		{"Logs", http.MethodGet, url + "/logs?tail=0&after=earlier", "", http.StatusBadRequest, map[string][]string{"tail": {deploykit.FieldInvalid}, "after": {deploykit.FieldInvalid}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			resp := mustDo(t, admin, tt.method, tt.url, tt.body)
			var body struct{ Error apiError }
			mustStatus(t, resp, tt.status)
			mustDecode(t, resp, &body)
			mustFieldErrors(t, body.Error, tt.fields)
		})
	}

	both := `{"after":"` + app.DeploymentID.String() + `","rollbackTo":"` + app.DeploymentID.String() + `","answers":{}}`
	mustError(t, mustDo(t, admin, http.MethodPost, url+"/deployments", both), http.StatusBadRequest, "Go back to a deployment or change settings, not both at once.")
	mustError(t, mustDo(t, admin, http.MethodPost, a.apps, `{`), http.StatusBadRequest, "Invalid JSON body.")
	mustError(t, mustDo(t, admin, http.MethodPost, a.apps, a.install("nope", "Nope", 3005, `{}`)), http.StatusNotFound, "The catalog has no app with this name.")
	mustError(t, mustDo(t, admin, http.MethodGet, url+"/logs", ""), http.StatusConflict, "The server's agent isn't connected.")
}

func TestApps_OfAnotherOrganization(t *testing.T) {
	t.Parallel()
	a := startApps(t)
	owner := mustLogIn(t, a.url, "jo@example.com", password)
	app := a.mustInstall(t, owner, "Wiki", 3000)
	other := a.mustInstall(t, owner, "Notes", 3001)

	eve := mustLogIn(t, a.url, "eve@example.com", password)
	evesApps := a.url + "/api/organizations/" + a.outsider.OrganizationID.String() + "/apps"
	url := evesApps + "/" + app.ID.String()
	after := `{"after":"` + app.DeploymentID.String() + `"}`
	for _, tt := range []struct{ method, url, body, want string }{
		{http.MethodGet, url, "", "App not found."},
		{http.MethodPatch, url, `{"want":"stopped"}`, "App not found."},
		{http.MethodDelete, url, "", "App not found."},
		{http.MethodPost, url + "/forget", "", "App not found."},
		{http.MethodGet, url + "/settings", "", "App not found."},
		{http.MethodGet, url + "/first-steps", "", "App not found."},
		{http.MethodGet, url + "/logs", "", "App not found."},
		{http.MethodGet, url + "/deployments", "", "App not found."},
		{http.MethodPost, url + "/deployments", after, "App not found."},
		{http.MethodGet, url + "/deployments/" + app.DeploymentID.String(), "", "App not found."},
		{http.MethodPost, evesApps, a.install("uptime-kuma", "Mine", 3005, `{}`), "Server not found."},
	} {
		mustError(t, mustDo(t, eve, tt.method, tt.url, tt.body), http.StatusNotFound, tt.want)
	}

	othersURL := a.apps + "/" + other.ID.String() + "/deployments"
	mustError(t, mustDo(t, owner, http.MethodGet, othersURL+"/"+app.DeploymentID.String(), ""), http.StatusNotFound, "Deployment not found.")
	mustError(t, mustDo(t, owner, http.MethodPost, othersURL, after), http.StatusConflict, "This app was deployed again meanwhile. Check it and try again.")
	mustError(t, mustDo(t, owner, http.MethodPost, othersURL, `{"after":"`+other.DeploymentID.String()+`","rollbackTo":"`+app.DeploymentID.String()+`"}`), http.StatusNotFound, "Deployment not found.")

	var got appBody
	mustDecode(t, mustDo(t, owner, http.MethodGet, a.apps+"/"+app.ID.String(), ""), &got)
	if got.Want != deploykit.WantRunning || got.DeploymentID != app.DeploymentID {
		t.Fatalf("app=%+v, want it unchanged", got)
	}
}

type appServer struct {
	*organization
	server *deploykit.Server
	apps   string
}

func startApps(t *testing.T) *appServer {
	t.Helper()
	o := startOrganizationWith(t, noEnv, "--catalog-url", mustCatalogURL(t, "../../catalog/testdata"))
	a := &appServer{organization: o, server: &deploykit.Server{Name: "home", Status: deploykit.ServerReady}}
	if err := sqlite.NewServerService(o.db).CreateServer(context.Background(), o.org.ID, a.server); err != nil {
		t.Fatal(err)
	}
	a.apps = o.url + "/api/organizations/" + o.org.ID.String() + "/apps"
	return a
}

func (a *appServer) install(template, name string, port int, answers string) string {
	return `{"serverId":"` + a.server.ID.String() + `","template":"` + template + `","name":"` + name + `","domains":[{"name":"web","host":"10.0.0.5","hostPort":` + strconv.Itoa(port) + `}],"answers":` + answers + `}`
}

func (a *appServer) mustInstall(tb testing.TB, client *http.Client, name string, port int) appBody {
	tb.Helper()
	resp := mustDo(tb, client, http.MethodPost, a.apps, a.install("outline", name, port, `{}`))
	mustStatus(tb, resp, http.StatusCreated)
	var app appBody
	mustDecode(tb, resp, &app)
	return app
}

func (a *appServer) mustRecord(tb testing.TB, state *deploykit.AppState) {
	tb.Helper()
	if err := sqlite.NewServerAppService(a.db, nil).RecordAppState(context.Background(), a.org.ID, a.server.ID, state); err != nil {
		tb.Fatal(err)
	}
}

func (a *appServer) mustPlan(tb testing.TB, appID deploykit.AppID, id deploykit.DeploymentID) *deploykit.DeploymentPlan {
	tb.Helper()
	sealer, err := deploykit.NewSealer(deploykit.Keyring{Current: mustReadKeyFile(tb, filepath.Join(a.dataDir, "key"))}, "deployment plan")
	if err != nil {
		tb.Fatal(err)
	}
	plan, err := sqlite.NewDeploymentService(a.db, sealer).FindDeploymentPlan(context.Background(), a.org.ID, appID, id)
	if err != nil {
		tb.Fatal(err)
	}
	return plan
}
