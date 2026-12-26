package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/http"
)

const (
	jsonUsage   = "Print JSON, for scripts"
	noWaitUsage = "Don't wait for it to finish"
)

func runServer(ctx context.Context, args []string, getenv func(string) string, stdin *input, stdout, stderr *terminal) error {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return runServerList(ctx, args, getenv, stdout)
	}
	switch args[0] {
	case "list":
		return runServerList(ctx, args, getenv, stdout)
	case "help":
		printHelp(stdout, "deployctl server", serverCommands, serverAgentCommands)
		return nil
	case "show":
		return runServerShow(ctx, limitAgentAnswer, args[1:], getenv, stdout)
	case "options":
		return runServerOptions(ctx, args[1:], getenv, stdin, stdout)
	case "create":
		return runServerCreate(ctx, args[1:], getenv, stdin, stdout, stderr)
	case "add":
		return runServerAdd(ctx, args[1:], getenv, stdin, stdout, stderr)
	case "delete":
		return runServerDelete(ctx, args[1:], getenv, stdin, stdout, stderr)
	case "agent":
		return runServerAgent(ctx, args[1:], getenv, stdin, stdout, stderr)
	}
	return errNoCommand("server", args[0], "deployctl server help")
}

func runServerList(ctx context.Context, args []string, getenv func(string) string, stdout *terminal) error {
	fs := newOrgFlags("server", "", "List your servers. The other commands are in deployctl server help.")
	asJSON := fs.Bool("json", false, jsonUsage)
	names, err := fs.parse(args, stdout)
	if err != nil {
		return err
	}
	if len(names) > 0 && names[0] == "list" {
		names = names[1:]
	}
	if len(names) != 0 {
		return errNoCommand("server", names[0], "deployctl server help")
	}
	return fs.inOrganization(ctx, getenv, func(o *organization) error {
		servers, err := o.client.FindServers(ctx, o.ID)
		if err != nil {
			return err
		}
		if *asJSON {
			return stdout.json(servers)
		}
		if len(servers) == 0 {
			stdout.block("There are no servers"+o.place()+" yet", runLine(o.command("server create")))
			return nil
		}
		rows := make([][]string, len(servers))
		for i, s := range servers {
			mark, status := serverStatus(s)
			where := printable(s.Region + columnGap + s.Size)
			if brought(s) {
				where = muted("your own server")
			}
			rows[i] = []string{mark + " " + strong(printable(s.Name)), status, address(s), where}
		}
		stdout.block(columns(rows))
		return nil
	})
}

func runServerShow(ctx context.Context, limitAnswer answerLimit, args []string, getenv func(string) string, stdout *terminal) error {
	fs := newOrgFlags("server show", "<name>", "Show a server, its agent and its usage. An ID works in place of a name.")
	asJSON := fs.Bool("json", false, jsonUsage)
	names, err := fs.parse(args, stdout)
	if err != nil {
		return err
	}
	if len(names) != 1 {
		return fs.errUsage("name one server")
	}
	return fs.inOrganization(ctx, getenv, func(o *organization) error {
		s, err := o.findServer(ctx, names[0])
		if err != nil {
			return err
		}
		shown := serverDetails{ServerResponse: s}
		if s.Connected {
			inTime, cancel := limitAnswer(ctx)
			defer cancel()
			if err := shown.askAgent(inTime, o); err != nil && ctx.Err() != nil {
				return err
			}
		}
		if *asJSON {
			return stdout.json(shown)
		}
		release, err := o.client.FindAgentRelease(ctx)
		if err != nil {
			return err
		}
		var account string
		if !brought(s) {
			m, err := o.findConnection(ctx, s.ConnectionID)
			if err != nil {
				return err
			}
			account = m.String()
		}
		shown.print(stdout, o, account, release.Version)
		return nil
	})
}

type serverDetails struct {
	*http.ServerResponse
	Agent *deploykit.AgentInfo     `json:"agent,omitempty"`
	Usage *deploykit.ServerMetrics `json:"usage,omitempty"`

	silent bool
}

