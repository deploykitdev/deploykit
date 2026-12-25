package deploykit_test

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"os"
	"reflect"
	"slices"
	"testing"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/catalog"
	"github.com/deploykitdev/deploykit/internal/sqlitetest"
	"github.com/deploykitdev/deploykit/mock"
	"github.com/deploykitdev/deploykit/sqlite"
)

func TestDeployer_InstallApp(t *testing.T) {
	t.Parallel()

	t.Run("OK", func(t *testing.T) {
		t.Parallel()
		f := newDeployerFixture(newWiki())
		orgID, by := newOrgID(), deploykit.UserID{7}
		install := newWikiInstall()
		install.Name = "  Team wiki "

		app, first, err := f.deployer.InstallApp(t.Context(), orgID, by, install)
		if err != nil {
			t.Fatal(err)
		}
		if f.orgID != orgID || f.app != app || f.first != first {
			t.Fatal("what was stored isn't what was returned, or is another organization's")
		}
		wantApp := &deploykit.App{
			ServerID: install.ServerID,
			Name:     "Team wiki",
			Template: "wiki",
			Domains:  []deploykit.AppDomain{{Name: "web", Host: "192.168.1.20", HostPort: 3001}},
			Ports: []deploykit.AppPort{
				{Name: "ssh", Protocol: deploykit.ProtocolTCP, HostPort: 2222},
				{Name: "media", Protocol: deploykit.ProtocolUDP, HostPort: 10000},
			},
			Want: deploykit.WantRunning,
		}
		if !reflect.DeepEqual(app, wantApp) {
			t.Errorf("app=%+v, want %+v", app, wantApp)
		}
		if first.Version != "1.2.0" || first.CreatedBy != by {
			t.Errorf("deployment=%+v, want version 1.2.0 by whoever installed it", first)
		}

		plan := f.plan
		password := plan.Needs["needs.db.password"]
		if password == "" || plan.Secrets["SECRET"] == "" {
			t.Fatalf("Needs=%v Secrets=%v, want both made", plan.Needs, plan.Secrets)
		}
		if want := map[string]string{"TITLE": "Mine", "COLOR": "blue"}; !maps.Equal(plan.Answers, want) {
			t.Errorf("Answers=%v, want %v", plan.Answers, want)
		}
		env := map[string]string{}
		for _, e := range plan.Spec.Container("web").Environment {
			env[e.Name] = *e.Value
		}
		wantEnv := map[string]string{
			"URL":      "http://192.168.1.20:3001",
			"SSH_PORT": "2222",
			"DB":       "postgres://app:" + password + "@deploykit-db:5432/app",
			"SECRET":   plan.Secrets["SECRET"],
			"TITLE":    "Mine",
			"COLOR":    "blue",
		}
		if !maps.Equal(env, wantEnv) {
			t.Errorf("environment=%v, want %v", env, wantEnv)
		}
		if plan.Spec.Container("deploykit-db") == nil {
			t.Error("the database it needs isn't one of its containers")
		}
		wantPorts := []deploykit.PortSpec{
			{Container: "web", Port: 80, Protocol: deploykit.ProtocolTCP, HostIP: netip.Addr{}, HostPort: 3001},
			{Container: "web", Port: 22, Protocol: deploykit.ProtocolTCP, HostIP: netip.Addr{}, HostPort: 2222},
			{Container: "web", Port: 10000, Protocol: deploykit.ProtocolUDP, HostIP: netip.Addr{}, HostPort: 10000},
		}
		if !slices.Equal(plan.Spec.Ports, wantPorts) {
			t.Errorf("ports=%v, want %v", plan.Spec.Ports, wantPorts)
		}
	})

	t.Run("EachInstallHasItsOwnSecrets", func(t *testing.T) {
		t.Parallel()
		f := newDeployerFixture(newWiki())
		var plans []*deploykit.DeploymentPlan
		for range 2 {
			if _, _, err := f.deployer.InstallApp(t.Context(), newOrgID(), deploykit.UserID{7}, newWikiInstall()); err != nil {
				t.Fatal(err)
			}
			plans = append(plans, f.plan)
		}
		if plans[0].Secrets["SECRET"] == plans[1].Secrets["SECRET"] || plans[0].Needs["needs.db.password"] == plans[1].Needs["needs.db.password"] {
			t.Error("two installs share a secret")
		}
	})

	for engine, want := range map[deploykit.DatabaseEngine]string{
		deploykit.EnginePostgres: "5432",
		deploykit.EngineMySQL:    "3306",
		deploykit.EngineMariaDB:  "3306",
	} {
		t.Run("UsualDatabasePort/"+string(engine), func(t *testing.T) {
			t.Parallel()
			template := newWiki()
			template.Needs[0].Engine = engine
			f := newDeployerFixture(template)
			if _, _, err := f.deployer.InstallApp(t.Context(), newOrgID(), deploykit.UserID{7}, newWikiInstall()); err != nil {
				t.Fatal(err)
			}
			if got := f.plan.Needs["needs.db.port"]; got != want {
				t.Errorf("port=%s, want %s", got, want)
			}
		})
	}

	for _, tt := range []struct {
		name   string
		change func(*deploykit.AppInstall)
		want   []string
	}{
		{"NothingFilledIn", func(in *deploykit.AppInstall) { *in = deploykit.AppInstall{Template: "wiki"} }, []string{
			"answers.TITLE required", "domains.web.host required", "domains.web.hostPort required",
			"name required", "ports.ssh.hostPort required", "serverId required",
		}},
		{"BlankName", func(in *deploykit.AppInstall) { in.Name = " " }, []string{"name required"}},
		{"ThroughTheProxyWhichIsNotBuiltYet", func(in *deploykit.AppInstall) {
			in.Domains = []deploykit.AppDomain{{Name: "web", Host: "wiki.example.com"}}
		}, []string{"domains.web.hostPort required"}},
		{"UnknownDomain", func(in *deploykit.AppInstall) {
			in.Domains = append(in.Domains, deploykit.AppDomain{Name: "admin", Host: "10.0.0.1", HostPort: 4000})
		}, []string{"domains.admin invalid"}},
		{"DomainTwice", func(in *deploykit.AppInstall) {
			in.Domains = append(in.Domains, deploykit.AppDomain{Name: "web", Host: "10.0.0.1", HostPort: 4000})
		}, []string{"domains.web invalid"}},
		{"UnknownPort", func(in *deploykit.AppInstall) {
			in.Ports = append(in.Ports, deploykit.AppPort{Name: "admin", HostPort: 4000})
		}, []string{"ports.admin invalid"}},
		{"AnotherProtocol", func(in *deploykit.AppInstall) { in.Ports[0].Protocol = deploykit.ProtocolUDP }, []string{"ports.ssh.protocol invalid"}},
		{"AnotherNumberForAFixedPort", func(in *deploykit.AppInstall) {
			in.Ports = append(in.Ports, deploykit.AppPort{Name: "media", HostPort: 10001})
		}, []string{"ports.media.hostPort invalid"}},
		{"PortUsedTwice", func(in *deploykit.AppInstall) { in.Ports[0].HostPort = 3001 }, []string{"ports.ssh.hostPort invalid"}},
		{"Answers", func(in *deploykit.AppInstall) { in.Answers = map[string]string{"COLOR": "pink", "SECRET": "mine"} }, []string{
			"answers.COLOR invalid", "answers.SECRET invalid", "answers.TITLE required",
		}},
	} {
		t.Run("ErrInvalid/"+tt.name, func(t *testing.T) {
			t.Parallel()
			f := newDeployerFixture(newWiki())
			install := newWikiInstall()
			tt.change(install)
			_, _, err := f.deployer.InstallApp(t.Context(), newOrgID(), deploykit.UserID{7}, install)
			var got []string
			for _, field := range deploykit.ErrorFields(err) {
				got = append(got, field.Field+" "+field.Code)
			}
			slices.Sort(got)
			if !slices.Equal(got, tt.want) {
				t.Errorf("fields=%q, want %q (err=%v)", got, tt.want, err)
			}
			if f.plan != nil {
				t.Error("it was stored")
			}
		})
	}

	t.Run("ErrNotInTheCatalog", func(t *testing.T) {
		t.Parallel()
		f := newDeployerFixture(newWiki())
		install := newWikiInstall()
		install.Template = "gone"
		if _, _, err := f.deployer.InstallApp(t.Context(), newOrgID(), deploykit.UserID{7}, install); deploykit.ErrorCode(err) != deploykit.ENOTFOUND {
			t.Fatalf("err=%v, want ENOTFOUND", err)
		}
	})

	t.Run("ErrStorage", func(t *testing.T) {
		t.Parallel()
		f := newDeployerFixture(newWiki())
		f.err = errors.New("disk on fire")
		app, first, err := f.deployer.InstallApp(t.Context(), newOrgID(), deploykit.UserID{7}, newWikiInstall())
		if !errors.Is(err, f.err) || app != nil || first != nil {
			t.Fatalf("app=%v deployment=%v err=%v, want only the error", app, first, err)
		}
	})
}

