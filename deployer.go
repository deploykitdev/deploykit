package deploykit

import (
	"context"
	"maps"
	"net/netip"
	"slices"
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

type AppSettings struct {
	Domains []AppDomain       `json:"domains"`
	Ports   []AppPort         `json:"ports"`
	Answers map[string]string `json:"answers"`
}

type DeployService interface {
	InstallApp(ctx context.Context, orgID OrganizationID, by UserID, install *AppInstall) (*App, *Deployment, error)

	ChangeSettings(ctx context.Context, orgID OrganizationID, by UserID, id AppID, after DeploymentID, changed *AppSettings) (*Deployment, error)

	RollBack(ctx context.Context, orgID OrganizationID, by UserID, id AppID, after, to DeploymentID) (*Deployment, error)

	UpdateApp(ctx context.Context, orgID OrganizationID, id AppID, upd AppUpdate) (*App, error)

	SendProblem(id ServerID) *Error
}

var _ DeployService = (*Deployer)(nil)

type Deployer struct {
	catalog     CatalogService
	apps        AppService
	deployments DeploymentService
	sender      *ServerSender
}

func NewDeployer(catalog CatalogService, apps AppService, deployments DeploymentService, sender *ServerSender) *Deployer {
	return &Deployer{catalog: catalog, apps: apps, deployments: deployments, sender: sender}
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
		Domains:  template.placeDomains(&v, nil, install.Domains),
		Ports:    template.placePorts(&v, nil, install.Ports),
		Want:     WantRunning,
	}
	app.validateWithoutProxy(&v)
	answers, err := template.CompleteAnswers(install.Answers)
	v.MergeUnder("answers", err)
	if err := v.Err(); err != nil {
		return nil, nil, err
	}

	needs := map[string]string{}
	for _, n := range template.Needs {
		maps.Copy(needs, n.NewFacts(n.Engine.defaultPort()))
	}
	first := &Deployment{Version: template.Version, CreatedBy: by}
	plan := newDeploymentPlan(template, app.Domains, app.Ports, answers, nil, needs)
	if err := d.apps.CreateApp(ctx, orgID, app, first, plan); err != nil {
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

func (d *Deployer) SendProblem(id ServerID) *Error { return d.sender.Problem(id) }

func (d *Deployer) ChangeSettings(ctx context.Context, orgID OrganizationID, by UserID, id AppID, after DeploymentID, changed *AppSettings) (*Deployment, error) {
	app, err := d.apps.FindAppByID(ctx, orgID, id)
	if err != nil {
		return nil, err
	}
	if app.DeploymentID != after {
		return nil, Errorf(ECONFLICT, "This app was deployed again meanwhile. Check it and try again.")
	}
	plan, err := d.deployments.FindDeploymentPlan(ctx, orgID, id, after)
	if err != nil {
		return nil, err
	}

	var v Invalid
	template := plan.Template
	moved := *app
	moved.Domains = template.placeDomains(&v, app.Domains, changed.Domains)
	moved.Ports = template.placePorts(&v, app.Ports, changed.Ports)
	moved.validateWithoutProxy(&v)
	answers, err := template.changeAnswers(plan.Answers, changed.Answers)
	v.MergeUnder("answers", err)
	if err := v.Err(); err != nil {
		return nil, err
	}
	next := &Deployment{
		AppID:     id,
		Version:   template.Version,
		Domains:   moved.Domains,
		Ports:     moved.Ports,
		CreatedBy: by,
	}
	return d.deploy(ctx, orgID, app, after, next, newDeploymentPlan(template, next.Domains, next.Ports, answers, plan.Secrets, plan.Needs))
}

func (d *Deployer) RollBack(ctx context.Context, orgID OrganizationID, by UserID, id AppID, after, to DeploymentID) (*Deployment, error) {
	app, err := d.apps.FindAppByID(ctx, orgID, id)
	if err != nil {
		return nil, err
	}
	target, err := d.deployments.FindDeploymentByID(ctx, orgID, id, to)
	if err != nil {
		return nil, err
	}
	if target.Status != DeploymentSucceeded {
		return nil, Errorf(ECONFLICT, "This deployment hasn't succeeded, so there is nothing to go back to.")
	}
	plan, err := d.deployments.FindDeploymentPlan(ctx, orgID, id, to)
	if err != nil {
		return nil, err
	}
	next := &Deployment{
		AppID:      id,
		Version:    target.Version,
		Domains:    target.Domains,
		Ports:      target.Ports,
		RollbackTo: to,
		CreatedBy:  by,
	}
	return d.deploy(ctx, orgID, app, after, next, plan)
}

func (d *Deployer) deploy(ctx context.Context, orgID OrganizationID, app *App, after DeploymentID, next *Deployment, plan *DeploymentPlan) (*Deployment, error) {
	if err := d.deployments.CreateDeployment(ctx, orgID, after, next, plan); err != nil {
		return nil, err
	}
	d.sender.Wake(app.ServerID)
	return next, nil
}

func newDeploymentPlan(template *Template, domains []AppDomain, ports []AppPort, answers, keptSecrets, needs map[string]string) *DeploymentPlan {
	everyAddress := netip.Addr{}
	facts, published := template.Publish(domains, ports, everyAddress)
	maps.Copy(facts, needs)
	values, secrets := template.NewValues(facts, answers, keptSecrets)

	spec := NewAppSpec(AppID{}, DeploymentID{}, template.Render(values), facts)
	spec.Ports, spec.Domains = published, template.DomainsThroughProxy(domains)
	return &DeploymentPlan{Template: template, Answers: answers, Secrets: secrets, Needs: needs, Spec: spec}
}

func (t *Template) changeAnswers(current, changed map[string]string) (map[string]string, error) {
	given := map[string]string{}
	maps.Copy(given, current)
	maps.Copy(given, changed)
	answers, err := t.CompleteAnswers(given)
	if err != nil {
		return nil, err
	}
	var v Invalid
	for _, x := range t.Variables {
		if x.Ask != nil && x.Ask.Once && answers[x.Name] != current[x.Name] {
			v.Add(x.Name, FieldInvalid, "This can't change after the app is installed.")
		}
	}
	return answers, v.Err()
}

func (a App) validateWithoutProxy(v *Invalid) {
	for _, d := range a.Domains {
		if d.ThroughProxy() {
			v.Add("domains."+d.Name+".hostPort", FieldRequired, chooseHostPort)
			d.validateHost(v, "domains."+d.Name+".host", false)
		}
	}
	a.Domains = slices.DeleteFunc(slices.Clone(a.Domains), AppDomain.ThroughProxy)
	v.Merge(a.Validate())
}

func (t *Template) placeDomains(v *Invalid, current, given []AppDomain) []AppDomain {
	domains := make([]AppDomain, len(t.Domains))
	unnamed := map[string]bool{}
	for i, d := range t.Domains {
		unnamed[d.Name] = true
		domains[i].Name = d.Name
		for _, x := range slices.Concat(current, given) {
			if x.Name == d.Name {
				domains[i] = x
			}
		}
	}
	for _, d := range given {
		if !unnamed[d.Name] {
			v.Add("domains."+d.Name, FieldInvalid, "Name each of the app's domains once, as its catalog entry does.")
		}
		delete(unnamed, d.Name)
	}
	return domains
}

func (t *Template) placePorts(v *Invalid, current, given []AppPort) []AppPort {
	ports := make([]AppPort, len(t.Ports))
	unnamed := map[string]bool{}
	for i, p := range t.Ports {
		unnamed[p.Name] = true
		ports[i] = AppPort{Name: p.Name, Protocol: p.Protocol}
		for _, x := range slices.Concat(current, given) {
			if x.Name == p.Name {
				ports[i].HostPort = x.HostPort
			}
		}
		if p.Fixed {
			ports[i].HostPort = p.Port
		}
	}
	for _, x := range given {
		field := "ports." + x.Name
		if !unnamed[x.Name] {
			v.Add(field, FieldInvalid, "Name each of the app's ports once, as its catalog entry does.")
		}
		delete(unnamed, x.Name)
		for _, p := range t.Ports {
			if p.Name != x.Name {
				continue
			}
			if x.Protocol != "" && x.Protocol != p.Protocol {
				v.Add(field+".protocol", FieldInvalid, "This port uses {protocol}.", Params{"protocol": Verbatim(p.Protocol)})
			}
			if p.Fixed && x.HostPort != 0 && x.HostPort != p.Port {
				v.Add(field+".hostPort", FieldInvalid, "Use {port}. The app works on no other port.", Params{"port": p.Port})
			}
		}
	}
	return ports
}