type answerLimit func(context.Context) (context.Context, context.CancelFunc)

const agentAnswerTime = 5 * time.Second

func limitAgentAnswer(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, agentAnswerTime)
}

func (d *serverDetails) askAgent(ctx context.Context, o *organization) error {
	d.Agent, _ = o.client.FindAgentInfo(ctx, o.ID, d.ID)
	readings, err := o.client.FindLiveMetrics(ctx, o.ID, d.ID)
	d.silent = err != nil
	if len(readings) > 0 {
		d.Usage = readings[len(readings)-1]
	}
	return err
}

func (d *serverDetails) print(t *terminal, o *organization, account, release string) {
	mark, status := serverStatus(d.ServerResponse)
	t.block(strings.TrimSpace(mark + " " + strong(printable(d.Name)) + "  " + status))

	var rows []row
	add := func(label, value string) {
		if value != "" {
			rows = append(rows, row{muted(label), printable(value)})
		}
	}
	if d.IPv4.IsValid() {
		add("IPv4", d.IPv4.String())
	}
	if d.IPv6.IsValid() {
		add("IPv6", d.IPv6.String())
	}
	add("Account", account)
	add("Region", d.Region)
	add("Size", d.Size)
	add("ID", d.ID.String())
	add("Added", d.CreatedAt.Local().Format("2 Jan 2006"))
	rows = append(rows, row{})
	add("Agent", describeAgent(d.ServerResponse, release))
	if d.Agent != nil {
		add("System", d.Agent.OS+", "+d.Agent.Arch)
		add("Docker", describeDocker(d.ServerResponse, d.Agent))
	}
	add("Updates", describeSecurityUpdates(d.ServerResponse))
	add("Network", describeNetwork(d.ServerResponse))
	if u := d.Usage; u != nil {
		add("CPU", fmt.Sprintf("%.0f%% of %s", u.CPU*100, plural(u.Cores, "core")))
		add("Memory", amountOf(u.MemoryUsed, u.MemoryTotal))
		add("Disk", amountOf(u.DiskUsed, u.DiskTotal))
	}
	if rows[len(rows)-1] == (row{}) {
		rows = rows[:len(rows)-1]
	}
	t.block(t.table(rows))

	for _, r := range baselineFailures(d.ServerResponse) {
		t.block(t.marked(caution("!"), "Deploykit couldn't "+baselineTask(r.Item, r.Want)+". "+sentence(printableLines(string(r.Problem.Message)))+", and it keeps trying"))
		if r.Output != "" {
			t.lines(muted(printableLines(r.Output)))
		}
	}

	if n := d.Network; n != nil && n.Problem != nil {
		t.block(t.marked(caution("!"), "Deploykit couldn't connect it to your other servers. "+sentence(printableLines(n.Problem.Message))+", and it keeps trying"))
		if n.Output != "" {
			t.lines(muted(printableLines(n.Output)))
		}
	}

	switch {
	case d.Problem != nil:
		t.block(t.marked(bad("✗"), sentence(printableLines(d.Problem.Message))))
		t.lines("  " + runLine(o.command("server delete "+d.Name)))
	case d.Status == deploykit.ServerRunning && (brought(d.ServerResponse) || agentOverdue(d.ServerResponse)):
		t.block(t.marked(caution("!"), "Its agent hasn't connected. For a new command to install it"))
		t.lines("  " + runLine(o.command("server agent install "+d.Name)))
	case d.Status == deploykit.ServerReady && !d.Connected:
		t.block(t.marked(caution("!"), "Its agent isn't connected, and deploykit keeps trying to reach it. Check that the server is on and online. If its agent is gone, get a new command to install it"))
		t.lines("  " + runLine(o.command("server agent install "+d.Name)))
	case d.FailedAgentVersion != "" && deploykit.AgentOutdated(d.AgentVersion, d.FailedAgentVersion):
		t.block(t.marked(caution("!"), "Its agent couldn't be upgraded to "+printable(d.FailedAgentVersion)))
		t.lines("  " + runLine(o.command("server agent upgrade "+d.Name)))
	case d.silent:
		t.block(t.marked(caution("!"), "Its agent didn't answer, so its usage is missing"))
	}
}

