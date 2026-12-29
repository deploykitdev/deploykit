package docker_test

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/linux"
)

const answersOnceReleased = `mkdir -p /www/cgi-bin
cat >/www/cgi-bin/version <<'end'
#!/bin/sh
printf 'Content-Type: text/plain\r\n\r\n%s' "$VERSION"
end
cat >/www/cgi-bin/parked <<'end'
#!/bin/sh
touch /tmp/parked
while [ ! -e /tmp/release ]; do sleep 0.1; done
printf 'Content-Type: text/plain\r\n\r\n%s' "$VERSION"
end
chmod +x /www/cgi-bin/*
exec httpd -f -p 8080 -h /www`

func TestProxy_ADeploymentLosesNoRequest(t *testing.T) {
	t.Parallel()
	f := newProxyFixture(t)
	app := newAppInHeldSlot(t, f.engine, "")
	web := app.Container("web")
	web.Command = []string{"sh", "-c", answersOnceReleased}
	web.Environment = []deploykit.TemplateEnv{{Name: "VERSION", Value: new("v1")}}
	web.HealthCheck = &deploykit.TemplateHealthCheck{Test: []string{"CMD", "wget", "-qO-", "http://127.0.0.1:8080/cgi-bin/version"}, Interval: time.Second}
	app.Domains = []deploykit.DomainSpec{{Host: "app.test", Container: "web", Port: 8080}}

	r := deploykit.NewReconciler(f.engine, linux.NewAppRecordStore(t.TempDir()), linux.NewAppSpecStore(t.TempDir()))
	r.Proxy, r.DrainTime, r.LeaveTimeout = f.keeper, time.Hour, time.Hour
	if err := r.Open(); err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	apply := func(app *deploykit.AppSpec) {
		t.Helper()
		if err := r.Apply(t.Context(), &deploykit.ServerSpec{Apps: []*deploykit.AppSpec{app}}); err != nil {
			t.Fatal(err)
		}
	}
	version := func() string {
		answer, status, err := f.getPath("app.test", "/cgi-bin/version")
		return strings.TrimSpace(fmt.Sprint(answer, " ", status, " ", err))
	}
	apply(app)
	waitFor(t, "the first version", func() bool { return version() == "v1 200 <nil>" })

	parked := make(chan string, 1)
	go func() {
		answer, status, err := f.getPath("app.test", "/cgi-bin/parked")
		parked <- fmt.Sprint(answer, " ", status, " ", err)
	}()
	old := mustDocker(t, "ps", "-q", "--filter", "label=deploykit.dev/app="+app.AppID.String())
	waitFor(t, "a request on its way", func() bool { return dockerSucceeds("exec", old, "test", "-e", "/tmp/parked") })

	next := *app
	next.DeploymentID = newID[deploykit.Deployment]()
	next.Containers = append([]deploykit.TemplateContainer(nil), app.Containers...)
	next.Container("web").Environment = []deploykit.TemplateEnv{{Name: "VERSION", Value: new("v2")}}
	apply(&next)
	waitFor(t, "the second version", func() bool {
		got := version()
		if got != "v1 200 <nil>" && got != "v2 200 <nil>" {
			t.Fatalf("a request was lost: %s", got)
		}
		return got == "v2 200 <nil>"
	})
	mustDocker(t, "exec", old, "touch", "/tmp/release")
	if got := <-parked; got != "v1 200 <nil>" {
		t.Errorf("the request on its way got %q", got)
	}

	stopped := next
	stopped.Want = deploykit.WantStopped
	apply(&stopped)
	waitFor(t, "the end of the app", func() bool { return version() != "v2 200 <nil>" })
	if _, status, err := f.getPath("app.test", "/"); err != nil || status < 500 {
		t.Errorf("a stopped app answers %d, err=%v", status, err)
	}
}

func (f *proxyFixture) getPath(host, path string) (answer string, status int, err error) {
	req, err := http.NewRequestWithContext(f.t.Context(), http.MethodGet, "http://"+f.address()+path, nil)
	if err != nil {
		return "", 0, err
	}
	req.Host = host
	res, err := oneConnectionPerRequest.Do(req)
	if err != nil {
		return "", 0, err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	return string(b), res.StatusCode, err
}
