package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/catalog"
	"github.com/deploykitdev/deploykit/docker"
)

const dirUsage = "`directory` of the catalog, which holds catalog.yaml"

func runCatalog(ctx context.Context, args []string, stdout, stderr *terminal) error {
	fs := newFlags("deployctl catalog <check|run>", "Check a catalog's apps, or run one of them on this computer.")
	if len(args) == 0 {
		fs.printHelp(stdout)
		return nil
	}
	switch args[0] {
	case "check":
		return runCatalogCheck(args[1:], stdout)
	case "run":
		return runCatalogRun(ctx, args[1:], stdout, stderr)
	}
	if _, err := fs.parse(args, stdout); err != nil {
		return err
	}
	return fs.errUsage(fmt.Sprintf("there is no command %q", "catalog "+args[0]))
}

func runCatalogCheck(args []string, stdout *terminal) error {
	fs := newFlags("deployctl catalog check [app...]", "Check that apps follow the catalog's format. Without a name, all of them.")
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

	failed := 0
	var results []string
	for _, slug := range slugs {
		if _, err := c.FindTemplate(slug); err != nil {
			failed++
			results = append(results, describeProblems(stdout, slug, err))
			continue
		}
		results = append(results, muted("✓ "+slug))
	}
	if len(results) > 0 {
		stdout.block(results...)
	}
	if failed > 0 {
		return fmt.Errorf("%d of %d apps failed the check", failed, len(slugs))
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
		lines = append(lines, "    "+t.wrap(errorText(err), 4))
	}
	for _, f := range fields {
		lines = append(lines, "    "+muted(f.Field), "    "+t.wrap(f.Message(), 4))
	}
	return strings.Join(lines, "\n")
}

func runCatalogRun(ctx context.Context, args []string, stdout, stderr *terminal) error {
	answers := map[string]string{}
	fs := newFlags("deployctl catalog run <app>", "Run an app on this computer as deploykit would, to try it.")
	dir := fs.String("dir", ".", dirUsage)
	test := fs.Bool("test", false, "stop once the app has started and its domains answer")
	timeout := fs.Duration("timeout", 5*time.Minute, "how long the app may take to start, after its images are here")
	fs.Func("set", "`NAME=value` to answer one of the app's questions, once for each", func(s string) error {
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
		return fmt.Errorf("%s failed the check, so it wasn't started", slug)
	}
	if answers, err = template.CompleteAnswers(answers); err != nil {
		stdout.block(describeAnswerProblems(stdout, template, err))
		return &adviceError{slug + " needs other answers", "deployctl catalog run " + slug + " --set NAME=value"}
	}

	app := docker.NewApp(template, answers)
	app.StartTimeout = *timeout
	return showApp(ctx, app, template, *test, stdout, stderr)
}

func showApp(ctx context.Context, app *docker.App, t *deploykit.Template, test bool, stdout, stderr *terminal) error {
	var warnings []string
	var logs bytes.Buffer
	progress := &stages{t: stderr}
	app.Stage = progress.show
	app.Warn = func(s string) { warnings = append(warnings, s) }
	app.Logs = &logs

	err := app.Open(ctx)
	progress.end()
	for _, w := range warnings {
		stderr.warn(w)
	}
	switch {
	case err == nil:
		printRunning(stdout, app, t)
		if !test {
			stdout.block(muted("Logs") + columnGap + "docker compose -p " + app.Project() + " logs -f")
			stdout.block("Ctrl-C stops " + t.Name + " and deletes its data.")
			<-ctx.Done()
			stdout.clearInterrupt()
		}
	case ctx.Err() != nil:
		err = plainError("stopped before " + t.Name + " had started")
	case logs.Len() > 0:
		stderr.block(muted(printableLines(strings.TrimSpace(logs.String()))))
	}

	closeErr := app.Close()
	progress.end()
	if err == nil && closeErr == nil {
		stdout.success(t.Name + " and its data are removed")
	}
	if closeErr != nil {
		err = errors.Join(err, closeErr)
	}
	return err
}

func describeAnswerProblems(w *terminal, t *deploykit.Template, err error) string {
	var rows []row
	for _, f := range deploykit.ErrorFields(err) {
		rows = append(rows, row{f.Field, f.Message() + muted(describeQuestion(t, f.Field))})
	}
	return w.table(rows)
}

func describeQuestion(t *deploykit.Template, name string) string {
	for _, x := range t.Variables {
		if x.Name != name || x.Ask == nil {
			continue
		}
		var values []string
		for _, o := range x.Ask.Options {
			values = append(values, o.Value)
		}
		if len(values) == 0 {
			return fmt.Sprintf(" (%s)", x.Ask.Label)
		}
		return fmt.Sprintf(" (%s: %s)", x.Ask.Label, strings.Join(values, ", "))
	}
	return ""
}

func printRunning(w *terminal, app *docker.App, t *deploykit.Template) {
	w.success(strong(t.Name) + " " + t.Version + " is running")
	var rows []row
	for _, d := range t.Domains {
		rows = append(rows, row{muted(d.Name), app.URL(d.Name)})
	}
	for _, p := range t.Ports {
		rows = append(rows, row{muted(p.Name), fmt.Sprintf("localhost:%s (%s)", app.Port(p.Name), p.Protocol)})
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
