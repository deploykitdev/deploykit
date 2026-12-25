package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/http"
)

const connectionUsage = "Make it with this connection, by `name` or ID, when you have several"

type connection struct {
	*deploykit.Connection
	provider  deploykit.ProviderInfo
	oneOfMany bool
}

func (m connection) String() string {
	return strings.TrimSuffix(printable(m.Name)+", "+m.unnamedProvider(), ", ")
}

func (m connection) unnamedProvider() string {
	if m.Name == m.provider.Title {
		return ""
	}
	return printable(m.provider.Title)
}

func (o *organization) findConnections(ctx context.Context) ([]connection, error) {
	providers, err := o.client.FindProviders(ctx)
	if err != nil {
		return nil, err
	}
	found, err := o.client.FindConnections(ctx, o.ID)
	if err != nil {
		return nil, err
	}
	var conns []connection
	for _, c := range found {
		m := connection{Connection: c, provider: deploykit.ProviderInfo{Title: c.Provider}}
		if i := slices.IndexFunc(providers, func(p deploykit.ProviderInfo) bool { return p.Name == c.Provider }); i >= 0 {
			m.provider = providers[i]
		}
		conns = append(conns, m)
	}
	return conns, nil
}

func (o *organization) findConnection(ctx context.Context, id deploykit.ConnectionID) (connection, error) {
	conns, err := o.findConnections(ctx)
	if err != nil {
		return connection{}, err
	}
	i := slices.IndexFunc(conns, func(m connection) bool { return m.ID == id })
	if i < 0 {
		return connection{}, errors.New("the server's connection is gone")
	}
	return conns[i], nil
}

func (o *organization) chooseConnection(ctx context.Context, stdin *input, wanted string) (connection, error) {
	conns, err := o.findConnections(ctx)
	if err != nil {
		return connection{}, err
	}
	conns = slices.DeleteFunc(conns, func(m connection) bool { return !m.provider.Can(deploykit.CapabilityServers) })
	if len(conns) == 0 {
		return connection{}, &adviceError{
			problem: "no provider is connected" + o.place() + " to make servers at",
			note:    "connect one at " + o.target.URL + "/" + o.ID.String() + "/settings/connections, or add a server of your own",
			command: o.command("server add"),
		}
	}
	for i := range conns {
		conns[i].oneOfMany = len(conns) > 1
	}
	if wanted == "" && len(conns) == 1 {
		return conns[0], nil
	}
	if wanted == "" && stdin.interactive {
		choices := make([]choice, len(conns))
		for i, m := range conns {
			choices[i] = choice{m.ID.String(), m.Name, []string{strong(printable(m.Name)), m.unnamedProvider()}}
		}
		if wanted, err = stdin.choose(ctx, "Connection", choices, ""); err != nil {
			return connection{}, err
		}
	}
	var rows []row
	var found []connection
	for _, m := range conns {
		rows = append(rows, row{printable(m.Name), strings.TrimSpace(muted(m.ID.String()) + columnGap + m.unnamedProvider())})
		if m.ID.String() == wanted || m.Name == wanted {
			found = append(found, m)
		}
	}
	switch {
	case len(found) == 1:
		return found[0], nil
	case wanted == "":
		return connection{}, &adviceError{problem: "which connection?", details: rows, note: "choose one with --connection"}
	case len(found) > 1:
		return connection{}, &adviceError{problem: fmt.Sprintf("there are %d connections named %q", len(found), wanted), details: rows, note: "use its ID instead"}
	}
	return connection{}, &adviceError{problem: fmt.Sprintf("there is no connection %q", wanted), details: rows, note: "choose one of these with --connection"}
}

func runServerOptions(ctx context.Context, args []string, getenv func(string) string, stdin *input, stdout *terminal) error {
	fs := newOrgFlags("server options", "[region]", "List the regions you can make a server in, or the sizes in one of them.")
	connection := fs.String("connection", "", connectionUsage)
	asJSON := fs.Bool("json", false, jsonUsage)
	regions, err := fs.parse(args, stdout)
	if err != nil {
		return err
	}
	if len(regions) > 1 {
		return fs.errUsage("name one region")
	}
	if len(regions) == 1 && *asJSON {
		return &adviceError{problem: "--json lists every region", note: "leave out " + regions[0]}
	}
	return fs.inOrganization(ctx, getenv, func(o *organization) error {
		m, err := o.chooseConnection(ctx, stdin, *connection)
		if err != nil {
			return err
		}
		opts, err := o.client.FindServerOptions(ctx, o.ID, m.ID)
		if err != nil {
			return err
		}
		if *asJSON {
			return stdout.json(opts)
		}
		offer := serverOffer{ServerOptions: opts, from: m}
		if len(regions) == 0 {
			choices := offer.regions("")
			if len(choices) == 0 {
				return offer.errNothingInStock()
			}
			stdout.block(columns(cellsOf(choices)))
			stdout.block("For the sizes in one", runLine(offer.optionsCommand(o, "<region>")))
			return nil
		}
		if err := offer.checkRegion(regions[0]); err != nil {
			return err
		}
		choices := offer.sizes(regions[0])
		if len(choices) == 0 {
			return errors.New(m.provider.Title + " has nothing in stock in " + regions[0])
		}
		stdout.block(columns(cellsOf(choices)))
		return nil
	})
}

