package deploykit

import (
	"context"
	"maps"
	"net/netip"
	"strings"
)

type AppInstall struct {
	ServerID ServerID          `json:"serverId"`
	Template string            `json:"template"`
	Name     string            `json:"name"`
	Domains  []AppDomain       `json:"domains"`
	Ports    []AppPort         `json:"ports"`
	Answers  map[string]string `json:"answers"`
}

type DeployService interface {
	InstallApp(ctx context.Context, orgID OrganizationID, by UserID, install *AppInstall) (*App, *Deployment, error)

	UpdateApp(ctx context.Context, orgID OrganizationID, id AppID, upd AppUpdate) (*App, error)
}

var _ DeployService = (*Deployer)(nil)

type Deployer struct {
	catalog CatalogService
	apps    AppService
	sender  *AppSender
}

func NewDeployer(catalog CatalogService, apps AppService, sender *AppSender) *Deployer {
	return &Deployer{catalog: catalog, apps: apps, sender: sender}
}

func (d *Deployer) InstallApp(ctx context.Context, orgID OrganizationID, by UserID, install *AppInstall) (*App, *Deployment, error) {
	catalog, err := d.catalog.FindCatalog(ctx)
	if err != nil {
		return nil, nil, err
	}
	template, err := catalog.FindTemplate(install.Template)
	if err != nil {
		return nil, nil, err
	}

	var v Invalid
	app := &App{
		ServerID: install.ServerID,
		Name:     strings.TrimSpace(install.Name),
		Template: template.Slug,
		Domains:  template.placeDomains(&v, install.Domains),
		Ports:    template.placePorts(&v, install.Ports),
		Want:     WantRunning,
	}
	v.Merge(app.Validate())
	answers, err := template.CompleteAnswers(install.Answers)
	v.MergeUnder("answers", err)
	if err := v.Err(); err != nil {
		return nil, nil, err
	}

	first := &Deployment{Version: template.Version, CreatedBy: by}
	if err := d.apps.CreateApp(ctx, orgID, app, first, newInstallPlan(template, app, answers)); err != nil {
		return nil, nil, err
	}
	d.sender.Wake(app.ServerID)
	return app, first, nil
}

func (d *Deployer) UpdateApp(ctx context.Context, orgID OrganizationID, id AppID, upd AppUpdate) (*App, error) {
	app, err := d.apps.UpdateApp(ctx, orgID, id, upd)
	if err != nil {
		return app, err
	}
	d.sender.Wake(app.ServerID)
	return app, nil
}

func newInstallPlan(template *Template, app *App, answers map[string]string) *DeploymentPlan {
	needs := map[string]string{}
	for _, n := range template.Needs {
		maps.Copy(needs, n.NewFacts(n.Engine.defaultPort()))
	}
	everyAddress := netip.Addr{}
	facts, ports := template.Publish(app.Domains, app.Ports, everyAddress)
	maps.Copy(facts, needs)
	values, secrets := template.NewValues(facts, answers, nil)

	spec := NewAppSpec(AppID{}, DeploymentID{}, template.Render(values), facts)
	spec.Ports = ports
	return &DeploymentPlan{Template: template, Answers: answers, Secrets: secrets, Needs: needs, Spec: spec}
}

const (
	nameEachDomainOnce Text = "Name each of the app's domains once, as its catalog entry does."
	nameEachPortOnce   Text = "Name each of the app's ports once, as its catalog entry does."
)

func (t *Template) placeDomains(v *Invalid, given []AppDomain) []AppDomain {
	domains := make([]AppDomain, len(t.Domains))
	index := map[string]int{}
	for i, d := range t.Domains {
		domains[i].Name = d.Name
		index[d.Name] = i
	}
	for _, d := range given {
		i, ok := index[d.Name]
		if !ok {
			v.Add("domains."+d.Name, FieldInvalid, nameEachDomainOnce)
			continue
		}
		delete(index, d.Name)
		domains[i] = d
	}
	for _, d := range domains {
		if d.ThroughProxy() {
			v.Add("domains."+d.Name+".hostPort", FieldRequired, chooseHostPort)
		}
	}
	return domains
}

func (t *Template) placePorts(v *Invalid, given []AppPort) []AppPort {
	ports := make([]AppPort, len(t.Ports))
	index := map[string]int{}
	for i, p := range t.Ports {
		ports[i] = AppPort{Name: p.Name, Protocol: p.Protocol}
		if p.Fixed {
			ports[i].HostPort = p.Port
		}
		index[p.Name] = i
	}
	for _, p := range given {
		field := "ports." + p.Name
		i, ok := index[p.Name]
		if !ok {
			v.Add(field, FieldInvalid, nameEachPortOnce)
			continue
		}
		delete(index, p.Name)
		if p.Protocol != "" && p.Protocol != t.Ports[i].Protocol {
			v.Add(field+".protocol", FieldInvalid, "This port uses {protocol}.", Params{"protocol": Verbatim(t.Ports[i].Protocol)})
		}
		if t.Ports[i].Fixed && p.HostPort != 0 && p.HostPort != t.Ports[i].Port {
			v.Add(field+".hostPort", FieldInvalid, "Use {port}. The app works on no other port.", Params{"port": t.Ports[i].Port})
		}
		if !t.Ports[i].Fixed {
			ports[i].HostPort = p.HostPort
		}
	}
	return ports
}
