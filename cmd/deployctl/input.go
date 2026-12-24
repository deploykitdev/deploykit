package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"golang.org/x/term"
)

type input struct {
	io.Reader
	interactive bool
	lines       *bufio.Reader
	t           *terminal
}

func newInput(r io.Reader, prompts *terminal) *input {
	f, ok := r.(*os.File)
	return &input{
		Reader:      r,
		interactive: ok && term.IsTerminal(int(f.Fd())) && prompts.live,
		lines:       bufio.NewReader(r),
		t:           prompts,
	}
}

func (in *input) ask(ctx context.Context, question string) (string, error) {
	in.t.prompt(question)
	type typed struct {
		line string
		err  error
	}
	done := make(chan typed, 1)
	go func() {
		line, err := in.lines.ReadString('\n')
		done <- typed{line, err}
	}()
	select {
	case answer := <-done:
		if answer.err != nil {
			in.t.lines("")
			return "", plainError("stopped")
		}
		return strings.TrimSpace(printable(answer.line)), nil
	case <-ctx.Done():
		return "", plainError("stopped")
	}
}

func (in *input) confirm(ctx context.Context, question, declined string) error {
	answer, err := in.ask(ctx, question+" "+muted("[y/N]"))
	if err != nil {
		return err
	}
	if answer = strings.ToLower(answer); answer != "y" && answer != "yes" {
		return plainError(declined)
	}
	return nil
}

func errNeedsYes(problem, consequence string) error {
	return &adviceError{problem: problem, note: consequence + " Add --yes to go ahead."}
}

type choice struct {
	id    string
	name  string
	cells []string
}

func (in *input) choose(ctx context.Context, what string, choices []choice, preferred string) (string, error) {
	rows := make([][]string, len(choices))
	for i, c := range choices {
		rows[i] = append([]string{muted(strconv.Itoa(i + 1))}, c.cells...)
	}
	in.t.block(columns(rows))
	question := what + ":"
	if preferred != "" {
		question = what + " " + muted("["+printable(preferred)+"]") + ":"
	}
	for {
		answer, err := in.ask(ctx, question)
		if err != nil {
			return "", err
		}
		if answer == "" {
			answer = preferred
		}
		var named []choice
		for _, c := range choices {
			if answer != "" && (c.id == answer || c.name == answer) {
				named = append(named, c)
			}
		}
		if len(named) == 1 {
			return named[0].id, nil
		}
		if n, err := strconv.Atoi(answer); err == nil && n >= 1 && n <= len(choices) {
			return choices[n-1].id, nil
		}
		in.t.warn(fmt.Sprintf("Type a number from 1 to %d, or a name from the list", len(choices)))
	}
}
