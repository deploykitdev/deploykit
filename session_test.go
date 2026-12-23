package deploykit_test

import (
	"testing"
	"time"

	"github.com/deploykitdev/deploykit"
)

func TestSession_NeedsTouch(t *testing.T) {
	t.Parallel()

	activeAt := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	for _, tt := range []struct {
		name string
		now  time.Time
		want bool
	}{
		{"JustUsed", activeAt, false},
		{"JustUnder", activeAt.Add(deploykit.SessionActiveInterval - time.Millisecond), false},
		{"At", activeAt.Add(deploykit.SessionActiveInterval), true},
		{"Over", activeAt.Add(deploykit.SessionLifetime), true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			session := &deploykit.Session{ActiveAt: activeAt}
			if got := session.NeedsTouch(tt.now); got != tt.want {
				t.Fatalf("NeedsTouch=%t, want %t", got, tt.want)
			}
		})
	}
}

func TestSession_Confirmed(t *testing.T) {
	t.Parallel()

	confirmedAt := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	for _, tt := range []struct {
		name        string
		confirmedAt time.Time
		now         time.Time
		want        bool
	}{
		{"Just", confirmedAt, confirmedAt, true},
		{"JustUnder", confirmedAt, confirmedAt.Add(deploykit.SessionConfirmLifetime - time.Millisecond), true},
		{"At", confirmedAt, confirmedAt.Add(deploykit.SessionConfirmLifetime), false},
		{"Never", time.Time{}, confirmedAt, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			session := &deploykit.Session{ConfirmedAt: tt.confirmedAt}
			if got := session.Confirmed(tt.now); got != tt.want {
				t.Fatalf("Confirmed=%t, want %t", got, tt.want)
			}
		})
	}
}
