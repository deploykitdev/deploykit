package main

import (
	"cmp"
	"context"
	"errors"
	"flag"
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
	var empty error
	f.Visit(func(x *flag.Flag) {
		if (x.Name == "org" || x.Name == "context") && x.Value.String() == "" {
			empty = fmt.Errorf("--%s is empty", x.Name)
		}
	})
	if empty != nil {
		return empty
	}
	t, err := findTarget(getenv, *f.context)
	if err != nil {
		return err
	}
	client := t.client()
	orgs, err := client.FindOrganizations(ctx)
	if err != nil {
		return explainFailure(t, *f.context, err)
	}
	org, err := chooseOrganization(orgs, cmp.Or(*f.org, getenv("DEPLOYCTL_ORG")), t, *f.context)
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

func chooseOrganization(orgs []*deploykit.Organization, wanted string, t target, contextFlag string) (*deploykit.Organization, error) {
	if len(orgs) == 0 {
		return nil, errors.New("you aren't in any organization")
	}
	if wanted != "" {
		return findOrganization(orgs, wanted, contextFlag)
	}
	if !t.OrganizationID.IsZero() {
		if i := slices.IndexFunc(orgs, func(o *deploykit.Organization) bool { return o.ID == t.OrganizationID }); i >= 0 {
			return orgs[i], nil
		}
		return nil, &adviceError{problem: "you're no longer in the organization this login uses", details: organizationRows(orgs), note: "switch to another", command: withContext("deployctl org use <name>", contextFlag)}
	}
	if len(orgs) == 1 {
		return orgs[0], nil
	}
	several := &adviceError{problem: fmt.Sprintf("you're in %d organizations", len(orgs)), details: organizationRows(orgs), note: "name one with --org or DEPLOYCTL_ORG"}
	if t.context != "" {
		several.note = "choose the one to use, or name it with --org"
		several.command = withContext("deployctl org use <name>", contextFlag)
	}
	return nil, several
}

func findOrganization(orgs []*deploykit.Organization, wanted, contextFlag string) (*deploykit.Organization, error) {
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
		return nil, &adviceError{problem: fmt.Sprintf("you aren't in an organization %q", wanted), command: withContext("deployctl org", contextFlag)}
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
	var place string
	if o.oneOfMany {
		place = " in " + printable(o.Name)
	}
	if o.target.oneOfMany {
		_, host, _ := strings.Cut(o.target.URL, "://")
		place += " on " + host
	}
	return place
}

func withContext(command, contextFlag string) string {
	if contextFlag == "" {
		return command
	}
	return command + " --context " + contextFlag
}

var needsNoQuotes = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

func (o *organization) command(rest string) string {
	command := withContext("deployctl "+rest, o.contextFlag)
	switch {
	case o.orgFlag == "":
		return command
	case needsNoQuotes.MatchString(o.orgFlag):
		return command + " --org " + o.orgFlag
	}
	return command + " --org " + o.ID.String()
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
		return errNoCommand("org", names[0], "deployctl help")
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
	if org, err := chooseOrganization(orgs, getenv("DEPLOYCTL_ORG"), t, *contextFlag); err == nil {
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
	org, err := findOrganization(orgs, names[0], *contextFlag)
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
