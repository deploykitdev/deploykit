package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/catalog"
	"github.com/deploykitdev/deploykit/docker"
)

const dirUsage = "`directory` of the catalog, which holds catalog.yaml"

func runCatalog(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	if len(args) > 0 {
		switch args[0] {
		case "check":
			return runCatalogCheck(args[1:], stdout, stderr)
		case "run":
			return runCatalogRun(ctx, args[1:], stdout, stderr)
		}
	}
	return errors.New("usage: deployctl catalog <check|run> [flags] [app...]")
}

func runCatalogCheck(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("deployctl catalog check", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dir := fs.String("dir", ".", dirUsage)
	slugs, err := parseArgs(fs, args)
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
	for _, slug := range slugs {
		if _, err := c.FindTemplate(slug); err != nil {
			failed++
			printProblems(stdout, slug, err)
			continue
		}
		fmt.Fprintf(stdout, "%s: ok\n", slug)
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

func printProblems(w io.Writer, slug string, err error) {
	fields := deploykit.ErrorFields(err)
	if len(fields) == 0 {
		fmt.Fprintf(w, "%s: %s\n", slug, errorText(err))
		return
	}
	fmt.Fprintf(w, "%s:\n", slug)
	for _, f := range fields {
		fmt.Fprintf(w, "  %s: %s\n", f.Field, f.Message())
	}
}

func runCatalogRun(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	answers := map[string]string{}
	fs := flag.NewFlagSet("deployctl catalog run", flag.ContinueOnError)
	fs.SetOutput(stderr)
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
	slugs, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if len(slugs) != 1 {
		return errors.New("usage: deployctl catalog run [flags] <app>")
	}
	slug := slugs[0]

	c, closeCatalog, err := openCatalog(*dir)
	if err != nil {
		return err
	}
	defer closeCatalog()
	template, err := c.FindTemplate(slug)
	if err != nil {
		printProblems(stdout, slug, err)
		return fmt.Errorf("%s failed the check, so it wasn't started", slug)
	}
	if answers, err = template.CompleteAnswers(answers); err != nil {
		printAnswerProblems(stdout, template, err)
		return fmt.Errorf("%s wasn't started, since it needs other answers. Give each with --set NAME=value", slug)
	}

	app := docker.NewApp(template, answers)
	app.StartTimeout = *timeout
	app.Progress = stderr
	err = showApp(ctx, app, template, *test, stdout)
	return errors.Join(err, app.Close())
}

func showApp(ctx context.Context, app *docker.App, t *deploykit.Template, test bool, stdout io.Writer) error {
	if err := app.Open(ctx); err != nil {
		if ctx.Err() != nil {
			return errors.New("stopped before the app had started")
		}
		return err
	}
	printRunning(stdout, app, t)
	if test {
		return nil
	}
	fmt.Fprintf(stdout, "\nIts logs: docker compose -p %s logs -f\nPress Ctrl-C to stop it and delete its data.\n", app.Project())
	<-ctx.Done()
	fmt.Fprintln(stdout)
	return nil
}

func parseArgs(fs *flag.FlagSet, args []string) ([]string, error) {
	var names []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		if fs.NArg() == 0 {
			return names, nil
		}
		names = append(names, fs.Arg(0))
		args = fs.Args()[1:]
	}
}

func printAnswerProblems(w io.Writer, t *deploykit.Template, err error) {
	for _, f := range deploykit.ErrorFields(err) {
		fmt.Fprintf(w, "  %s%s: %s\n", f.Field, describeQuestion(t, f.Field), f.Message())
	}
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

func printRunning(w io.Writer, app *docker.App, t *deploykit.Template) {
	fmt.Fprintf(w, "\n%s %s is running.\n\n", t.Name, t.Version)
	for _, d := range t.Domains {
		fmt.Fprintf(w, "  %s  %s\n", d.Name, app.URL(d.Name))
	}
	for _, p := range t.Ports {
		fmt.Fprintf(w, "  %s  localhost:%s (%s)\n", p.Name, app.Port(p.Name), p.Protocol)
	}
	for _, s := range t.Next {
		fmt.Fprintf(w, "\n%s\n", s.Title)
		if s.Text != "" {
			fmt.Fprintf(w, "  %s\n", s.Text)
		}
		if s.Open != "" {
			fmt.Fprintf(w, "  %s\n", app.URL(s.Open))
		}
		for _, name := range s.Show {
			fmt.Fprintf(w, "  %s: %s\n", name, app.Value(name))
		}
	}
}
