package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/catalog"
	"github.com/deploykitdev/deploykit/docker"
)

const dirUsage = "Catalog `directory`, the one with catalog.yaml in it"

func runCatalog(ctx context.Context, args []string, stdout, stderr *terminal) error {
	if len(args) == 0 {
		printHelp(stdout, "deployctl catalog", catalogCommands)
		return nil
	}
	switch args[0] {
	case "help", "-h", "--help":
		printHelp(stdout, "deployctl catalog", catalogCommands)
		return nil
	case "check":
		return runCatalogCheck(args[1:], stdout)
	case "run":
		return runCatalogRun(ctx, args[1:], stdout, stderr)
	}
	return &adviceError{problem: fmt.Sprintf("there is no command %q", "catalog "+args[0]), command: "deployctl catalog help"}
}

func runCatalogCheck(args []string, stdout *terminal) error {
	fs := newFlags("catalog check", "[app...]", "Check that apps follow the catalog's format. Without a name, all of them.")
	dir := fs.String("dir", ".", dirUsage)
	slugs, err := fs.parse(args, stdout)
	if err != nil {
		return err
	}

	c, closeCatalog, err := openCatalog(*dir)
	if err != nil {
		return err
	}
	defer closeCatalog()
	if len(slugs) == 0 {
		if slugs, err = c.Slugs(); err != nil {
			return err
		}
	}

	var passed, failed []string
	for _, slug := range slugs {
		if _, err := c.FindTemplate(slug); err != nil {
			failed = append(failed, describeProblems(stdout, slug, err))
			continue
		}
		passed = append(passed, muted("✓ "+slug))
	}
	if len(passed) > 0 {
		stdout.block(passed...)
	}
	for _, problems := range failed {
		stdout.block(problems)
	}
	if len(failed) > 0 {
		return plainError(fmt.Sprintf("%d of %d apps failed the check", len(failed), len(slugs)))
	}
	return nil
}

func openCatalog(dir string) (*catalog.Catalog, func() error, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, nil, err
	}
	c, err := catalog.Read(root.FS())
	if err != nil {
		root.Close()
		return nil, nil, err
	}
	return c, root.Close, nil
}

func describeProblems(t *terminal, slug string, err error) string {
	lines := []string{bad("✗") + " " + strong(slug)}
	fields := deploykit.ErrorFields(err)
	if len(fields) == 0 {
		lines = append(lines, "  "+t.wrap(errorText(err), 2))
	}
	for _, f := range fields {
		lines = append(lines, "", "  "+muted(f.Field), "  "+t.wrap(f.Message(), 2))
	}
	return strings.Join(lines, "\n")
}

func runCatalogRun(ctx context.Context, args []string, stdout, stderr *terminal) error {
	answers := map[string]string{}
	fs := newFlags("catalog run", "<app>", "Run an app on this computer as deploykit would, to try it.")
	dir := fs.String("dir", ".", dirUsage)
	test := fs.Bool("test", false, "Stop once the app has started and its domains answer")
	timeout := fs.Duration("timeout", 5*time.Minute, "How long the app may take to start, images aside")
	fs.Func("set", "Answer one of the app's questions, as `NAME=value`", func(s string) error {
		name, value, ok := strings.Cut(s, "=")
		if !ok || name == "" {
			return errors.New("write it as NAME=value")
		}
		answers[name] = value
		return nil
	})
	slugs, err := fs.parse(args, stdout)
	if err != nil {
		return err
	}
	if len(slugs) != 1 {
		return fs.errUsage("name one app")
	}
	slug := slugs[0]

	c, closeCatalog, err := openCatalog(*dir)
	if err != nil {
		return err
	}
	defer closeCatalog()
	template, err := c.FindTemplate(slug)
	if err != nil {
		stdout.block(describeProblems(stdout, slug, err))
		return plainError("the app wasn't started")
	}
	if answers, err = template.CompleteAnswers(answers); err != nil {
		return errAnswers(template, err)
	}

	app := docker.NewApp(template, answers)
	app.StartTimeout = *timeout
	return showApp(ctx, app, template, *test, stdout, stderr)
}