func cellsOf(choices []choice) [][]string {
	rows := make([][]string, len(choices))
	for i, c := range choices {
		rows[i] = c.cells
	}
	return rows
}

type serverOffer struct {
	*deploykit.ServerOptions
	from connection
}

func (f serverOffer) optionsCommand(o *organization, region string) string {
	command := "server options " + region
	if f.from.oneOfMany {
		command += " --connection " + f.from.ID.String()
	}
	return o.command(command)
}

func (f serverOffer) inStock(region string) []deploykit.Size {
	var sizes []deploykit.Size
	for _, s := range f.Sizes {
		if at, ok := f.Size(s.ID, region); ok && !at.SoldOut {
			sizes = append(sizes, s)
		}
	}
	slices.SortStableFunc(sizes, func(a, b deploykit.Size) int {
		return cmp.Or(cmp.Compare(f.price(a.ID, region), f.price(b.ID, region)), cmp.Compare(a.CPUs, b.CPUs), cmp.Compare(a.MemoryMB, b.MemoryMB))
	})
	return sizes
}

func (f serverOffer) price(size, region string) float64 {
	at, ok := f.Size(size, region)
	if !ok {
		return 0
	}
	price, err := strconv.ParseFloat(at.MonthlyPrice, 64)
	if err != nil {
		return 0
	}
	return price
}

func (f serverOffer) free() bool { return f.Currency == "" }

func (f serverOffer) monthly(size, region string) string {
	price := f.price(size, region)
	if f.free() || price == 0 {
		return ""
	}
	switch f.Currency {
	case "EUR":
		return fmt.Sprintf("€%.2f a month", price)
	case "USD":
		return fmt.Sprintf("$%.2f a month", price)
	}
	return fmt.Sprintf("%.2f %s a month", price, printable(f.Currency))
}

func (f serverOffer) regions(size string) []choice {
	var choices []choice
	for _, r := range f.Regions {
		sizes := f.inStock(r.ID)
		if size != "" {
			sizes = slices.DeleteFunc(sizes, func(s deploykit.Size) bool { return s.ID != size })
		}
		if len(sizes) == 0 {
			continue
		}
		price := f.monthly(sizes[0].ID, r.ID)
		if price != "" && size == "" {
			price = "from " + price
		}
		choices = append(choices, choice{r.ID, r.Name, []string{strong(printable(r.ID)), regionName(r), price}})
	}
	return choices
}

func (f serverOffer) sizes(region string) []choice {
	recommended := f.recommended(region)
	var choices []choice
	for _, s := range f.inStock(region) {
		var note string
		if s.ID == recommended {
			note = muted("recommended to start")
		}
		choices = append(choices, choice{s.ID, s.ID, []string{
			strong(printable(s.ID)), archName(s.Arch), plural(s.CPUs, "CPU"), memoryOf(s), fmt.Sprintf("%d GB disk", s.DiskGB), f.monthly(s.ID, region), note,
		}})
	}
	return choices
}

func (f serverOffer) recommended(region string) string {
	const roomy = 4096
	sizes := f.inStock(region)
	for _, fits := range []func(deploykit.Size) bool{
		func(s deploykit.Size) bool { return s.MemoryMB >= roomy && s.Arch == "amd64" },
		func(s deploykit.Size) bool { return s.MemoryMB >= roomy },
		func(deploykit.Size) bool { return true },
	} {
		if i := slices.IndexFunc(sizes, fits); i >= 0 {
			return sizes[i].ID
		}
	}
	return ""
}

func regionName(r deploykit.Region) string {
	if r.Country == "" {
		return printable(r.Name)
	}
	return printable(r.Name + ", " + r.Country)
}

