package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/http"
)

type organization struct {
	*deploykit.Organization
	client *http.Client
	target target

	contextFlag string
	orgFlag     string
	oneOfMany   bool
}

type orgFlags struct {
	*flags
	context *string
	org     *string
}

func newOrgFlags(command, arguments, about string) *orgFlags {
	fs := newFlags(command, arguments, about)
	return &orgFlags{
		flags:   fs,
		context: fs.String("context", "", contextUsage),
		org:     fs.String("org", "", "Use the organization with this `name` or ID, not the current one"),
	}
}

func (f *orgFlags) inOrganization(ctx context.Context, getenv func(string) string, do func(*organization) error) error {
	t, err := findTarget(getenv, *f.context)
	if err != nil {
		return err
	}
	client := t.client()
	orgs, err := client.FindOrganizations(ctx)
	if err != nil {
		return explainFailure(t, *f.context, err)
	}
	org, err := chooseOrganization(orgs, cmp.Or(*f.org, getenv("DEPLOYCTL_ORG")), t.OrganizationID)
	if err != nil {
		return err
	}
	err = do(&organization{
		Organization: org,
		client:       client,
		target:       t,
		contextFlag:  *f.context,
		orgFlag:      *f.org,
		oneOfMany:    len(orgs) > 1,
	})
	return explainRefusedValues(explainFailure(t, *f.context, err))
}

func chooseOrganization(orgs []*deploykit.Organization, wanted string, saved deploykit.OrganizationID) (*deploykit.Organization, error) {
	if len(orgs) == 0 {
		return nil, errors.New("you aren't in any organization")
	}
	if wanted != "" {
		return findOrganization(orgs, wanted)
	}
	if !saved.IsZero() {
		if i := slices.IndexFunc(orgs, func(o *deploykit.Organization) bool { return o.ID == saved }); i >= 0 {
			return orgs[i], nil
		}
		return nil, &adviceError{problem: "you're no longer in the organization this login uses", details: organizationRows(orgs), note: "switch to another", command: "deployctl org use <name>"}
	}
	if len(orgs) > 1 {
		return nil, &adviceError{problem: fmt.Sprintf("you're in %d organizations", len(orgs)), details: organizationRows(orgs), note: "choose the one to use, or name it with --org", command: "deployctl org use <name>"}
	}
	return orgs[0], nil
}

func findOrganization(orgs []*deploykit.Organization, wanted string) (*deploykit.Organization, error) {
	matches := func(o *deploykit.Organization) bool { return o.Name == wanted }
	if id, err := deploykit.ParseID[deploykit.Organization](wanted); err == nil {
		matches = func(o *deploykit.Organization) bool { return o.ID == id }
	}
	var found []*deploykit.Organization
	for _, o := range orgs {
		if matches(o) {
			found = append(found, o)
		}
	}
	switch len(found) {
	case 1:
		return found[0], nil
	case 0:
		return nil, &adviceError{problem: fmt.Sprintf("you aren't in an organization %q", wanted), command: "deployctl org"}
	}
	return nil, &adviceError{problem: fmt.Sprintf("you're in %d organizations named %q", len(found), wanted), details: organizationRows(found), note: "use its ID instead"}
}

func organizationRows(orgs []*deploykit.Organization) []row {
	rows := make([]row, len(orgs))
	for i, o := range orgs {
		rows[i] = row{printable(o.Name), muted(o.ID.String())}
	}
	return rows
}

func (o *organization) place() string {
	if !o.oneOfMany {
		return ""
	}
	return " in " + printable(o.Name)
}

var needsNoQuotes = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

func (o *organization) command(rest string) string {
	command := "deployctl " + rest
	if o.contextFlag != "" {
		command += " --context " + o.contextFlag
	}
	if needsNoQuotes.MatchString(o.orgFlag) {
		return command + " --org " + o.orgFlag
	}
	if o.orgFlag != "" {
		return command + " --org " + o.ID.String()
	}
	return command
}

var flagOfField = map[string]string{
	"connectionId": "--connection",
	"region":       "--region",
	"size":         "--size",
	"address":      "--address",
	"sshPort":      "--ssh-port",
	"listenPort":   "--listen-port",
}

func explainRefusedValues(err error) error {
	refusal := (*http.APIError)(nil)
	if !errors.As(err, &refusal) || len(refusal.Fields) == 0 {
		return err
	}
	advice := &adviceError{problem: "deploykit refused these values"}
	for _, f := range refusal.Fields {
		advice.details = append(advice.details, row{cmp.Or(flagOfField[f.Field], printable(f.Field)), printableLines(f.Message)})
	}
	return advice
}

func runOrg(ctx context.Context, args []string, getenv func(string) string, stdout, stderr *terminal) error {
	if len(args) > 0 && args[0] == "use" {
		return runOrgUse(ctx, args[1:], getenv, stdout, stderr)
	}
	fs := newFlags("org", "", "List your organizations. ● marks the one commands use.")
	contextFlag := fs.String("context", "", contextUsage)
	names, err := fs.parse(args, stdout)
	if err != nil {
		return err
	}
	if len(names) != 0 {
		return &adviceError{problem: fmt.Sprintf("there is no command %q", "org "+names[0]), command: "deployctl help"}
	}
	t, err := findTarget(getenv, *contextFlag)
	if err != nil {
		return err
	}
	orgs, err := t.client().FindOrganizations(ctx)
	if err != nil {
		return explainFailure(t, *contextFlag, err)
	}
	if len(orgs) == 0 {
		stdout.block("You aren't in any organization")
		return nil
	}
	var inUse deploykit.OrganizationID
	if org, err := chooseOrganization(orgs, getenv("DEPLOYCTL_ORG"), t.OrganizationID); err == nil {
		inUse = org.ID
	}
	rows := make([]row, len(orgs))
	for i, r := range organizationRows(orgs) {
		if orgs[i].ID == inUse {
			rows[i] = row{strong("● " + r.label), r.value}
		} else {
			rows[i] = row{"  " + r.label, r.value}
		}
	}
	stdout.block(stdout.table(rows))
	return nil
}

func runOrgUse(ctx context.Context, args []string, getenv func(string) string, stdout, stderr *terminal) error {
	fs := newFlags("org use", "<name>", "Switch to another organization, by its name or ID.")
	contextFlag := fs.String("context", "", contextUsage)
	names, err := fs.parse(args, stdout)
	if err != nil {
		return err
	}
	if len(names) != 1 {
		return fs.errUsage("name one organization")
	}
	if err := refuseEnvLogin(getenv); err != nil {
		return err
	}
	t, err := findTarget(getenv, *contextFlag)
	if err != nil {
		return err
	}
	orgs, err := t.client().FindOrganizations(ctx)
	if err != nil {
		return explainFailure(t, *contextFlag, err)
	}
	org, err := findOrganization(orgs, names[0])
	if err != nil {
		return err
	}
	if err := updateConfig(getenv, func(c *config) error {
		saved, err := savedTarget(c, t.context)
		if err != nil {
			return err
		}
		saved.OrganizationID = org.ID
		c.Contexts[t.context] = saved.login
		return nil
	}); err != nil {
		return err
	}
	stdout.success("Now using organization " + strong(printable(org.Name)))
	if fromEnv := getenv("DEPLOYCTL_ORG"); fromEnv != "" && fromEnv != org.Name && !strings.EqualFold(fromEnv, org.ID.String()) {
		stderr.warn("DEPLOYCTL_ORG is set, so this terminal stays on " + printable(fromEnv))
	}
	return nil
}
