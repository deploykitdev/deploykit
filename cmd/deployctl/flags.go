package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
)

type flags struct {
	*flag.FlagSet
	arguments string
	about     string
}

func newFlags(command, arguments, about string) *flags {
	fs := flag.NewFlagSet(command, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	return &flags{FlagSet: fs, arguments: arguments, about: about}
}

func (f *flags) parse(args []string, stdout *terminal) ([]string, error) {
	var names []string
	for {
		if err := f.Parse(args); errors.Is(err, flag.ErrHelp) {
			f.printHelp(stdout)
			return nil, err
		} else if err != nil {
			return nil, &adviceError{problem: explainFlag(err, args), command: "deployctl " + f.Name() + " --help"}
		}
		if f.NArg() == 0 {
			return names, nil
		}
		names = append(names, f.Arg(0))
		args = f.Args()[1:]
	}
}

func explainFlag(err error, args []string) string {
	said := err.Error()
	if name, ok := strings.CutPrefix(said, "flag provided but not defined: -"); ok {
		typed := "--" + name
		for _, arg := range args {
			if flag, _, _ := strings.Cut(arg, "="); flag == "-"+name {
				typed = flag
			}
		}
		return "there is no flag " + typed
	}
	if name, ok := strings.CutPrefix(said, "flag needs an argument: -"); ok {
		return fmt.Sprintf("--%s needs a value", name)
	}
	return strings.NewReplacer(" for flag -", " for --", " for -", " for --").Replace(said)
}

func (f *flags) printHelp(t *terminal) {
	t.block(synopsis(strong("deployctl "+f.Name()), f.arguments))
	t.block(t.text(f.about))
	var rows []row
	f.VisitAll(func(x *flag.Flag) {
		value, usage := flag.UnquoteUsage(x)
		if value != "" {
			value = "<" + value + ">"
			if x.DefValue != "" {
				usage += " (default " + x.DefValue + ")"
			}
		}
		rows = append(rows, row{synopsis("--"+x.Name, value), usage})
	})
	if len(rows) > 0 {
		t.block(t.table(rows))
	}
}

func (f *flags) errUsage(problem string) error {
	return &adviceError{problem: problem, command: strings.TrimSpace("deployctl " + f.Name() + " " + f.arguments)}
}

func synopsis(command, arguments string) string {
	if arguments == "" {
		return command
	}
	return command + " " + muted(arguments)
}
