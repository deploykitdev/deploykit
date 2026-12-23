package deploykit_test

import (
	"testing"

	"github.com/deploykitdev/deploykit"
)

func TestJobState(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		state       deploykit.JobState
		valid, done bool
	}{
		{deploykit.JobRunning, true, false},
		{deploykit.JobSucceeded, true, true},
		{deploykit.JobFailed, true, true},
		{deploykit.JobCancelled, true, true},
		{deploykit.JobLost, true, true},
		{"", false, false},
		{"paused", false, false},
	} {
		if got := tt.state.Valid(); got != tt.valid {
			t.Errorf("%q.Valid()=%v, want %v", tt.state, got, tt.valid)
		}
		if got := tt.state.Done(); got != tt.done {
			t.Errorf("%q.Done()=%v, want %v", tt.state, got, tt.done)
		}
	}
}
