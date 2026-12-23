package main

import (
	"errors"
	"path/filepath"
	"regexp"
	"testing"
	"time"
)

func TestAgentBuilder(t *testing.T) {
	t.Parallel()

	code, now := "a", time.Date(2026, 12, 22, 9, 5, 7, 0, time.UTC)
	var broken error
	b := &agentBuilder{
		record: filepath.Join(t.TempDir(), "agent-version"),
		now:    func() time.Time { return now },
		build:  func(version string) (string, error) { return "sum-of-" + code + "-" + version, broken },
	}
	want := func(step, version string) {
		t.Helper()
		if got, err := b.Build(); err != nil || got != version {
			t.Fatalf("%s: %q, %v; want %q", step, got, err, version)
		}
	}
	want("first", "0.20261222.90507")

	now = now.Add(time.Hour)
	want("unchanged", "0.20261222.90507")

	code = "b"
	want("changed", "0.20261222.100507")

	now, broken = now.Add(time.Hour), errors.New("syntax error")
	if _, err := b.Build(); !errors.Is(err, broken) {
		t.Fatalf("a failed build: %v, want its error", err)
	}
	broken = nil
	want("built again as it was", "0.20261222.100507")
}

func TestRisingVersion_IsARelease(t *testing.T) {
	t.Parallel()
	release := regexp.MustCompile(`^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)$`)
	for _, at := range []time.Time{time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 22, 0, 0, 9, 0, time.UTC)} {
		if v := risingVersion(at); !release.MatchString(v) {
			t.Errorf("%q isn't a version the dashboard compares", v)
		}
	}
}
