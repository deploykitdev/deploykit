package inmem_test

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/inmem"
)

func newRateLimiter() (*inmem.RateLimiter, *time.Time) {
	now := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	l := inmem.NewRateLimiter()
	l.Now = func() time.Time { return now }
	return l, &now
}

func TestRateLimiter_Allow(t *testing.T) {
	t.Parallel()

	t.Run("BurstThenRate", func(t *testing.T) {
		l, now := newRateLimiter()
		ctx := context.Background()
		limit := deploykit.Limit{Burst: 10, Every: 6 * time.Second}

		for i := range 10 {
			if ok, _, _ := l.Allow(ctx, "a", limit); !ok {
				t.Fatalf("event %d of the burst refused", i+1)
			}
		}
		ok, retry, err := l.Allow(ctx, "a", limit)
		if err != nil {
			t.Fatal(err)
		}
		if ok || retry != 6*time.Second {
			t.Fatalf("after the burst: ok=%v retry=%v, want refused for 6s", ok, retry)
		}

		*now = now.Add(5 * time.Second)
		if ok, retry, _ := l.Allow(ctx, "a", limit); ok || retry != time.Second {
			t.Fatalf("5s later: ok=%v retry=%v, want refused for 1s", ok, retry)
		}
		*now = now.Add(time.Second)
		if ok, _, _ := l.Allow(ctx, "a", limit); !ok {
			t.Fatal("6s later: refused, want one more event allowed")
		}
		if ok, _, _ := l.Allow(ctx, "a", limit); ok {
			t.Fatal("allowed two events for one interval")
		}
	})

	t.Run("RefillsToBurst", func(t *testing.T) {
		l, now := newRateLimiter()
		ctx := context.Background()
		limit := deploykit.Limit{Burst: 5, Every: time.Minute}
		for range 5 {
			l.Allow(ctx, "a", limit)
		}
		*now = now.Add(time.Hour)
		for i := range 5 {
			if ok, _, _ := l.Allow(ctx, "a", limit); !ok {
				t.Fatalf("event %d after an hour refused", i+1)
			}
		}
		if ok, _, _ := l.Allow(ctx, "a", limit); ok {
			t.Fatal("allowed more than the burst after an hour")
		}
	})

	t.Run("KeysAreSeparate", func(t *testing.T) {
		l, _ := newRateLimiter()
		ctx := context.Background()
		limit := deploykit.Limit{Burst: 1, Every: time.Minute}
		if ok, _, _ := l.Allow(ctx, "a", limit); !ok {
			t.Fatal("a refused")
		}
		if ok, _, _ := l.Allow(ctx, "b", limit); !ok {
			t.Fatal("b refused after a's event")
		}
	})

	t.Run("LongKeys", func(t *testing.T) {
		l, _ := newRateLimiter()
		ctx := context.Background()
		limit := deploykit.Limit{Burst: 1, Every: time.Minute}
		a, b := strings.Repeat("a", 1<<20), strings.Repeat("a", 1<<20-1)+"b"
		l.Allow(ctx, a, limit)
		if ok, _, _ := l.Allow(ctx, a, limit); ok {
			t.Fatal("long key allowed twice")
		}
		if ok, _, _ := l.Allow(ctx, b, limit); !ok {
			t.Fatal("another long key refused")
		}
	})

	t.Run("ErrInvalidLimit", func(t *testing.T) {
		l, _ := newRateLimiter()
		for _, limit := range []deploykit.Limit{{}, {Burst: 0, Every: time.Second}, {Burst: 1}, {Burst: 1, Every: -time.Second}} {
			if ok, _, err := l.Allow(context.Background(), "a", limit); ok || err == nil {
				t.Errorf("Allow(%+v): ok=%v err=%v, want an error", limit, ok, err)
			}
		}
	})

	t.Run("Concurrent", func(t *testing.T) {
		l, _ := newRateLimiter()
		ctx := context.Background()
		limit := deploykit.Limit{Burst: 50, Every: time.Hour}
		var allowed atomic.Int32
		var wg sync.WaitGroup
		for range 10 {
			wg.Go(func() {
				for range 20 {
					if ok, _, _ := l.Allow(ctx, "a", limit); ok {
						allowed.Add(1)
					}
				}
			})
		}
		wg.Wait()
		if n := allowed.Load(); n != 50 {
			t.Fatalf("allowed %d of 200, want exactly the burst of 50", n)
		}
	})
}

func TestRateLimiter_Reset(t *testing.T) {
	t.Parallel()

	t.Run("OnlyItsKey", func(t *testing.T) {
		l, _ := newRateLimiter()
		ctx := context.Background()
		limit := deploykit.Limit{Burst: 1, Every: time.Hour}
		l.Allow(ctx, "a", limit)
		l.Allow(ctx, "b", limit)
		if err := l.Reset(ctx, "a"); err != nil {
			t.Fatal(err)
		}
		if ok, _, _ := l.Allow(ctx, "a", limit); !ok {
			t.Fatal("a refused after Reset")
		}
		if ok, _, _ := l.Allow(ctx, "b", limit); ok {
			t.Fatal("b allowed: Reset of a reset b too")
		}
	})

	t.Run("LongKey", func(t *testing.T) {
		l, _ := newRateLimiter()
		ctx := context.Background()
		limit := deploykit.Limit{Burst: 1, Every: time.Hour}
		long := strings.Repeat("a", 100)
		l.Allow(ctx, long, limit)
		if err := l.Reset(ctx, long); err != nil {
			t.Fatal(err)
		}
		if ok, _, _ := l.Allow(ctx, long, limit); !ok {
			t.Fatal("long key refused after Reset")
		}
	})
}
