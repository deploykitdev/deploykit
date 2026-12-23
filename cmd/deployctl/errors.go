package main

type plainError string

const errStopped plainError = ""

func (e plainError) Error() string { return string(e) }

type adviceError struct {
	problem string
	details []row
	note    string
	command string
	aside   string
}

func (e *adviceError) Error() string { return e.problem + e.advice() }

func (e *adviceError) advice() string {
	var s string
	if e.note != "" {
		s = ". " + sentence(e.note)
	}
	if e.command != "" {
		s += ". Run: " + e.command
	}
	return s
}
