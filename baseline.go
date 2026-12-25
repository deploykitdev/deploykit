package deploykit

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"
)

type Baseline map[BaselineItem]BaselineWant

func NewBaseline(server *Server) Baseline {
	securityUpdates := BaselineOff
	if server.SecurityUpdates {
		securityUpdates = BaselineOn
	}
	return Baseline{
		BaselineDocker:          BaselineOn,
		BaselineSecurityUpdates: securityUpdates,
		BaselineTimeSync:        BaselineOn,
	}
}

type BaselineItem string

const (
	BaselineDocker          BaselineItem = "docker"
	BaselineSecurityUpdates BaselineItem = "security_updates"
	BaselineTimeSync        BaselineItem = "time_sync"
)

var baselineOrder = []BaselineItem{BaselineDocker, BaselineSecurityUpdates, BaselineTimeSync}

func (i BaselineItem) Valid() bool { return slices.Contains(baselineOrder, i) }

func (b Baseline) items() []BaselineItem {
	var known, unknown []BaselineItem
	for _, item := range baselineOrder {
		if _, ok := b[item]; ok {
			known = append(known, item)
		}
	}
	for item := range b {
		if !item.Valid() {
			unknown = append(unknown, item)
		}
	}
	slices.Sort(unknown)
	return append(known, unknown...)
}

type BaselineWant string

const (
	BaselineOn  BaselineWant = "on"
	BaselineOff BaselineWant = "off"
)

func (w BaselineWant) Valid() bool { return w == BaselineOn || w == BaselineOff }

type BaselineReport struct {
	Item  BaselineItem  `json:"item"`
	Want  BaselineWant  `json:"want"`
	State BaselineState `json:"state"`
	Since time.Time     `json:"since"`

	Problem       BaselineProblem `json:"problem,omitempty"`
	Output        string          `json:"output,omitempty"`
	NextAttemptAt time.Time       `json:"nextAttemptAt,omitzero"`
}

type BaselineState string

const (
	BaselineOK          BaselineState = "ok"
	BaselineFixing      BaselineState = "fixing"
	BaselineWaiting     BaselineState = "waiting"
	BaselineFailed      BaselineState = "failed"
	BaselineNotNeeded   BaselineState = "not_needed"
	BaselineUnsupported BaselineState = "unsupported"

	BaselineWrong BaselineState = "wrong"
)

func (s BaselineState) Valid() bool {
	switch s {
	case BaselineOK, BaselineFixing, BaselineWaiting, BaselineFailed, BaselineNotNeeded, BaselineUnsupported:
		return true
	}
	return false
}

type BaselineProblem string

const (
	BaselineInstallFailed BaselineProblem = "install_failed"
	BaselineStartFailed   BaselineProblem = "start_failed"
	BaselineNoSpace       BaselineProblem = "no_space"
	BaselineConfigFailed  BaselineProblem = "config_failed"
	BaselineCheckFailed   BaselineProblem = "check_failed"
	BaselineInterrupted   BaselineProblem = "interrupted"
)

func (p BaselineProblem) Message() Text {
	switch p {
	case BaselineInstallFailed:
		return "The server couldn't install it."
	case BaselineStartFailed:
		return "It is installed, but the server couldn't start it."
	case BaselineNoSpace:
		return "The server's disk is full."
	case BaselineConfigFailed:
		return "The server doesn't follow the setting deploykit wrote."
	case BaselineCheckFailed:
		return "The server couldn't check it."
	case BaselineInterrupted:
		return "The server stopped before it was done."
	}
	return "The server couldn't put it right."
}

const firstBaselineExitCode = 10

var baselineExitCodes = []BaselineProblem{BaselineInstallFailed, BaselineStartFailed, BaselineNoSpace, BaselineConfigFailed}

type BaselineFixError struct {
	Problem BaselineProblem
	Err     error
}

func (e *BaselineFixError) Error() string { return fmt.Sprintf("%s: %v", e.Problem, e.Err) }

func (e *BaselineFixError) Unwrap() error { return e.Err }

func BaselineExitCode(err error) (code int, ok bool) {
	var failed *BaselineFixError
	if !errors.As(err, &failed) {
		return 0, false
	}
	i := slices.Index(baselineExitCodes, failed.Problem)
	return firstBaselineExitCode + i, i >= 0
}

func baselineProblemOf(exitCode int) BaselineProblem {
	if i := exitCode - firstBaselineExitCode; i >= 0 && i < len(baselineExitCodes) {
		return baselineExitCodes[i]
	}
	return BaselineInstallFailed
}

type BaselineChecker interface {
	CheckBaseline(ctx context.Context, item BaselineItem, want BaselineWant) (BaselineState, error)
}

type BaselineRunner interface {
	ApplyBaseline(baseline Baseline) error

	WatchBaseline(ctx context.Context, report func([]*BaselineReport) error) error

	IsFixing() bool
}

type BaselineStore interface {
	LoadBaseline() (*BaselineRecord, error)

	SaveBaseline(record *BaselineRecord) error
}

type BaselineRecord struct {
	Baseline Baseline                         `json:"baseline"`
	Reports  map[BaselineItem]*BaselineReport `json:"reports,omitempty"`
	Failures map[BaselineItem]int             `json:"failures,omitempty"`
	Fix      *BaselineFix                     `json:"fix,omitempty"`
}

type BaselineFix struct {
	JobID JobID        `json:"jobId"`
	Item  BaselineItem `json:"item"`
	Want  BaselineWant `json:"want"`
}
