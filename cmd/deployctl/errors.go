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

func (e *adviceError) Error() string { return e.problem }
