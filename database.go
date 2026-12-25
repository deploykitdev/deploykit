package deploykit

import (
	"bytes"
	"crypto/rand"
	"fmt"
	"net"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	databaseUser = "app"
	databaseName = "app"
	databaseDir  = "databases"
)

func (e DatabaseEngine) defaultPort() int {
	if e == EnginePostgres {
		return 5432
	}
	return 3306
}

func (n TemplateNeed) containerName() string { return ReservedContainerPrefix + n.Name }

func (n TemplateNeed) NewFacts(port int) map[string]string {
	password := rand.Text()
	scheme := "mysql"
	if n.Engine == EnginePostgres {
		scheme = "postgres"
	}
	address := url.URL{
		Scheme: scheme,
		User:   url.UserPassword(databaseUser, password),
		Host:   net.JoinHostPort(n.containerName(), strconv.Itoa(port)),
		Path:   "/" + databaseName,
	}
	return map[string]string{
		n.fact("host"):           n.containerName(),
		n.fact("port"):           strconv.Itoa(port),
		n.fact("name"):           databaseName,
		n.fact("user"):           databaseUser,
		n.fact("password"):       password,
		n.fact("url"):            address.String(),
		n.fact("admin_password"): rand.Text(),
	}
}

func (n TemplateNeed) fact(name string) string { return "needs." + n.Name + "." + name }

func (n TemplateNeed) container(facts map[string]string) (TemplateContainer, []TemplateFile) {
	port, admin := facts[n.fact("port")], facts[n.fact("admin_password")]
	c := TemplateContainer{
		Name:        n.containerName(),
		Kind:        ContainerKind(n.Engine),
		HealthCheck: &TemplateHealthCheck{Interval: 2 * time.Second, Retries: 90},
	}
	if n.Engine != EnginePostgres {
		ping := "mysqladmin"
		if n.Engine == EngineMariaDB {
			ping = "mariadb-admin"
		}
		c.Image = string(n.Engine) + ":" + n.Version
		c.Command = []string{"--port=" + port}
		c.Environment = []TemplateEnv{
			{"MYSQL_ROOT_PASSWORD", &admin},
			{"MYSQL_DATABASE", new(databaseName)},
			{"MYSQL_USER", new(databaseUser)},
			{"MYSQL_PASSWORD", new(facts[n.fact("password")])},
		}
		c.Mounts = []TemplateMount{{Volume: c.Name, Path: "/var/lib/mysql"}}
		c.HealthCheck.Test = []string{"CMD", ping, "ping", "-h", "127.0.0.1", "-P", port, "--silent"}
		return c, nil
	}

	c.Image = "postgres:" + n.Version + "-alpine"
	if slices.Contains(n.Extensions, "vector") {
		major, _, _ := strings.Cut(n.Version, ".")
		c.Image = "pgvector/pgvector:pg" + major
	}
	if slices.Contains(n.Extensions, "pg_stat_statements") {
		c.Command = []string{"postgres", "-c", "shared_preload_libraries=pg_stat_statements"}
	}
	setup := TemplateFile{Path: databaseDir + "/" + n.Name + ".sql", Content: n.postgresSetup(facts[n.fact("password")])}
	c.Environment = []TemplateEnv{{"POSTGRES_PASSWORD", &admin}, {"PGPORT", &port}, {"PGDATA", new("/deploykit/data")}}
	c.Mounts = []TemplateMount{
		{Volume: c.Name, Path: "/deploykit"},
		{File: setup.Path, Path: "/docker-entrypoint-initdb.d/app.sql", ReadOnly: true},
	}
	c.HealthCheck.Test = []string{"CMD", "pg_isready", "-h", "127.0.0.1", "-p", port, "-U", "postgres"}
	return c, []TemplateFile{setup}
}

func (n TemplateNeed) postgresSetup(password string) []byte {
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