func baselineFailures(s *http.ServerResponse) []http.BaselineResponse {
	var failures []http.BaselineResponse
	for _, r := range s.Baseline {
		if r.State == deploykit.BaselineFailed && r.Problem != nil && followsSetting(s, r) {
			failures = append(failures, r)
		}
	}
	return failures
}

func followsSetting(s *http.ServerResponse, r http.BaselineResponse) bool {
	return deploykit.NewBaseline(s.Server)[r.Item] == r.Want
}

func findBaseline(s *http.ServerResponse, item deploykit.BaselineItem) (r http.BaselineResponse, found bool) {
	i := slices.IndexFunc(s.Baseline, func(r http.BaselineResponse) bool { return r.Item == item })
	if i < 0 {
		return r, false
	}
	return s.Baseline[i], true
}

func describeDocker(s *http.ServerResponse, agent *deploykit.AgentInfo) string {
	if r, found := findBaseline(s, deploykit.BaselineDocker); found && r.State == deploykit.BaselineFixing {
		return "being set up"
	}
	return agent.Docker
}

func describeSecurityUpdates(s *http.ServerResponse) string {
	r, found := findBaseline(s, deploykit.BaselineSecurityUpdates)
	switch {
	case !found:
		return ""
	case r.State == deploykit.BaselineUnsupported:
		return "security updates can't be automatic on this system"
	case followsSetting(s, r) && r.State == deploykit.BaselineOK && s.SecurityUpdates:
		return "security updates install by themselves"
	case followsSetting(s, r) && r.State == deploykit.BaselineOK:
		return "security updates are up to you"
	case s.SecurityUpdates:
		return "security updates aren't automatic yet"
	}
	return "automatic security updates aren't off yet"
}

func describeNetwork(s *http.ServerResponse) string {
	if s.Network == nil || len(s.Network.Peers) == 0 {
		return ""
	}
	connected := 0
	for _, p := range s.Network.Peers {
		if p.State == deploykit.PeerConnected {
			connected++
		}
	}
	was := "connected"
	if !s.Connected {
		was = "last connected"
	}
	return fmt.Sprintf("%s, %s to %d of %s", s.NetworkAddress, was, connected, plural(len(s.Network.Peers), "other server"))
}

func baselineTask(item deploykit.BaselineItem, want deploykit.BaselineWant) string {
	switch {
	case item == deploykit.BaselineDocker:
		return "keep Docker running"
	case item == deploykit.BaselineSecurityUpdates && want == deploykit.BaselineOff:
		return "turn automatic security updates off"
	case item == deploykit.BaselineSecurityUpdates:
		return "turn automatic security updates on"
	case item == deploykit.BaselineTimeSync:
		return "keep the clock right"
	}
	return "set the server up"
}

func describeAgent(s *http.ServerResponse, release string) string {
	if s.AgentVersion == "" {
		return ""
	}
	said := s.AgentVersion
	if deploykit.AgentOutdated(s.AgentVersion, release) {
		said += " (" + release + " available)"
	}
	if !s.Connected {
		return said + ", disconnected"
	}
	switch s.Via {
	case deploykit.CarrierDirect:
		return said + ", connected directly"
	case deploykit.CarrierSSH:
		return said + ", connected over SSH"
	case deploykit.CarrierListen:
		return said + ", connected on the agent's port"
	}
	return said + ", connected"
}

func amountOf(used, total int64) string {
	const gb = 1 << 30
	if total <= 0 {
		return ""
	}
	return fmt.Sprintf("%.1f of %.1f GB, %.0f%%", float64(used)/gb, float64(total)/gb, 100*float64(used)/float64(total))
}

func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

func brought(s *http.ServerResponse) bool { return s.ConnectionID.IsZero() }

func address(s *http.ServerResponse) string {
	switch {
	case s.IPv4.IsValid():
		return s.IPv4.String()
	case s.IPv6.IsValid():
		return s.IPv6.String()
	}
	return muted("no address")
}

