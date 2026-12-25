package deploykit_test

import (
	"net/netip"
	"strings"
	"testing"

	"github.com/deploykitdev/deploykit"
)

func TestApp_Validate(t *testing.T) {
	t.Parallel()

	const web, admin, ssh = 0, 1, 0
	valid := func() *deploykit.App {
		return &deploykit.App{
			ServerID: deploykit.ServerID{1},
			Name:     "Gitea, client A",
			Domains:  []deploykit.AppDomain{{Name: "web", Host: "git.example.com"}, {Name: "admin", Host: "192.168.1.20", HostPort: 3001}},
			Ports:    []deploykit.AppPort{{Name: "ssh", Protocol: deploykit.ProtocolTCP, HostPort: 2222}},
			Want:     deploykit.WantRunning,
		}
	}

	for _, tt := range []struct {
		name string
		edit func(a *deploykit.App)
	}{
		{"Valid", func(a *deploykit.App) {}},
		{"LongestName", func(a *deploykit.App) { a.Name = strings.Repeat("é", deploykit.MaxAppNameLen) }},
		{"LongestLabel", func(a *deploykit.App) { a.Domains[web].Host = strings.Repeat("a", 63) + ".example.com" }},
		{"IPv6OnAPort", func(a *deploykit.App) { a.Domains[admin].Host = "fd00::1" }},
		{"HostnameOnAPort", func(a *deploykit.App) { a.Domains[admin].Host = "nas.tail1234.ts.net" }},
		{"OneHostOnTwoPorts", func(a *deploykit.App) {
			a.Domains[web] = deploykit.AppDomain{Name: "web", Host: "192.168.1.20", HostPort: 3000}
		}},
		{"OnePortForTCPAndUDP", func(a *deploykit.App) {
			a.Ports[ssh] = deploykit.AppPort{Name: "media", Protocol: deploykit.ProtocolUDP, HostPort: 3001}
		}},
		{"NoAddresses", func(a *deploykit.App) { a.Domains, a.Ports = nil, nil }},
		{"RemovedWithItsData", func(a *deploykit.App) { a.Want, a.DeleteVolumes = deploykit.WantRemoved, true }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			a := valid()
			tt.edit(a)
			if err := a.Validate(); err != nil {
				t.Fatalf("%v: %v", err, deploykit.ErrorFields(err))
			}
		})
	}

	for _, tt := range []struct {
		name  string
		edit  func(a *deploykit.App)
		field string
	}{
		{"NoName", func(a *deploykit.App) { a.Name = "" }, "name"},
		{"NameTooLong", func(a *deploykit.App) { a.Name = strings.Repeat("a", deploykit.MaxAppNameLen+1) }, "name"},
		{"NoServer", func(a *deploykit.App) { a.ServerID = deploykit.ServerID{} }, "serverId"},
		{"NoWant", func(a *deploykit.App) { a.Want = "" }, "want"},
		{"DeleteDataOfARunningApp", func(a *deploykit.App) { a.DeleteVolumes = true }, "deleteVolumes"},

		{"NoHost", func(a *deploykit.App) { a.Domains[web].Host = "" }, "domains.web.host"},
		{"NoHostOnAPort", func(a *deploykit.App) { a.Domains[admin].Host = "" }, "domains.admin.host"},
		{"URL", func(a *deploykit.App) { a.Domains[web].Host = "https://git.example.com" }, "domains.web.host"},
		{"Path", func(a *deploykit.App) { a.Domains[web].Host = "example.com/git" }, "domains.web.host"},
		{"HostWithPort", func(a *deploykit.App) { a.Domains[admin].Host = "192.168.1.20:3001" }, "domains.admin.host"},
		{"UpperCaseHost", func(a *deploykit.App) { a.Domains[web].Host = "Git.example.com" }, "domains.web.host"},
		{"EmptyLabel", func(a *deploykit.App) { a.Domains[web].Host = "git..example.com" }, "domains.web.host"},
		{"LabelTooLong", func(a *deploykit.App) { a.Domains[web].Host = strings.Repeat("a", 64) + ".example.com" }, "domains.web.host"},
		{"HostTooLong", func(a *deploykit.App) { a.Domains[web].Host = strings.Repeat("a.", 126) + "com" }, "domains.web.host"},
		{"IPv4ThroughProxy", func(a *deploykit.App) { a.Domains[web].Host = "192.168.1.20" }, "domains.web.host"},
		{"IPv6ThroughProxy", func(a *deploykit.App) { a.Domains[web].Host = "fd00::1" }, "domains.web.host"},
		{"NotAnIPv4", func(a *deploykit.App) { a.Domains[admin].Host = "192.168.1.999" }, "domains.admin.host"},
		{"IPv6WithZone", func(a *deploykit.App) { a.Domains[admin].Host = "fe80::1%eth0" }, "domains.admin.host"},
		{"DomainPortTooHigh", func(a *deploykit.App) { a.Domains[admin].HostPort = 65536 }, "domains.admin.hostPort"},
		{"NegativeDomainPort", func(a *deploykit.App) { a.Domains[admin].HostPort = -1 }, "domains.admin.hostPort"},
		{"SameDomainTwice", func(a *deploykit.App) {
			a.Domains[admin] = deploykit.AppDomain{Name: "admin", Host: "git.example.com"}
		}, "domains.admin.host"},

		{"NoPort", func(a *deploykit.App) { a.Ports[ssh].HostPort = 0 }, "ports.ssh.hostPort"},
		{"PortTooHigh", func(a *deploykit.App) { a.Ports[ssh].HostPort = 65536 }, "ports.ssh.hostPort"},
		{"NoProtocol", func(a *deploykit.App) { a.Ports[ssh].Protocol = "" }, "ports.ssh.protocol"},
		{"PortADomainUses", func(a *deploykit.App) { a.Ports[ssh].HostPort = 3001 }, "ports.ssh.hostPort"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			a := valid()
			tt.edit(a)
			fields := deploykit.ErrorFields(a.Validate())
			if len(fields) != 1 || fields[0].Field != tt.field {
				t.Fatalf("fields=%v, want one on %s", fields, tt.field)
			}
		})
	}
}

func TestAppDomain_URL(t *testing.T) {
	t.Parallel()
	for want, d := range map[string]deploykit.AppDomain{
		"https://git.example.com":  {Host: "git.example.com"},
		"http://192.168.1.20:3001": {Host: "192.168.1.20", HostPort: 3001},
		"http://[fd00::1]:3001":    {Host: "fd00::1", HostPort: 3001},
	} {
		if got := d.URL(); got != want {
			t.Errorf("%+v: URL=%s, want %s", d, got, want)
		}
	}
}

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

	if got, want := hash("web"), "9324b7dceccb3dd0"; got != want {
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

func TestCanRemoveApp(t *testing.T) {
	t.Parallel()
	for role, want := range map[deploykit.Role]bool{
		deploykit.RoleOwner:  true,
		deploykit.RoleAdmin:  true,
		deploykit.RoleMember: false,
		"":                   false,
	} {
		if got := deploykit.CanRemoveApp(&deploykit.Member{Role: role}); got != want {
			t.Errorf("role %q: %v, want %v", role, got, want)
		}
	}
}
