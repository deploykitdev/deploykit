package deploykit_test

import (
	"net/netip"
	"testing"

	"github.com/deploykitdev/deploykit"
)

func TestAppSpec_ContainerHash(t *testing.T) {
	t.Parallel()
	app := newShop()
	app.AppID, app.DeploymentID = deploykit.AppID{1}, deploykit.DeploymentID{1}
	app.Ports = []deploykit.PortSpec{{Container: "web", Port: 80, Protocol: deploykit.ProtocolTCP, HostIP: netip.MustParseAddr("127.0.0.1"), HostPort: 8080}}
	full := app.Container("web")
	full.Entrypoint, full.Command = []string{"/shop"}, []string{"serve"}
	full.Environment = []deploykit.TemplateEnv{{Name: "PRICE", Value: new("5")}}
	full.HealthCheck = &deploykit.TemplateHealthCheck{Test: []string{"CMD", "true"}, Interval: 1, Timeout: 2, StartPeriod: 3, Retries: 4}
	full.MemoryLimit, full.ShmSize = 1, 2
	hash := func(name string) string { return app.ContainerHash(app.Container(name)) }

	if got, want := hash("web"), "1bc52b56f46696dc"; got != want {
		t.Errorf("web's hash=%s, want %s: every server would restart its containers on an agent upgrade", got, want)
	}
	web, migrate := hash("web"), hash("migrate")

	app.Container("web").About = "The shop"
	app.Container("web").DependsOn = nil
	app.DeploymentID = deploykit.DeploymentID{2}
	if hash("web") != web {
		t.Error("web restarts for a change that isn't in its container")
	}
	if hash("migrate") == migrate {
		t.Error("migrate doesn't run again on the next deployment")
	}
	app.Files[0].Content = []byte("other")
	if hash("web") == web {
		t.Error("web keeps running with an old file")
	}
}
