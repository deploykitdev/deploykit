package docker

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/deploykitdev/deploykit"
)

const (
	projectFile  = "compose.yaml"
	databasesDir = "databases"

	databaseUser = "app"
	databaseName = "app"

	unusualPostgresPort = "6543"
	unusualMySQLPort    = "3399"
)

type project struct {
	Services map[string]service  `json:"services"`
	Volumes  map[string]struct{} `json:"volumes,omitempty"`
}

type service struct {
	Image       string                `json:"image"`
	Entrypoint  []string              `json:"entrypoint,omitzero"`
	Command     []string              `json:"command,omitzero"`
	Environment map[string]string     `json:"environment,omitempty"`
	Volumes     []mount               `json:"volumes,omitempty"`
	Ports       []string              `json:"ports,omitempty"`
	DependsOn   map[string]dependency `json:"depends_on,omitempty"`
	HealthCheck *healthCheck          `json:"healthcheck,omitempty"`
	Restart     string                `json:"restart"`
	ShmSize     int64                 `json:"shm_size,omitempty"`
	MemoryLimit int64                 `json:"mem_limit,omitempty"`
}

type mount struct {
	Type     string `json:"type"`
	Source   string `json:"source"`
	Target   string `json:"target"`
	ReadOnly bool   `json:"read_only,omitempty"`
}

type dependency struct {
	Condition string `json:"condition"`
}

type healthCheck struct {
	Test        []string `json:"test"`
	Interval    string   `json:"interval,omitempty"`
	Timeout     string   `json:"timeout,omitempty"`
	StartPeriod string   `json:"start_period,omitempty"`
	Retries     int      `json:"retries,omitempty"`
}

func (p *project) marshal() ([]byte, error) {
	b, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return nil, err
	}
	escaped := bytes.ReplaceAll(b, []byte("$"), []byte("$$"))
	return escaped, nil
}

func newProject(t *deploykit.Template, facts map[string]string) *project {
	p := &project{Services: map[string]service{}, Volumes: map[string]struct{}{}}
	for _, x := range t.Volumes {
		p.Volumes[x.Name] = struct{}{}
	}
	for _, c := range t.Containers {
		p.Services[c.Name] = newService(t, &c, facts)
	}
	for _, n := range t.Needs {
		host := databaseHost(n)
		p.Services[host] = newDatabase(n, facts)
		p.Volumes[host] = struct{}{}
	}
	return p
}

func newService(t *deploykit.Template, c *deploykit.TemplateContainer, facts map[string]string) service {
	s := service{
		Image:       c.Image,
		Entrypoint:  c.Entrypoint,
		Command:     c.Command,
		Environment: map[string]string{},
		DependsOn:   map[string]dependency{},
		Restart:     "unless-stopped",
		ShmSize:     c.ShmSize,
		MemoryLimit: c.MemoryLimit,
	}
	if c.RunOnce {
		s.Restart = "no"
	}
	for _, e := range c.Environment {
		s.Environment[e.Name] = *e.Value
	}
	for _, m := range c.Mounts {
		if m.Volume != "" {
			s.Volumes = append(s.Volumes, mount{Type: "volume", Source: m.Volume, Target: m.Path, ReadOnly: m.ReadOnly})
		} else {
			s.Volumes = append(s.Volumes, mount{Type: "bind", Source: "./" + m.File, Target: m.Path, ReadOnly: true})
		}
	}
	for _, d := range t.Domains {
		if d.Container == c.Name {
			s.Ports = append(s.Ports, publish(facts["domains."+d.Name+".port"], d.Port, deploykit.ProtocolTCP))
		}
	}
	for _, p := range t.Ports {
		if p.Container == c.Name {
			s.Ports = append(s.Ports, publish(facts["ports."+p.Name+".port"], p.Port, p.Protocol))
		}
	}
	for _, d := range c.DependsOn {
		s.DependsOn[d.Container] = dependency{Condition: condition(d.Condition)}
	}
	for _, n := range t.Needs {
		s.DependsOn[databaseHost(n)] = dependency{Condition: condition(deploykit.DependencyHealthy)}
	}
	if h := c.HealthCheck; h != nil {
		s.HealthCheck = &healthCheck{
			Test:        h.Test,
			Interval:    duration(h.Interval),
			Timeout:     duration(h.Timeout),
			StartPeriod: duration(h.StartPeriod),
			Retries:     h.Retries,
		}
	}
	return s
}

func publish(hostPort string, port int, protocol deploykit.Protocol) string {
	return fmt.Sprintf("127.0.0.1:%s:%d/%s", hostPort, port, protocol)
}

func condition(c deploykit.DependencyCondition) string {
	switch c {
	case deploykit.DependencyHealthy:
		return "service_healthy"
	case deploykit.DependencyCompleted:
		return "service_completed_successfully"
	}
	return "service_started"
}

func duration(d time.Duration) string {
	if d == 0 {
		return ""
	}
	return d.String()
}

func databaseHost(n deploykit.TemplateNeed) string {
	return deploykit.ReservedContainerPrefix + n.Name
}

