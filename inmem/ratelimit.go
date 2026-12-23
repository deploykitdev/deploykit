// Package inmem implements domain services in process memory, for state
// that is fine to lose on restart and that one process can own.
package inmem

import (
	"context"
	"crypto/sha256"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/deploykitdev/deploykit"
)

var _ deploykit.RateLimiter = (*RateLimiter)(nil)

// RateLimiter limits events per key with the generic cell rate algorithm
// (GCRA): a token bucket that stores, per key, only the time at which its
// bucket will be full again. A key whose bucket is full is forgotten, so
// memory holds only keys in active use.
//
// Memory is bounded whatever callers pass: a key longer than maxKeyLen is
// stored as its SHA-256, and at most MaxKeys keys are kept.
type RateLimiter struct {
	mu        sync.Mutex
	full      map[string]time.Time // when each key's bucket is full again
	lastSweep time.Time

	// Now returns the current time. Defaults to time.Now; tests replace it.
	Now func() time.Time

	// MaxKeys bounds how many keys are remembered, so someone rotating
	// through addresses can't grow the map without limit. Past it, the
	// keys nearest to refilling are forgotten first, so a flood of new
	// keys resets the least-used limits, not the exhausted ones.
	// Defaults to 100,000, as does 0.
	MaxKeys int
}

func NewRateLimiter() *RateLimiter {
	return &RateLimiter{
		full:    make(map[string]time.Time),
		Now:     time.Now,
		MaxKeys: 100_000,
	}
}

const sweepEvery = time.Minute

const maxKeyLen = 64

func storedKey(key string) string {
	if len(key) <= maxKeyLen {
		return key
	}
	sum := sha256.Sum256([]byte(key))
	return string(sum[:])
}

func (l *RateLimiter) Allow(ctx context.Context, key string, limit deploykit.Limit) (bool, time.Duration, error) {
	if limit.Burst < 1 || limit.Every <= 0 {
		return false, 0, fmt.Errorf("invalid rate limit: burst=%d every=%v", limit.Burst, limit.Every)
	}
	key = storedKey(key)
	now := l.Now()
	l.mu.Lock()
	defer l.mu.Unlock()

	if now.Sub(l.lastSweep) >= sweepEvery || len(l.full) >= l.maxKeys() {
		l.sweep(now)
	}

	full := l.full[key]
	if full.Before(now) {
		full = now
	}
	tolerance := time.Duration(limit.Burst-1) * limit.Every
	if wait := full.Sub(now) - tolerance; wait > 0 {
		return false, wait, nil
	}
	l.full[key] = full.Add(limit.Every)
	return true, 0, nil
}

func (l *RateLimiter) Reset(ctx context.Context, key string) error {
	key = storedKey(key)
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.full, key)
	return nil
}

func (l *RateLimiter) maxKeys() int {
	if l.MaxKeys <= 0 {
		return 100_000
	}
	return l.MaxKeys
}

// sweep forgets keys whose bucket is full again, then, if the map is
// still at MaxKeys, the keys nearest to refilling down to 90% of it, so a
// flood of new keys sweeps once per many keys rather than on each.
func (l *RateLimiter) sweep(now time.Time) {
	l.lastSweep = now
	for key, full := range l.full {
		if !full.After(now) {
			delete(l.full, key)
		}
	}
	maxKeys := l.maxKeys()
	if len(l.full) < maxKeys {
		return
	}
	type entry struct {
		key  string
		full time.Time
	}
	entries := make([]entry, 0, len(l.full))
	for key, full := range l.full {
		entries = append(entries, entry{key, full})
	}
	slices.SortFunc(entries, func(a, b entry) int { return a.full.Compare(b.full) })
	for _, e := range entries[:len(entries)-maxKeys*9/10] {
		delete(l.full, e.key)
	}
}
