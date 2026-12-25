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
	sender      *AppSender
}

func NewDeployer(catalog CatalogService, apps AppService, deployments DeploymentService, sender *AppSender) *Deployer {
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
	v.Merge(app.Validate())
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
	last, plan, err := d.findDeployment(ctx, orgID, id, after)
	if err != nil {
		return nil, err
	}

	var v Invalid
	template := plan.Template
	next := &Deployment{
		AppID:     id,
		Version:   last.Version,
		Domains:   template.placeDomains(&v, last.Domains, changed.Domains),
		Ports:     template.placePorts(&v, last.Ports, changed.Ports),
		CreatedBy: by,
	}
	moved := *app
	moved.Domains, moved.Ports = next.Domains, next.Ports
	v.Merge(moved.Validate())
	answers, err := template.changeAnswers(plan.Answers, changed.Answers)
	v.MergeUnder("answers", err)
	if err := v.Err(); err != nil {
		return nil, err
	}
	return d.deploy(ctx, orgID, app, after, next, newDeploymentPlan(template, next.Domains, next.Ports, answers, plan.Secrets, plan.Needs))
}

func (d *Deployer) RollBack(ctx context.Context, orgID OrganizationID, by UserID, id AppID, after, to DeploymentID) (*Deployment, error) {
	app, err := d.apps.FindAppByID(ctx, orgID, id)
	if err != nil {
		return nil, err
	}
	target, plan, err := d.findDeployment(ctx, orgID, id, to)
	if err != nil {
		return nil, err
	}
	if target.Status != DeploymentSucceeded {
		return nil, Errorf(ECONFLICT, "This deployment never ran, so there is nothing to go back to.")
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

func (d *Deployer) findDeployment(ctx context.Context, orgID OrganizationID, appID AppID, id DeploymentID) (*Deployment, *DeploymentPlan, error) {
	found, err := d.deployments.FindDeploymentByID(ctx, orgID, id)
	if err != nil {
		return nil, nil, err
	}
	if found.AppID != appID {
		return nil, nil, Errorf(ENOTFOUND, "Deployment not found.")
	}
	plan, err := d.deployments.FindDeploymentPlan(ctx, orgID, id)
	return found, plan, err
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
	spec.Ports = published
	return &DeploymentPlan{Template: template, Answers: answers, Secrets: secrets, Needs: needs, Spec: spec}
}

func (t *Template) changeAnswers(current, changed map[string]string) (map[string]string, error) {
	given := maps.Clone(current)
	if given == nil {
		given = map[string]string{}
	}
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

const (
	nameEachDomainOnce Text = "Name each of the app's domains once, as its catalog entry does."
	nameEachPortOnce   Text = "Name each of the app's ports once, as its catalog entry does."
)

func (t *Template) placeDomains(v *Invalid, current, given []AppDomain) []AppDomain {
	domains := make([]AppDomain, len(t.Domains))
	index := map[string]int{}
	for i, d := range t.Domains {
		domains[i].Name = d.Name
		index[d.Name] = i
		for _, c := range current {
			if c.Name == d.Name {
				domains[i] = c
			}
		}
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

func (t *Template) placePorts(v *Invalid, current, given []AppPort) []AppPort {
	ports := make([]AppPort, len(t.Ports))
	index := map[string]int{}
	for i, p := range t.Ports {
		ports[i] = AppPort{Name: p.Name, Protocol: p.Protocol}
		for _, c := range current {
			if c.Name == p.Name {
				ports[i].HostPort = c.HostPort
			}
		}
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