func archName(arch string) string {
	switch arch {
	case "amd64":
		return "x86"
	case "arm64":
		return "Arm"
	}
	return printable(arch)
}

func memoryOf(s deploykit.Size) string {
	if s.MemoryMB%1024 == 0 {
		return fmt.Sprintf("%d GB", s.MemoryMB/1024)
	}
	return fmt.Sprintf("%d MB", s.MemoryMB)
}

func (f serverOffer) errNothingInStock() error {
	return errors.New(f.from.provider.Title + " can't make a server anywhere right now. Try again later.")
}

func (f serverOffer) checkRegion(region string) error {
	if slices.ContainsFunc(f.Regions, func(r deploykit.Region) bool { return r.ID == region }) {
		return nil
	}
	return &adviceError{problem: fmt.Sprintf("%s has no region %q", f.from.provider.Title, region), note: "choose from " + idsOf(f.regions(""))}
}

func (f serverOffer) checkSize(o *organization, size, region string) error {
	if !slices.ContainsFunc(f.Sizes, func(s deploykit.Size) bool { return s.ID == size }) {
		return &adviceError{problem: fmt.Sprintf("%s has no size %q", f.from.provider.Title, size), command: f.optionsCommand(o, cmp.Or(region, "<region>"))}
	}
	if region == "" {
		return nil
	}
	at, ok := f.Size(size, region)
	if ok && !at.SoldOut {
		return nil
	}
	problem := fmt.Sprintf("%s doesn't offer %s in %s", f.from.provider.Title, size, region)
	if ok {
		problem = fmt.Sprintf("%s has no %s left in %s right now", f.from.provider.Title, size, region)
	}
	return &adviceError{problem: problem, note: "for the sizes you can have there", command: f.optionsCommand(o, region)}
}

func idsOf(choices []choice) string {
	ids := make([]string, len(choices))
	for i, c := range choices {
		ids[i] = printable(c.id)
	}
	return strings.Join(ids, ", ")
}

func (f serverOffer) chooseRegion(ctx context.Context, stdin *input, size string) (string, error) {
	choices := f.regions(size)
	switch {
	case len(choices) == 0 && size != "":
		return "", fmt.Errorf("%s has no %s left anywhere right now", f.from.provider.Title, size)
	case len(choices) == 0:
		return "", f.errNothingInStock()
	case len(f.Regions) == 1:
		return choices[0].id, nil
	case !stdin.interactive:
		return "", &adviceError{problem: "which region?", note: "choose one with --region, from " + idsOf(choices)}
	}
	return stdin.choose(ctx, "Region", choices, "")
}

func (f serverOffer) chooseSize(ctx context.Context, o *organization, stdin *input, region string) (string, error) {
	choices := f.sizes(region)
	if len(choices) == 0 {
		return "", errors.New(f.from.provider.Title + " has nothing in stock in " + region)
	}
	if !stdin.interactive {
		return "", &adviceError{problem: "which size?", note: "choose one with --size", command: f.optionsCommand(o, region)}
	}
	return stdin.choose(ctx, "Size", choices, f.recommended(region))
}