const agentInstallTime = 5 * time.Minute

func agentOverdue(s *http.ServerResponse) bool { return time.Since(s.CreatedAt) > agentInstallTime }

func serverStatus(s *http.ServerResponse) (mark, status string) {
	switch s.Status {
	case deploykit.ServerCreating:
		return " ", "Creating"
	case deploykit.ServerStarting:
		return " ", "Starting"
	case deploykit.ServerRunning:
		if brought(s) {
			return " ", "Waiting for the agent"
		}
		if agentOverdue(s) {
			return caution("!"), "Agent not connected"
		}
		return " ", "Installing the agent"
	case deploykit.ServerReady:
		if !s.Connected {
			return caution("!"), "Disconnected"
		}
		if len(baselineFailures(s)) > 0 {
			return caution("!"), "Needs attention"
		}
		return good("✓"), "Ready"
	case deploykit.ServerFailed:
		return bad("✗"), "Failed"
	case deploykit.ServerDeleting:
		return " ", "Deleting"
	}
	return " ", printable(string(s.Status))
}

func (o *organization) findServer(ctx context.Context, nameOrID string) (*http.ServerResponse, error) {
	missing := &adviceError{problem: fmt.Sprintf("there is no server %q", nameOrID) + o.place(), command: o.command("server")}
	if id, err := deploykit.ParseID[deploykit.Server](nameOrID); err == nil {
		s, err := o.client.FindServerByID(ctx, o.ID, id)
		if http.APIErrorCode(err) == deploykit.ENOTFOUND {
			return nil, missing
		}
		return s, err
	}
	servers, err := o.client.FindServers(ctx, o.ID)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(servers, func(s *http.ServerResponse) bool { return s.Name == nameOrID })
	if i < 0 {
		return nil, missing
	}
	return servers[i], nil
}

const (
	firstLookDelay   = 250 * time.Millisecond
	slowestLookDelay = 2 * time.Second
	longestSilence   = time.Minute

	stopWaitingHint = ". Ctrl-C to stop waiting."
)

type look func(*http.ServerResponse) (stage string, done bool, err error)

func (o *organization) watchServer(ctx context.Context, t *terminal, s *http.ServerResponse, meanwhile string, look look) (*http.ServerResponse, error) {
	progress := &stages{t: t, hint: stopWaitingHint}
	defer progress.end()
	stopped := plainError("stopped waiting. " + meanwhile)
	shown, delay, answered := "", firstLookDelay, time.Now()
	for {
		stage, done, err := look(s)
		if done || err != nil {
			return s, err
		}
		if stage != shown {
			progress.show(stage)
			shown = stage
		}
		for {
			select {
			case <-ctx.Done():
				return s, stopped
			case <-time.After(delay):
			}
			delay = min(2*delay, slowestLookDelay)
			latest, err := o.client.FindServerByID(ctx, o.ID, s.ID)
			if ctx.Err() != nil {
				return s, stopped
			}
			if err == nil {
				s, answered = latest, time.Now()
				break
			}
			if !mayPass(err) || time.Since(answered) > longestSilence {
				return s, err
			}
		}
	}
}

func mayPass(err error) bool {
	switch http.APIErrorCode(err) {
	case "", deploykit.EINTERNAL, deploykit.ETOOMANYREQUESTS:
		return true
	}
	return false
}

