package inmem

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/deploykitdev/deploykit"
)

func TestRateLimiter_MaxKeys(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	l := NewRateLimiter()
	l.Now = func() time.Time { return now }
	l.MaxKeys = 100
	ctx := context.Background()
	limit := deploykit.Limit{Burst: 1, Every: time.Minute}
	busy := deploykit.Limit{Burst: 1, Every: time.Hour}

	l.Allow(ctx, "busy", busy)
	for i := range 1000 {
		now = now.Add(time.Millisecond)
		l.Allow(ctx, fmt.Sprint(i), limit)
		if n := len(l.full); n > 100 {
			t.Fatalf("after %d keys: remembered %d, want at most 100", i+1, n)
		}
	}
	if ok, _, _ := l.Allow(ctx, "busy", busy); ok {
		t.Fatal("exhausted key allowed again after a flood of new keys")
	}
}

func TestRateLimiter_SweepsRefilledKeys(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	l := NewRateLimiter()
	l.Now = func() time.Time { return now }
	ctx := context.Background()
	limit := deploykit.Limit{Burst: 1, Every: time.Second}
	for i := range 50 {
		l.Allow(ctx, fmt.Sprint(i), limit)
	}

	now = now.Add(sweepEvery)
	l.Allow(ctx, "trigger", limit)
	if n := len(l.full); n != 1 {
		t.Fatalf("remembered %d keys after the sweep, want only the new one", n)
	}
}

func TestRateLimiter_HashesLongKeys(t *testing.T) {
	t.Parallel()

	l := NewRateLimiter()
	l.Allow(context.Background(), strings.Repeat("a", 1<<20), deploykit.Limit{Burst: 1, Every: time.Minute})
	for key := range l.full {
		if len(key) > maxKeyLen {
			t.Fatalf("stored a %d-byte key, want at most %d", len(key), maxKeyLen)
		}
	}
}