func runServerCreate(ctx context.Context, args []string, getenv func(string) string, stdin *input, stdout, stderr *terminal) error {
	fs := newOrgFlags("server create", "[name]", "Make a server at a provider. In a terminal, it asks for what you leave out.")
	region := fs.String("region", "", "Make it in this `region`, such as fsn1")
	size := fs.String("size", "", "Make it this `size`, such as cx23")
	skipUpdates := fs.Bool("skip-security-updates", false, skipUpdatesUsage)
	connection := fs.String("connection", "", connectionUsage)
	yes := fs.Bool("yes", false, "Don't ask to confirm the price")
	noWait := fs.Bool("no-wait", false, noWaitUsage)
	asJSON := fs.Bool("json", false, jsonUsage)
	names, err := fs.parse(args, stdout)
	if err != nil {
		return err
	}
	if len(names) > 1 {
		return fs.errUsage("name one server")
	}
	if len(names) == 0 && !stdin.interactive {
		return fs.errUsage("name the server")
	}
	return fs.inOrganization(ctx, getenv, func(o *organization) error {
		taken, err := o.serverNames(ctx)
		if err != nil {
			return err
		}
		if len(names) == 1 {
			if problem := nameProblem(names[0], taken); problem != "" {
				return errName(names[0], problem)
			}
		}
		m, err := o.chooseConnection(ctx, stdin, *connection)
		if err != nil {
			return err
		}
		opts, err := o.client.FindServerOptions(ctx, o.ID, m.ID)
		if err != nil {
			return err
		}
		offer := serverOffer{ServerOptions: opts, from: m}
		wanted := http.CreateServerRequest{ConnectionID: m.ID, Region: *region, Size: *size, SecurityUpdates: new(!*skipUpdates)}
		if wanted.Region != "" {
			if err := offer.checkRegion(wanted.Region); err != nil {
				return err
			}
		}
		if wanted.Size != "" {
			if err := offer.checkSize(o, wanted.Size, wanted.Region); err != nil {
				return err
			}
		}
		if wanted.Region == "" {
			if wanted.Region, err = offer.chooseRegion(ctx, stdin, wanted.Size); err != nil {
				return err
			}
		}
		if wanted.Size == "" {
			if wanted.Size, err = offer.chooseSize(ctx, o, stdin, wanted.Region); err != nil {
				return err
			}
		}
		if len(names) == 1 {
			wanted.Name = names[0]
		} else if wanted.Name, err = askName(ctx, stdin, taken, freeName(wanted.Region, taken)); err != nil {
			return err
		}
		if !offer.free() && !*yes {
			if err := confirmPrice(ctx, o, offer, wanted, stdin); err != nil {
				return err
			}
		}

		s, err := o.client.CreateServer(context.WithoutCancel(ctx), o.ID, wanted)
		if err != nil {
			return err
		}
		if !*noWait {
			if s, err = o.awaitCreated(ctx, stderr, s); err != nil {
				return err
			}
		}
		if *asJSON {
			return stdout.json(s)
		}
		if *noWait {
			stdout.success("Creating " + strong(s.Name))
			stdout.lines("  " + runLine(o.command("server show "+s.Name)))
			return nil
		}
		stdout.success(strong(s.Name) + " is ready at " + strong(address(s)))
		return nil
	})
}

func confirmPrice(ctx context.Context, o *organization, offer serverOffer, wanted http.CreateServerRequest, stdin *input) error {
	price := "an amount it doesn't say"
	if monthly := offer.monthly(wanted.Size, wanted.Region); monthly != "" {
		price = monthly + " before tax"
	}
	region := wanted.Region
	if i := slices.IndexFunc(offer.Regions, func(r deploykit.Region) bool { return r.ID == region }); i >= 0 {
		region = printable(offer.Regions[i].Name)
	}
	what := fmt.Sprintf("%s will bill %s for %s%s, a %s in %s", offer.from.provider.Title, price, wanted.Name, o.place(), wanted.Size, region)
	if !stdin.interactive {
		return errNeedsYes("creating "+wanted.Name+" costs money", what+".")
	}
	stdin.t.block(stdin.t.text(printable(what)))
	return stdin.confirm(ctx, "Create it?", "nothing was created")
}

func (o *organization) awaitCreated(ctx context.Context, t *terminal, s *http.ServerResponse) (*http.ServerResponse, error) {
	var runningSince time.Time
	return o.watchServer(ctx, t, s, "Deploykit is still setting up "+s.Name, func(s *http.ServerResponse) (string, bool, error) {
		if done, err := o.settled(s); done || err != nil {
			return "", done, err
		}
		switch s.Status {
		case deploykit.ServerStarting:
			return withAttempts("Starting "+s.Name, s), false, nil
		case deploykit.ServerRunning:
			if runningSince.IsZero() {
				runningSince = time.Now()
			}
			if time.Since(runningSince) > agentInstallTime {
				return "", false, &adviceError{
					problem: fmt.Sprintf("the agent on %s didn't connect within %.0f minutes", s.Name, agentInstallTime.Minutes()),
					note:    "install it by hand",
					command: o.command("server agent install " + s.Name),
				}
			}
			return "Installing the agent on " + s.Name, false, nil
		}
		return withAttempts("Creating "+s.Name, s), false, nil
	})
}

func (o *organization) settled(s *http.ServerResponse) (ready bool, err error) {
	switch s.Status {
	case deploykit.ServerFailed:
		return false, o.errServerFailed(s)
	case deploykit.ServerDeleting:
		return false, errors.New("someone is deleting " + s.Name)
	}
	return s.Status == deploykit.ServerReady, nil
}

func (o *organization) errServerFailed(s *http.ServerResponse) error {
	problem := "couldn't create " + s.Name
	if s.Problem != nil {
		problem += "\n" + s.Problem.Message
	}
	return &adviceError{problem: problem, note: "delete " + s.Name + " before you try again", command: o.command("server delete " + s.Name)}
}

