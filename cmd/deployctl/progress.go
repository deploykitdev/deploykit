package main

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

const (
	clearLine       = "\r\x1b[K"
	lineUp          = "\x1b[A"
	hideCursor      = "\x1b[?25l"
	showCursor      = "\x1b[?25h"
	echoedInterrupt = "^C"
	spinnerPeriod   = 100 * time.Millisecond

	stopHint = ". Ctrl-C to stop."
)

var spinnerFrames = strings.Split("⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏", "")

func (t *terminal) wait(status func() string, hint string) (stop func()) {
	if !t.live {
		t.block(status() + hint)
		return func() {}
	}
	room := t.width - len(t.margin) - len(echoedInterrupt) - 1
	fmt.Fprint(t, "\n"+hideCursor)
	done, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		tick := time.NewTicker(spinnerPeriod)
		defer tick.Stop()
		for i := 0; ; i++ {
			line := spinnerFrames[i%len(spinnerFrames)] + " " + status()
			if lipgloss.Width(line+hint) <= room {
				line += hint
			}
			fmt.Fprint(t, clearLine+t.margin+muted(ansi.Truncate(line, room, "…")))
			select {
			case <-done:
				return
			case <-tick.C:
			}
		}
	}()
	return func() {
		close(done)
		<-stopped
		fmt.Fprint(t, clearLine+lineUp+showCursor)
	}
}

func (t *terminal) clearInterrupt() {
	if t.live {
		fmt.Fprint(t, clearLine)
	}
}

type stages struct {
	t    *terminal
	hint string
	stop func()

	mu    sync.Mutex
	name  string
	since time.Time
}

func (s *stages) show(name string) {
	if !s.t.live {
		s.t.lines(name)
		return
	}
	s.mu.Lock()
	s.name, s.since = name, time.Now()
	s.mu.Unlock()
	if s.stop == nil {
		s.stop = s.t.wait(s.status, s.hint)
	}
}

func (s *stages) status() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.name + ", " + clock(time.Since(s.since))
}

func (s *stages) end() {
	if s.stop != nil {
		s.stop()
		s.stop = nil
	}
}

func clock(d time.Duration) string {
	seconds := int(max(d, 0).Round(time.Second).Seconds())
	return fmt.Sprintf("%d:%02d", seconds/60, seconds%60)
}