func runServerDelete(ctx context.Context, args []string, getenv func(string) string, stdin *input, stdout, stderr *terminal) error {
	fs := newOrgFlags("server delete", "<name>", "Delete a server and its disks at its provider. A server of your own is only removed from deploykit.")
	forget := fs.Bool("forget", false, "Remove a failed server from deploykit without deleting it at its provider")
	yes := fs.Bool("yes", false, "Don't ask to confirm")
	noWait := fs.Bool("no-wait", false, noWaitUsage)
	names, err := fs.parse(args, stdout)
	if err != nil {
		return err
	}
	if len(names) != 1 {
		return fs.errUsage("name one server")
	}
	return fs.inOrganization(ctx, getenv, func(o *organization) error {
		s, err := o.findServer(ctx, names[0])
		if err != nil {
			return err
		}
		if *forget && s.Status != deploykit.ServerFailed {
			return errors.New("only a failed server can be forgotten, and " + s.Name + " hasn't failed")
		}
		provider := "its provider"
		if !brought(s) {
			m, err := o.findConnection(ctx, s.ConnectionID)
			if err != nil {
				return err
			}
			provider = m.provider.Title
		}
		if !*yes {
			if err := confirmServerDelete(ctx, o, s, provider, *forget, stdin, stderr); err != nil {
				return err
			}
		}
		if *forget {
			if err := o.client.ForgetServer(context.WithoutCancel(ctx), o.ID, s.ID); err != nil {
				return err
			}
			stdout.success("Removed " + strong(s.Name) + " from deploykit")
			return nil
		}
		if s, err = o.client.DeleteServer(context.WithoutCancel(ctx), o.ID, s.ID); err != nil {
			return err
		}
		if *noWait {
			stdout.success("Deleting " + strong(s.Name))
			return nil
		}
		if err := o.awaitDeleted(ctx, stderr, s, provider); err != nil {
			return err
		}
		if !brought(s) {
			stdout.success("Deleted " + strong(s.Name))
			return nil
		}
		stdout.success("Removed " + strong(s.Name) + " from deploykit")
		if s.AgentVersion == "" {
			return nil
		}
		release, err := o.client.FindAgentRelease(ctx)
		if err != nil {
			return err
		}
		stdout.block("To remove its agent too, run this on "+s.Name, uninstallCommand(release.URL, o.target.URL))
		return nil
	})
}

func confirmServerDelete(ctx context.Context, o *organization, s *http.ServerResponse, provider string, forget bool, stdin *input, stderr *terminal) error {
	name := s.Name + o.place()
	var warning string
	switch {
	case forget:
		warning = fmt.Sprintf("This removes %s from deploykit without asking %s to delete it. If it still exists there, it is still billed, and nothing in deploykit can delete it afterwards.", name, provider)
	case brought(s):
		warning = fmt.Sprintf("This removes %s from deploykit, which stops trusting its agent. The machine and everything on it stay as they are.", name)
	default:
		warning = fmt.Sprintf("This deletes %s and its disks at %s. Nothing on them can be recovered.", name, provider)
	}
	if !stdin.interactive {
		return errNeedsYes("deleting "+name+" needs your confirmation", warning)
	}
	stderr.warn(printable(warning))
	typed, err := stdin.ask(ctx, "Type "+strong(s.Name)+" to confirm:")
	if err != nil {
		return err
	}
	if typed != s.Name {
		return plainError("that isn't its name, so nothing was deleted")
	}
	return nil
}

func (o *organization) awaitDeleted(ctx context.Context, t *terminal, s *http.ServerResponse, provider string) error {
	_, err := o.watchServer(ctx, t, s, "Deploykit is still deleting "+s.Name, func(latest *http.ServerResponse) (string, bool, error) {
		if latest.Status == deploykit.ServerFailed {
			problem := ""
			if latest.Problem != nil {
				problem = "\n" + latest.Problem.Message
			}
			return "", false, &adviceError{
				problem: "couldn't delete " + s.Name + problem,
				note:    "try again, or if it is already gone at " + provider + ", only forget it",
				command: o.command("server delete " + s.Name + " --forget"),
			}
		}
		return withAttempts("Deleting "+s.Name, latest), false, nil
	})
	if http.APIErrorCode(err) == deploykit.ENOTFOUND {
		return nil
	}
	return err
}

func withAttempts(stage string, s *http.ServerResponse) string {
	if s.Attempts == 0 {
		return stage
	}
	return stage + ", trying again after " + plural(s.Attempts, "failed attempt")
}

func uninstallCommand(agentURL, dashboardURL string) string {
	if agentURL == "" {
		agentURL = dashboardURL
	}
	return "curl -fsSL " + strings.TrimSuffix(printable(agentURL), "/") + "/agent/v1/install.sh | sudo sh -s -- --uninstall"
}