func databasePort(n deploykit.TemplateNeed) string {
	if n.Engine == deploykit.EnginePostgres {
		return unusualPostgresPort
	}
	return unusualMySQLPort
}

func newDatabase(n deploykit.TemplateNeed, facts map[string]string) service {
	host, port := databaseHost(n), databasePort(n)
	password := facts["needs."+n.Name+".password"]
	admin := rand.Text()
	s := service{Restart: "unless-stopped", HealthCheck: &healthCheck{Interval: "2s", Retries: 90}}

	if n.Engine == deploykit.EnginePostgres {
		s.Image = "postgres:" + n.Version + "-alpine"
		if slices.Contains(n.Extensions, "vector") {
			major, _, _ := strings.Cut(n.Version, ".")
			s.Image = "pgvector/pgvector:pg" + major
		}
		if slices.Contains(n.Extensions, "pg_stat_statements") {
			s.Command = []string{"postgres", "-c", "shared_preload_libraries=pg_stat_statements"}
		}
		s.Environment = map[string]string{"POSTGRES_PASSWORD": admin, "PGPORT": port, "PGDATA": "/deploykit/data"}
		s.Volumes = []mount{
			{Type: "volume", Source: host, Target: "/deploykit"},
			{Type: "bind", Source: "./" + databaseFile(n), Target: "/docker-entrypoint-initdb.d/app.sql", ReadOnly: true},
		}
		s.HealthCheck.Test = []string{"CMD", "pg_isready", "-h", "127.0.0.1", "-p", port, "-U", "postgres"}
		return s
	}

	s.Image = string(n.Engine) + ":" + n.Version
	ping := "mysqladmin"
	if n.Engine == deploykit.EngineMariaDB {
		ping = "mariadb-admin"
	}
	s.Command = []string{"--port=" + port}
	s.Environment = map[string]string{
		"MYSQL_ROOT_PASSWORD": admin,
		"MYSQL_DATABASE":      databaseName,
		"MYSQL_USER":          databaseUser,
		"MYSQL_PASSWORD":      password,
	}
	s.Volumes = []mount{{Type: "volume", Source: host, Target: "/var/lib/mysql"}}
	s.HealthCheck.Test = []string{"CMD", ping, "ping", "-h", "127.0.0.1", "-P", port, "--silent"}
	return s
}

func databaseFile(n deploykit.TemplateNeed) string {
	return databasesDir + "/" + n.Name + ".sql"
}

func postgresSetup(n deploykit.TemplateNeed, password string) []byte {
	var b bytes.Buffer
	fmt.Fprintf(&b, "CREATE ROLE %s LOGIN PASSWORD '%s';\n", databaseUser, password)
	fmt.Fprintf(&b, "CREATE DATABASE %s OWNER %s", databaseName, databaseUser)
	if n.Locale != "" {
		fmt.Fprintf(&b, " TEMPLATE template0 LOCALE '%s'", n.Locale)
	}
	fmt.Fprintf(&b, ";\n\\connect %s\n", databaseName)
	for _, x := range n.Extensions {
		fmt.Fprintf(&b, "CREATE EXTENSION \"%s\";\n", x)
	}
	return b.Bytes()
}

func writeProject(dir string, t *deploykit.Template, facts map[string]string) error {
	b, err := newProject(t, facts).marshal()
	if err != nil {
		return err
	}
	files := append([]deploykit.TemplateFile{{Path: projectFile, Content: b}}, t.Files...)
	for _, n := range t.Needs {
		if n.Engine == deploykit.EnginePostgres {
			files = append(files, deploykit.TemplateFile{Path: databaseFile(n), Content: postgresSetup(n, facts["needs."+n.Name+".password"])})
		}
	}
	for _, f := range files {
		if err := os.MkdirAll(filepath.Join(dir, filepath.FromSlash(path.Dir(f.Path))), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(f.Path)), f.Content, 0o644); err != nil {
			return err
		}
	}
	return nil
}

func newFacts(t *deploykit.Template) (map[string]string, error) {
	facts, err := findPorts(t)
	if err != nil {
		return nil, err
	}
	for _, d := range t.Domains {
		facts["domains."+d.Name+".host"] = "localhost"
		facts["domains."+d.Name+".scheme"] = "http"
		facts["domains."+d.Name+".url"] = "http://localhost:" + facts["domains."+d.Name+".port"]
	}
	for _, n := range t.Needs {
		host, port := databaseHost(n), databasePort(n)
		password := rand.Text()
		scheme := "postgres"
		if n.Engine != deploykit.EnginePostgres {
			scheme = "mysql"
		}
		need := "needs." + n.Name + "."
		facts[need+"host"] = host
		facts[need+"port"] = port
		facts[need+"name"] = databaseName
		facts[need+"user"] = databaseUser
		facts[need+"password"] = password
		facts[need+"url"] = fmt.Sprintf("%s://%s:%s@%s:%s/%s", scheme, databaseUser, password, host, port, databaseName)
	}
	return facts, nil
}
