package deploykit

import (
	"context"
	"math"
	"time"
)

// Limit is a rate limit: Burst events at once, then one every Every.
type Limit struct {
	Burst int
	Every time.Duration
}

// One limiter serves
// every use; each use prefixes its keys, such as "login:", so they don't
// mix, and always passes the same Limit for the same key.
type RateLimiter interface {
	// Allow records an event for key if limit allows it. Otherwise it
	// returns false and how long until the next event would be allowed.
	// A Limit with Burst or Every below 1 is an error.
	Allow(ctx context.Context, key string, limit Limit) (ok bool, retryAfter time.Duration, err error)

	// Reset forgets key's events, as if it had never been seen.
	Reset(ctx context.Context, key string) error
}

func TooManyRequests(retryAfter time.Duration) *Error {
	seconds := max(1, int(math.Ceil(retryAfter.Seconds())))
	e := Errorf(ETOOMANYREQUESTS, "Too many attempts. Try again in {seconds, plural, one {# second} other {# seconds}}.", Params{"seconds": seconds})
	e.RetryAfter = time.Duration(seconds) * time.Second
	return e
}
