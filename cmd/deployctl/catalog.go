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
)

const dirUsage = "Catalog `directory`, the one with catalog.yaml in it"

func runCatalog(ctx context.Context, args []string, getenv func(string) string, stdout, stderr *terminal) error {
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
		return runCatalogRun(ctx, args[1:], getenv, stdout, stderr)
	case "logs":
		return runCatalogLogs(ctx, args[1:], getenv, stdout)
	case "stop":
		return runCatalogStop(ctx, args[1:], getenv, stdout, stderr)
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

func runCatalogRun(ctx context.Context, args []string, getenv func(string) string, stdout, stderr *terminal) error {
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
	slug, err := fs.oneApp(slugs)
	if err != nil {
		return err
	}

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

	file, err := runningFile(getenv, template.Slug)
	if err != nil {
		return err
	}
	release, err := holdRun(file)
	if errors.Is(err, errRunning) {
		return errAlreadyRunning(template)
	}
	if err != nil {
		return err
	}
	defer release()
	engine, err := openEngine(ctx, getenv)
	if err != nil {
		return err
	}
	defer engine.Close()
	app := newTrial(engine, template, answers)
	app.StartTimeout = *timeout
	return showApp(ctx, app, template, *test, stdout, stderr)
}

func (f *flags) oneApp(slugs []string) (string, error) {
	if len(slugs) != 1 {
		return "", f.errUsage("name one app")
	}
	return slugs[0], nil
}

func runCatalogLogs(ctx context.Context, args []string, getenv func(string) string, stdout *terminal) error {
	about := fmt.Sprintf("Follow the logs of an app started with catalog run, from the last %d lines of each service.", followedLogLines)
	fs := newFlags("catalog logs", "<app>", about)
	service := fs.String("service", "", "Only this `service`")
	noFollow := fs.Bool("no-follow", false, "Print all the logs so far and exit")
	slugs, err := fs.parse(args, stdout)
	if err != nil {
		return err
	}
	slug, err := fs.oneApp(slugs)
	if err != nil {
		return err
	}
	engine, err := openEngine(ctx, getenv)
	if err != nil {
		return err
	}
	defer engine.Close()
	found, err := engine.FindContainers(ctx, trialID(slug))
	if err != nil {
		return err
	}
	if len(found) == 0 {
		return errNotRunning(slug)
	}
	if *service != "" && !slices.ContainsFunc(found, func(c *deploykit.Container) bool { return c.Name == *service }) {
		return fs.errUsage(slug + " has no service " + *service)
	}
	if *noFollow {
		return printLogs(ctx, engine, trialID(slug), *service, stdout)
	}
	filter := deploykit.LogFilter{Container: *service, Tail: followedLogLines}
	err = newReconciler(engine).FollowLogs(ctx, trialID(slug), filter, func(line *deploykit.LogLine) error {
		printLogLine(stdout, line)
		return nil
	})
	if ctx.Err() != nil {
		stdout.clearInterrupt()
		return nil
	}
	return err
}

func printLogs(ctx context.Context, engine trialEngine, id deploykit.AppID, service string, stdout *terminal) error {
	var lines []*deploykit.LogLine
	err := newReconciler(engine).ReadLogs(ctx, id, deploykit.LogFilter{Container: service}, func(line *deploykit.LogLine) error {
		lines = append(lines, line)
		return nil
	})
	if err != nil {
		return err
	}
	slices.SortStableFunc(lines, func(a, b *deploykit.LogLine) int { return a.Time.Compare(b.Time) })
	for _, line := range lines {
		printLogLine(stdout, line)
	}
	return nil
}

func printLogLine(stdout *terminal, line *deploykit.LogLine) {
	stdout.lines(muted(line.Container) + columnGap + printableLines(line.Text))
}

func runCatalogStop(ctx context.Context, args []string, getenv func(string) string, stdout, stderr *terminal) error {
	fs := newFlags("catalog stop", "<app>", "Delete an app started with catalog run, and its data.")
	slugs, err := fs.parse(args, stdout)
	if err != nil {
		return err
	}
	slug, err := fs.oneApp(slugs)
	if err != nil {
		return err
	}
	engine, err := openEngine(ctx, getenv)
	if err != nil {
		return err
	}
	defer engine.Close()
	file, err := runningFile(getenv, slug)
	if err != nil {
		return err
	}
	progress := &stages{t: stderr}
	progress.show("Deleting " + slug + " and its data")
	defer progress.end()
	interrupted, err := interruptRun(ctx, file)
	if err != nil {
		return err
	}
	left, err := isLeft(ctx, engine, trialID(slug))
	if err != nil {
		return err
	}
	if !left && !interrupted {
		return errNotRunning(slug)
	}
	err = deleteTrial(ctx, engine, trialID(slug))
	progress.end()
	if err != nil {
		return err
	}
	stdout.success("Deleted " + slug + " and its data")
	return nil
}

func errNotRunning(slug string) error {
	return &adviceError{problem: slug + " isn't running on this computer", command: "deployctl catalog run " + slug}
}

func showApp(ctx context.Context, app *trial, t *deploykit.Template, test bool, stdout, stderr *terminal) error {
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
				{muted("Logs"), "deployctl catalog logs " + t.Slug},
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
	var left *adviceError
	if errors.As(err, &left) {
		left.problem = err.Error()
		return left
	}
	if closeErr != nil {
		return err
	}
	stopped := "Stopped " + t.Name + " and deleted its data"
	var failedStart *startError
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
		if failedStart.timedOut {
			remedies = append(remedies, "wait longer with --timeout")
		}
		return &adviceError{problem: err.Error(), note: strings.Join(remedies, ", or "), aside: "Deleted " + t.Name + " and its data"}
	}
	return err
}

func errAnswers(t *deploykit.Template, err error) error {
	advice := &adviceError{problem: "some answers for " + t.Name + " are missing or wrong"}
	for _, f := range deploykit.ErrorFields(err) {
		told := f.Message()
		if i := slices.IndexFunc(t.Variables, func(x deploykit.TemplateVariable) bool { return x.Name == f.Field && x.Ask != nil }); i >= 0 {
			told += "\n" + describeQuestion(f.Field, t.Variables[i].Ask)
			advice.note = "answer with --set NAME=value"
		}
		advice.details = append(advice.details, row{f.Field, strings.TrimSpace(told)})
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

func printRunning(w *terminal, app *trial, t *deploykit.Template) {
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
