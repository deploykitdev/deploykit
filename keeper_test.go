package deploykit_test

import (
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/deploykitdev/deploykit"
)

func TestKeepers_TellWhoWatchesOfEveryLaterChange(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		watchAndChange func(t *testing.T, tell func(string))
		want           []string
	}{
		"Baseline": {func(t *testing.T, tell func(string)) {
			f := newBaselineFixture(t)
			go f.keeper.WatchBaseline(t.Context(), func(reports []*deploykit.BaselineReport) error {
				for _, r := range reports {
					tell(string(r.State))
				}
				return nil
			})
			f.apply(deploykit.Baseline{deploykit.BaselineDocker: deploykit.BaselineOn})
		}, []string{"fixing", "ok"}},
		"Network": {func(t *testing.T, tell func(string)) {
			f := newNetworkFixture(t)
			f.apply(f.peer(2, publicB))
			go f.keeper.WatchNetwork(t.Context(), func(r *deploykit.NetworkReport) error {
				tell(string(r.Peers[0].State))
				return nil
			})
			synctest.Wait()
			f.answer(publicB)
		}, []string{"connecting", "connected"}},
		"Proxy": {func(t *testing.T, tell func(string)) {
			f := newProxyFixture(t)
			go f.keeper.WatchProxy(t.Context(), func(r *deploykit.ProxyReport) error {
				tell(hostsOf(r.Serving))
				return nil
			})
			f.apply(proxyRoute("a.test", 1))
			f.apply(proxyRoute("b.test", 2))
		}, []string{"a.test", "b.test"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				var told []string
				tt.watchAndChange(t, func(state string) { told = append(told, state) })
				time.Sleep(time.Hour)
				synctest.Wait()
				if !slices.Equal(told, tt.want) {
					t.Errorf("told %q, want %q", told, tt.want)
				}
			})
		})
	}
}