func (o *organization) serverNames(ctx context.Context) (map[string]bool, error) {
	servers, err := o.client.FindServers(ctx, o.ID)
	if err != nil {
		return nil, err
	}
	names := map[string]bool{}
	for _, s := range servers {
		names[s.Name] = true
	}
	return names, nil
}

func nameProblem(name string, taken map[string]bool) string {
	for _, f := range deploykit.ErrorFields((&deploykit.Server{Name: name, Status: deploykit.ServerRunning}).Validate()) {
		if f.Field == "name" {
			return f.Message()
		}
	}
	if taken[name] {
		return "Another server in this organization has this name."
	}
	return ""
}

func errName(name, problem string) error {
	return &adviceError{problem: fmt.Sprintf("%q can't be the server's name", name), note: problem}
}

func freeName(region string, taken map[string]bool) string {
	for n := 1; ; n++ {
		name := fmt.Sprintf("%s-%d", region, n)
		if nameProblem(name, nil) != "" {
			name = fmt.Sprintf("server-%d", n)
		}
		if !taken[name] {
			return name
		}
	}
}

func askName(ctx context.Context, stdin *input, taken map[string]bool, preferred string) (string, error) {
	question := "Name:"
	if preferred != "" {
		question = "Name " + muted("["+preferred+"]") + ":"
	}
	for {
		name, err := stdin.ask(ctx, question)
		if err != nil {
			return "", err
		}
		name = cmp.Or(name, preferred)
		problem := nameProblem(name, taken)
		if problem == "" {
			return name, nil
		}
		stdin.t.warn(sentence(problem))
	}
}

const skipUpdatesUsage = "Don't have the server install security updates by itself"

func setPort(port **int) func(string) error {
	return func(s string) error {
		n, err := strconv.Atoi(s)
		if err != nil {
			return errors.New("use a number")
		}
		*port = &n
		return nil
	}
}

func runServerAdd(ctx context.Context, args []string, getenv func(string) string, stdin *input, stdout, stderr *terminal) error {
	var wanted http.CreateServerRequest
	fs := newOrgFlags("server add", "[name]", "Add a Linux server of your own. It shows a command to run on the server, which installs deploykit's agent.")
	fs.StringVar(&wanted.Address, "address", "", "The server's `IP`, so deploykit can connect to it too")
	skipUpdates := fs.Bool("skip-security-updates", false, skipUpdatesUsage)
	fs.Func("ssh-port", "Connect over SSH on this `port`, not 22, or 0 for never", setPort(&wanted.SSHPort))
	fs.Func("listen-port", "Have the agent listen on this `port`, such as 8722", setPort(&wanted.ListenPort))
	noWait := fs.Bool("no-wait", false, "Don't wait for the agent to connect")
	asJSON := fs.Bool("json", false, jsonUsage+", without waiting for the agent")
	names, err := fs.parse(args, stdout)
	if err != nil {
		return err
	}
	if len(names) > 1 {
		return fs.errUsage("name one server")
	}
	if len(names) == 0 && !stdin.interactive {
		return fs.errUsage("name the server")
	}
	return fs.inOrganization(ctx, getenv, func(o *organization) error {
		if len(names) == 1 {
			wanted.Name = names[0]
		} else {
			taken, err := o.serverNames(ctx)
			if err != nil {
				return err
			}
			if wanted.Name, err = askName(ctx, stdin, taken, ""); err != nil {
				return err
			}
			if wanted.Address == "" {
				if wanted.Address, err = askAddress(ctx, stdin); err != nil {
					return err
				}
			}
		}
		if wanted.Address == "" && (wanted.SSHPort != nil || wanted.ListenPort != nil) {
			return &adviceError{problem: "deploykit can only connect to a port at an address", note: "give the server's too, with --address"}
		}
		wanted.SecurityUpdates = new(!*skipUpdates)
		s, err := o.client.CreateServer(context.WithoutCancel(ctx), o.ID, wanted)
		if err != nil {
			return err
		}
		return o.showInstall(ctx, s, *asJSON, *noWait, stdout, stderr)
	})
}

func askAddress(ctx context.Context, stdin *input) (string, error) {
	for {
		address, err := stdin.ask(ctx, "Public IP address "+muted("[none]")+":")
		if err != nil || address == "" {
			return "", err
		}
		if _, err := netip.ParseAddr(address); err == nil {
			return address, nil
		}
		stdin.t.warn("Enter an IPv4 or IPv6 address, or nothing")
	}
}
