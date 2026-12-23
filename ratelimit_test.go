package deploykit_test

import (
	"testing"
	"time"

	"github.com/deploykitdev/deploykit"
)

func TestTooManyRequests(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		retryAfter time.Duration
		want       string
		wantRetry  time.Duration
	}{
		{0, "Too many attempts. Try again in 1 second.", time.Second},
		{300 * time.Millisecond, "Too many attempts. Try again in 1 second.", time.Second},
		{time.Second, "Too many attempts. Try again in 1 second.", time.Second},
		{1001 * time.Millisecond, "Too many attempts. Try again in 2 seconds.", 2 * time.Second},
		{time.Minute, "Too many attempts. Try again in 60 seconds.", time.Minute},
	} {
		err := deploykit.TooManyRequests(tt.retryAfter)
		if err.Code != deploykit.ETOOMANYREQUESTS || err.Message() != tt.want || err.RetryAfter != tt.wantRetry {
			t.Errorf("TooManyRequests(%v)=%q %q %v, want %q %v", tt.retryAfter, err.Code, err.Message(), err.RetryAfter, tt.want, tt.wantRetry)
		}
		if got, want := err.Params["seconds"], int(tt.wantRetry/time.Second); got != want {
			t.Errorf("TooManyRequests(%v) seconds=%v, want %d", tt.retryAfter, got, want)
		}
	}
}
