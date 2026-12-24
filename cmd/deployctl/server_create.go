package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/http"
)

const connectionUsage = "Make it with this connection, by `name` or ID, when you have several"

type maker struct {
	*deploykit.Connection
	provider deploykit.ProviderInfo
}

func (m maker) String() string {
	if m.Name == m.provider.Title {
		return printable(m.Name)
	}
	return printable(m.Name + ", " + m.provider.Title)
}

func (o *organization) findMakers(ctx context.Context) ([]maker, error) {
	providers, err := o.client.FindProviders(ctx)
	if err != nil {
		return nil, err
	}
	conns, err := o.client.FindConnections(ctx, o.ID)
	if err != nil {
		return nil, err
	}
	var makers []maker
	for _, c := range conns {
		m := maker{Connection: c, provider: deploykit.ProviderInfo{Title: c.Provider}}
		if i := slices.IndexFunc(providers, func(p deploykit.ProviderInfo) bool { return p.Name == c.Provider }); i >= 0 {
			m.provider = providers[i]
		}
		makers = append(makers, m)
	}
	return makers, nil
}

func (o *organization) findMaker(ctx context.Context, id deploykit.ConnectionID) (maker, error) {
	makers, err := o.findMakers(ctx)
	if err != nil {
		return maker{}, err
	}
	i := slices.IndexFunc(makers, func(m maker) bool { return m.ID == id })
	if i < 0 {
		return maker{}, errors.New("the server's connection is gone")
	}
	return makers[i], nil
}

func (o *organization) chooseMaker(ctx context.Context, stdin *input, wanted string) (maker, error) {
	makers, err := o.findMakers(ctx)
	if err != nil {
		return maker{}, err
	}
	makers = slices.DeleteFunc(makers, func(m maker) bool { return !m.provider.Can(deploykit.CapabilityServers) })
	if len(makers) == 0 {
		return maker{}, &adviceError{
			problem: "no provider is connected" + o.place() + " to make servers at",
			note:    "connect one at " + o.target.URL + "/" + o.ID.String() + "/settings/connections, or add a server of your own",
			command: o.command("server add"),
		}
	}
	if wanted == "" && len(makers) == 1 {
		return makers[0], nil
	}
	if wanted == "" && stdin.interactive {
		choices := make([]choice, len(makers))
		for i, m := range makers {
			choices[i] = choice{m.ID.String(), []string{m.String()}}
		}
		if wanted, err = stdin.choose(ctx, "Connection", choices, ""); err != nil {
			return maker{}, err
		}
	}
	var rows []row
	var found []maker
	for _, m := range makers {
		rows = append(rows, row{m.String(), muted(m.ID.String())})
		if m.ID.String() == wanted || m.Name == wanted {
			found = append(found, m)
		}
	}
	switch {
	case len(found) == 1:
		return found[0], nil
	case wanted == "":
		return maker{}, &adviceError{problem: "which connection?", details: rows, note: "choose one with --connection"}
	case len(found) > 1:
		return maker{}, &adviceError{problem: fmt.Sprintf("there are %d connections named %q", len(found), wanted), details: rows, note: "use its ID instead"}
	}
	return maker{}, &adviceError{problem: fmt.Sprintf("there is no connection %q", wanted), details: rows, note: "choose one of these with --connection"}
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
	return fs.inOrganization(ctx, getenv, func(o *organization) error {
		m, err := o.chooseMaker(ctx, stdin, *connection)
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
		offer := serverOffer{ServerOptions: opts, provider: m.provider.Title}
		if len(regions) == 0 {
			choices := offer.regions("")
			if len(choices) == 0 {
				return offer.errNothingInStock()
			}
			stdout.block(columns(cellsOf(choices)))
			stdout.block("For the sizes in one", runLine(o.command("server options <region>")))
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
	provider string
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
		choices = append(choices, choice{r.ID, []string{strong(printable(r.ID)), regionName(r), price}})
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
		choices = append(choices, choice{s.ID, []string{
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
	return errors.New(f.provider + " can't make a server anywhere right now. Try again later.")
}

func (f serverOffer) checkRegion(region string) error {
	if slices.ContainsFunc(f.Regions, func(r deploykit.Region) bool { return r.ID == region }) {
		return nil
	}
	return &adviceError{problem: fmt.Sprintf("%s has no region %q", f.provider, region), note: "choose from " + idsOf(f.regions(""))}
}

func (f serverOffer) checkSize(o *organization, size, region string) error {
	if !slices.ContainsFunc(f.Sizes, func(s deploykit.Size) bool { return s.ID == size }) {
		return &adviceError{problem: fmt.Sprintf("%s has no size %q", f.provider, size), command: o.command("server options " + cmp.Or(region, "<region>"))}
	}
	if region == "" {
		return nil
	}
	at, ok := f.Size(size, region)
	if ok && !at.SoldOut {
		return nil
	}
	problem := fmt.Sprintf("%s doesn't offer %s in %s", f.provider, size, region)
	if ok {
		problem = fmt.Sprintf("%s has no %s left in %s right now", f.provider, size, region)
	}
	return &adviceError{problem: problem, note: "for the sizes you can have there", command: o.command("server options " + region)}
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
		return "", fmt.Errorf("%s has no %s left anywhere right now", f.provider, size)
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
		return "", errors.New(f.provider + " has nothing in stock in " + region)
	}
	if !stdin.interactive {
		return "", &adviceError{problem: "which size?", note: "choose one with --size", command: o.command("server options " + region)}
	}
	return stdin.choose(ctx, "Size", choices, f.recommended(region))
}

func runServerCreate(ctx context.Context, args []string, getenv func(string) string, stdin *input, stdout, stderr *terminal) error {
	fs := newOrgFlags("server create", "[name]", "Make a server at a provider. In a terminal, it asks for what you leave out.")
	region := fs.String("region", "", "Make it in this `region`, such as fsn1")
	size := fs.String("size", "", "Make it this `size`, such as cx23")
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
		m, err := o.chooseMaker(ctx, stdin, *connection)
		if err != nil {
			return err
		}
		opts, err := o.client.FindServerOptions(ctx, o.ID, m.ID)
		if err != nil {
			return err
		}
		offer := serverOffer{ServerOptions: opts, provider: m.provider.Title}
		wanted := http.NewServerRequest{ConnectionID: m.ID, Region: *region, Size: *size}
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

func confirmPrice(ctx context.Context, o *organization, offer serverOffer, wanted http.NewServerRequest, stdin *input) error {
	price := "an amount it doesn't say"
	if monthly := offer.monthly(wanted.Size, wanted.Region); monthly != "" {
		price = monthly + " before tax"
	}
	region := wanted.Region
	if i := slices.IndexFunc(offer.Regions, func(r deploykit.Region) bool { return r.ID == region }); i >= 0 {
		region = printable(offer.Regions[i].Name)
	}
	what := fmt.Sprintf("%s will bill %s for %s%s, a %s in %s", offer.provider, price, wanted.Name, o.place(), wanted.Size, region)
	if !stdin.interactive {
		return &adviceError{problem: "creating " + wanted.Name + " costs money", note: what + ". Add --yes to go ahead."}
	}
	stdin.t.block(stdin.t.text(printable(what)))
	ok, err := stdin.confirm(ctx, "Create it?")
	if err != nil {
		return err
	}
	if !ok {
		return plainError("nothing was created")
	}
	return nil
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
		return "Another server has this name."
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