func TestDeployer_InstallApp_RealApps(t *testing.T) {
	t.Parallel()
	entries, err := catalog.Read(os.DirFS("catalog/testdata"))
	if err != nil {
		t.Fatal(err)
	}
	slugs, err := entries.Slugs()
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	db := sqlitetest.MustOpenDB(t)
	user := MustCreateUser(t, ctx, db, &deploykit.User{Name: "Jo", Email: "jo@example.com"})
	org := &deploykit.Organization{Name: "Acme", Type: deploykit.OrganizationShared}
	if err := sqlite.NewOrganizationService(db).CreateOrganization(ctx, org, user.ID); err != nil {
		t.Fatal(err)
	}
	sealer, err := deploykit.NewSealer(deploykit.Keyring{Current: deploykit.NewKey()}, "deployment plan")
	if err != nil {
		t.Fatal(err)
	}

	for i, slug := range slugs {
		template, err := entries.FindTemplate(slug)
		if err != nil {
			t.Fatal(err)
		}
		server := &deploykit.Server{Name: fmt.Sprintf("server-%d", i), Status: deploykit.ServerRunning}
		if err := sqlite.NewServerService(db).CreateServer(ctx, org.ID, server); err != nil {
			t.Fatal(err)
		}
		install := &deploykit.AppInstall{ServerID: server.ID, Template: slug, Name: template.Name, Answers: map[string]string{}}
		for i, d := range template.Domains {
			install.Domains = append(install.Domains, deploykit.AppDomain{Name: d.Name, Host: "192.168.1.20", HostPort: 3000 + i})
		}
		for i, p := range template.Ports {
			if !p.Fixed {
				install.Ports = append(install.Ports, deploykit.AppPort{Name: p.Name, HostPort: 4000 + i})
			}
		}
		for _, x := range template.Variables {
			if x.Ask == nil || x.Ask.Default != "" || x.Ask.Optional {
				continue
			}
			switch {
			case len(x.Ask.Options) > 0:
				install.Answers[x.Name] = x.Ask.Options[0].Value
			case x.Ask.Type == deploykit.QuestionEmail:
				install.Answers[x.Name] = "jo@example.com"
			default:
				install.Answers[x.Name] = "example.com"
			}
		}

		deployer := deploykit.NewDeployer(catalogOf(template), sqlite.NewAppService(db, sealer), deploykit.NewAppSender(nil, nil))
		app, _, err := deployer.InstallApp(ctx, org.ID, user.ID, install)
		if err != nil {
			t.Errorf("%s: %v %v", slug, err, deploykit.ErrorFields(err))
			continue
		}
		spec, err := sqlite.NewServerAppService(db, sealer).FindServerSpec(ctx, org.ID, server.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(spec.Apps) != 1 || spec.Apps[0].AppID != app.ID {
			t.Fatalf("%s: its server is told to run %+v", slug, spec.Apps)
		}
		if want := len(template.Containers) + len(template.Needs); len(spec.Apps[0].Containers) != want {
			t.Errorf("%s: %d containers, want %d", slug, len(spec.Apps[0].Containers), want)
		}
	}
}

type deployerFixture struct {
	deployer *deploykit.Deployer
	err      error

	orgID deploykit.OrganizationID
	app   *deploykit.App
	first *deploykit.Deployment
	plan  *deploykit.DeploymentPlan
}

func newDeployerFixture(template *deploykit.Template) *deployerFixture {
	f := &deployerFixture{}
	f.deployer = deploykit.NewDeployer(catalogOf(template), &mock.AppService{
		CreateAppFn: func(ctx context.Context, orgID deploykit.OrganizationID, app *deploykit.App, first *deploykit.Deployment, plan *deploykit.DeploymentPlan) error {
			f.orgID, f.app, f.first, f.plan = orgID, app, first, plan
			return f.err
		},
	}, deploykit.NewAppSender(nil, nil))
	return f
}

func catalogOf(templates ...*deploykit.Template) *mock.CatalogService {
	return &mock.CatalogService{FindCatalogFn: func(context.Context) (*deploykit.Catalog, error) {
		return &deploykit.Catalog{Templates: templates}, nil
	}}
}

func newWiki() *deploykit.Template {
	return &deploykit.Template{
		Slug:    "wiki",
		Version: "1.2.0",
		Domains: []deploykit.TemplateDomain{{Name: "web", Container: "web", Port: 80}},
		Ports: []deploykit.TemplatePort{
			{Name: "ssh", Container: "web", Port: 22, Protocol: deploykit.ProtocolTCP, Prefer: 2222},
			{Name: "media", Container: "web", Port: 10000, Protocol: deploykit.ProtocolUDP, Fixed: true},
		},
		Needs: []deploykit.TemplateNeed{{Name: "db", Engine: deploykit.EnginePostgres, Version: "16"}},
		Variables: []deploykit.TemplateVariable{
			{Name: "URL", From: "domains.web.url"},
			{Name: "SSH_PORT", From: "ports.ssh.port"},
			{Name: "DB", From: "needs.db.url"},
			{Name: "SECRET", Generate: &deploykit.TemplateSecret{Kind: deploykit.SecretPassword}},
			{Name: "TITLE", Ask: &deploykit.TemplateQuestion{}},
			{Name: "COLOR", Ask: &deploykit.TemplateQuestion{Default: "blue", Options: []deploykit.TemplateOption{{Value: "red"}, {Value: "blue"}}}},
		},
		Containers: []deploykit.TemplateContainer{{Name: "web", Image: "wiki:1.2.0", Environment: []deploykit.TemplateEnv{
			{Name: "URL"}, {Name: "SSH_PORT"}, {Name: "DB"}, {Name: "SECRET"}, {Name: "TITLE"}, {Name: "COLOR"},
		}}},
	}
}

func newWikiInstall() *deploykit.AppInstall {
	return &deploykit.AppInstall{
		ServerID: newServerID(),
		Template: "wiki",
		Name:     "Wiki",
		Domains:  []deploykit.AppDomain{{Name: "web", Host: "192.168.1.20", HostPort: 3001}},
		Ports:    []deploykit.AppPort{{Name: "ssh", HostPort: 2222}},
		Answers:  map[string]string{"TITLE": "Mine"},
	}
}
