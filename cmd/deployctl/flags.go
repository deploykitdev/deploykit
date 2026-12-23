package main

import (
	"errors"
	"flag"
	"io"
)

type flags struct {
	*flag.FlagSet
	synopsis string
	about    string
}

func newFlags(synopsis, about string) *flags {
	fs := flag.NewFlagSet(synopsis, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	return &flags{FlagSet: fs, synopsis: synopsis, about: about}
}

func (f *flags) parse(args []string, stdout *terminal) ([]string, error) {
	var names []string
	for {
		if err := f.Parse(args); errors.Is(err, flag.ErrHelp) {
			f.printHelp(stdout)
			return nil, err
		} else if err != nil {
			return nil, err
		}
		if f.NArg() == 0 {
			return names, nil
		}
		names = append(names, f.Arg(0))
		args = f.Args()[1:]
	}
}

func (f *flags) printHelp(t *terminal) {
	t.block(strong(f.synopsis))
	t.block(t.text(f.about))
	var rows []row
	f.VisitAll(func(x *flag.Flag) {
		value, usage := flag.UnquoteUsage(x)
		label := "--" + x.Name
		if value != "" {
			label += " " + muted("<"+value+">")
		}
		rows = append(rows, row{label, sentence(usage)})
	})
	if len(rows) > 0 {
		t.block(t.table(rows))
	}
}

func (f *flags) errUsage(problem string) error { return &adviceError{problem, f.synopsis} }