func showApp(ctx context.Context, app *docker.App, t *deploykit.Template, test bool, stdout, stderr *terminal) error {
	var warnings []string
	progress := &stages{t: stderr, hint: stopHint}
	app.Stage = progress.show
	app.Warn = func(s string) { warnings = append(warnings, s) }
	showedLogs := false
	app.Logs = func(services []string, logs string) {
		showedLogs = true
		progress.end()
		stderr.block(muted("Last logs of "+strings.Join(services, ", ")), indent(printableLines(logs)))
	}

	err := app.Open(ctx)
	progress.end()
	for _, w := range warnings {
		stderr.warn(w)
	}
	if err == nil {
		printRunning(stdout, app, t)
		if !test {
			stdout.block(stdout.table([]row{
				{muted("Logs"), "docker compose -p " + app.Project() + " logs -f"},
				{muted("Ctrl-C"), "stops " + t.Name + " and deletes its data"},
			}))
			<-ctx.Done()
			stdout.clearInterrupt()
		}
	}

	stoppedEarly := err != nil && ctx.Err() != nil
	progress.hint = ""
	closeErr := app.Close()
	progress.end()
	if closeErr != nil {
		err = errors.Join(err, closeErr)
	}
	var left *docker.LeftoverError
	if errors.As(err, &left) {
		return &adviceError{problem: err.Error(), note: left.Remedy, command: left.Command}
	}
	if closeErr != nil {
		return err
	}
	stopped := "Stopped " + t.Name + " and deleted its data"
	var failedStart *docker.StartError
	switch {
	case err == nil:
		stdout.success(stopped)
	case stoppedEarly:
		stderr.success(stopped)
		return errStopped
	case errors.As(err, &failedStart):
		var remedies []string
		if showedLogs {
			remedies = append(remedies, "fix what its logs show")
		}
		if failedStart.TimedOut {
			remedies = append(remedies, "wait longer with --timeout")
		}
		return &adviceError{problem: err.Error(), note: strings.Join(remedies, ", or "), aside: "Deleted " + t.Name + " and its data"}
	}
	return err
}

func errAnswers(t *deploykit.Template, err error) error {
	advice := &adviceError{problem: "some answers for " + t.Name + " are missing or wrong"}
	var add string
	for _, f := range deploykit.ErrorFields(err) {
		told := f.Message()
		if i := slices.IndexFunc(t.Variables, func(x deploykit.TemplateVariable) bool { return x.Name == f.Field && x.Ask != nil }); i >= 0 {
			told += "\n" + describeQuestion(f.Field, t.Variables[i].Ask)
			add += " --set " + f.Field + "=<value>"
		}
		advice.details = append(advice.details, row{f.Field, strings.TrimSpace(told)})
	}
	if add != "" {
		advice.note = "add to your command:" + add
	}
	return advice
}

func describeQuestion(name string, ask *deploykit.TemplateQuestion) string {
	var hint string
	if !strings.EqualFold(ask.Label, name) {
		hint = ask.Label
	}
	if len(ask.Options) == 0 {
		return hint
	}
	var values []string
	for _, o := range ask.Options {
		values = append(values, o.Value)
	}
	if hint != "" {
		hint += ": "
	}
	return hint + strings.Join(values, ", ")
}

func printRunning(w *terminal, app *docker.App, t *deploykit.Template) {
	w.success(strong(t.Name) + " " + t.Version + " is running")
	var rows []row
	for _, d := range t.Domains {
		rows = append(rows, row{muted(d.Name), strong(app.URL(d.Name))})
	}
	for _, p := range t.Ports {
		rows = append(rows, row{muted(p.Name), strong("localhost:"+app.Port(p.Name)) + " " + muted(string(p.Protocol))})
	}
	if len(rows) > 0 {
		w.block(w.table(rows))
	}
	onlyDomain := len(t.Domains) == 1
	for _, s := range t.Next {
		w.block(strong(s.Title))
		if s.Text != "" {
			w.lines(w.text(s.Text))
		}
		if s.Open != "" && !onlyDomain {
			w.lines(app.URL(s.Open))
		}
		var values []row
		for _, name := range s.Show {
			values = append(values, row{muted(name), app.Value(name)})
		}
		if len(values) > 0 {
			w.lines(w.table(values))
		}
	}
}
