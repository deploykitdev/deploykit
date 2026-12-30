package deploykit_test

import (
	"strings"
	"testing"

	"github.com/deploykitdev/deploykit"
)

func TestServer_Validate(t *testing.T) {
	t.Parallel()

	connID, err := deploykit.ParseID[deploykit.Connection]("conn_01m9v8b92xe71atb8rm422yxhq")
	if err != nil {
		t.Fatal(err)
	}
	valid := func() *deploykit.Server {
		return &deploykit.Server{
			ConnectionID: connID,
			Name:         "web-1",
			Region:       "fsn1",
			Size:         "cx22",
			Status:       deploykit.ServerCreating,
		}
	}
	if err := valid().Validate(); err != nil {
		t.Fatal(err)
	}

	for _, tt := range []struct {
		name  string
		edit  func(s *deploykit.Server)
		field string
	}{
		{"NoName", func(s *deploykit.Server) { s.Name = "" }, "name"},
		{"UpperCase", func(s *deploykit.Server) { s.Name = "Web-1" }, "name"},
		{"LeadingHyphen", func(s *deploykit.Server) { s.Name = "-web" }, "name"},
		{"TrailingHyphen", func(s *deploykit.Server) { s.Name = "web-" }, "name"},
		{"Underscore", func(s *deploykit.Server) { s.Name = "web_1" }, "name"},
		{"Dot", func(s *deploykit.Server) { s.Name = "web.1" }, "name"},
		{"TooLong", func(s *deploykit.Server) { s.Name = strings.Repeat("a", deploykit.MaxServerNameLen+1) }, "name"},
		{"NoRegion", func(s *deploykit.Server) { s.Region = "" }, "region"},
		{"NoSize", func(s *deploykit.Server) { s.Size = "" }, "size"},
		{"BadStatus", func(s *deploykit.Server) { s.Status = "lost" }, "status"},
		{"NegativeSSHPort", func(s *deploykit.Server) { s.SSHPort = -1 }, "sshPort"},
		{"ListenPortTooHigh", func(s *deploykit.Server) { s.ListenPort = 65536 }, "listenPort"},
		{"BadVia", func(s *deploykit.Server) { s.Via = "pigeon" }, "via"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := valid()
			tt.edit(s)
			fields := deploykit.ErrorFields(s.Validate())
			if len(fields) == 0 || fields[0].Field != tt.field {
				t.Fatalf("fields=%v, want one on %s", fields, tt.field)
			}
		})
	}

	t.Run("Brought", func(t *testing.T) {
		s := &deploykit.Server{Name: "pi", Status: deploykit.ServerRunning, SSHPort: 22, ListenPort: 65535, Via: deploykit.CarrierSSH}
		if err := s.Validate(); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("LongestName", func(t *testing.T) {
		s := valid()
		s.Name = strings.Repeat("a", deploykit.MaxServerNameLen)
		if err := s.Validate(); err != nil {
			t.Fatal(err)
		}
	})
}

func TestCanChangeServersAndConnections(t *testing.T) {
	t.Parallel()
	for role, want := range map[deploykit.Role]bool{
		deploykit.RoleOwner:  true,
		deploykit.RoleAdmin:  true,
		deploykit.RoleMember: false,
		"":                   false,
	} {
		actor := &deploykit.Member{Role: role}
		if got := deploykit.CanChangeServers(actor); got != want {
			t.Errorf("CanChangeServers(%q)=%v, want %v", role, got, want)
		}
		if got := deploykit.CanChangeConnections(actor); got != want {
			t.Errorf("CanChangeConnections(%q)=%v, want %v", role, got, want)
		}
	}
}

func TestServerStatus_Valid(t *testing.T) {
	t.Parallel()
	for _, s := range []deploykit.ServerStatus{deploykit.ServerCreating, deploykit.ServerStarting, deploykit.ServerRunning, deploykit.ServerReady, deploykit.ServerFailed, deploykit.ServerDeleting} {
		if !s.Valid() {
			t.Errorf("%q not valid", s)
		}
	}
	if deploykit.ServerReady.InProgress() {
		t.Error("ServerReady is in progress: the provisioning worker would keep moving it")
	}
}

func TestCarrier_Valid(t *testing.T) {
	t.Parallel()
	for c, want := range map[deploykit.Carrier]bool{
		deploykit.CarrierDirect: true,
		deploykit.CarrierSSH:    true,
		deploykit.CarrierListen: true,
		"":                      false,
		"relay":                 false,
	} {
		if got := c.Valid(); got != want {
			t.Errorf("%q.Valid()=%v, want %v", c, got, want)
		}
	}
}
