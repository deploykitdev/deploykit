package catalog_test

import (
	"encoding/json"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/catalog"
)

const manifest = `manifest: 1
name: Notes
tagline: Keeps notes.
category: tools
version: 1.2.3
license: MIT
links: { source: "https://example.com/notes" }
recommended_memory: 512MB
domains:
  web: { service: app, port: 8080 }
ports:
  sync: { service: app, port: 9000, protocol: udp, prefer: 9001 }
needs:
  db: { postgres: 16, extensions: [vector], locale: C }
variables:
  URL: { from: domains.web.url }
  DATABASE_URL: { from: needs.db.url }
  SECRET: { generate: hex, bytes: 32 }
  THEME: { ask: { label: Theme, options: { light: Light, dark: Dark }, default: dark } }
  SMTP_HOST: { ask: { label: Mail server, optional: true } }
  mail__from: { ask: { label: Sender, optional: true } }
services:
  app: { about: The website, memory_limit: 1GB }
  cache: { kind: redis }
volumes:
  scratch: { backup: false }
next:
  - { title: Log in, open: web, show: [SECRET] }
`

const compose = `x-app: &app
  image: example/notes:1.2.3
  environment:
    URL: ${URL}
    DATABASE_URL: ${DATABASE_URL}
    THEME: theme-${THEME}-$$5
    SMTP_HOST:
    mail__from:
services:
  migrate:
    <<: *app
    restart: "no"
    command: ["sh", "-c", "migrate $$URL"]
  app:
    <<: *app
    volumes:
      - data:/data
      - scratch:/scratch
      - ./files/app.conf:/etc/app.conf:ro
      - ./templates/secret.conf:/etc/secret.conf:ro
    depends_on:
      migrate: { condition: service_completed_successfully }
      cache: { condition: service_healthy }
    healthcheck:
      test: ["CMD", "check"]
      start_period: 1m
    shm_size: 128mb
  cache:
    image: redis:7.4-alpine
volumes:
  data:
  scratch:
`

func newFS() fstest.MapFS {
	file := func(s string) *fstest.MapFile { return &fstest.MapFile{Data: []byte(s)} }
	return fstest.MapFS{
		"catalog.yaml":                     file("categories:\n  tools: Tools\n"),
		"apps/notes/deploykit.yaml":        file(manifest),
		"apps/notes/compose.yaml":          file(compose),
		"apps/notes/README.md":             file("Keeps notes."),
		"apps/notes/logo.svg":              file("<svg/>"),
		"apps/notes/files/app.conf":        file("proxy $host ${untouched}"),
		"apps/notes/templates/secret.conf": file("secret=${SECRET} $host $${LITERAL}"),
		"apps/not-an-app.txt":              file(""),
	}
}

func findNotes(tb testing.TB, fsys fs.FS) (*deploykit.Template, error) {
	tb.Helper()
	c, err := catalog.Read(fsys)
	if err != nil {
		tb.Fatal(err)
	}
	return c.FindTemplate("notes")
}

func TestCatalog_FindTemplate(t *testing.T) {
	t.Parallel()

	t.Run("OK", func(t *testing.T) {
		t.Parallel()
		got, err := findNotes(t, newFS())
		if err != nil {
			t.Fatalf("%v", err)
		}
		if got.Slug != "notes" || got.RecommendedMemory != 512<<20 {
			t.Errorf("Slug=%q RecommendedMemory=%d", got.Slug, got.RecommendedMemory)
		}
		if want := (deploykit.TemplateNeed{Name: "db", Engine: deploykit.EnginePostgres, Version: "16", Extensions: []string{"vector"}, Locale: "C"}); !reflect.DeepEqual(got.Needs[0], want) {
			t.Errorf("need=%+v, want %+v", got.Needs[0], want)
		}
		var variables []string
		for _, v := range got.Variables {
			variables = append(variables, v.Name)
		}
		if want := []string{"URL", "DATABASE_URL", "SECRET", "THEME", "SMTP_HOST", "mail__from"}; !slices.Equal(variables, want) {
			t.Errorf("variables=%v, want them as written: %v", variables, want)
		}
		if want := []deploykit.TemplateOption{{Value: "light", Label: "Light"}, {Value: "dark", Label: "Dark"}}; !slices.Equal(got.Variables[3].Ask.Options, want) {
			t.Errorf("options=%v, want them as written: %v", got.Variables[3].Ask.Options, want)
		}
		if want := []deploykit.TemplateVolume{{Name: "data", Backup: true}, {Name: "scratch", Backup: false}}; !slices.Equal(got.Volumes, want) {
			t.Errorf("volumes=%v, want %v", got.Volumes, want)
		}

		migrate, app := got.Containers[0], got.Containers[1]
		if !migrate.RunOnce || migrate.Command[2] != "migrate $URL" || migrate.Image != "example/notes:1.2.3" {
			t.Errorf("migrate=%+v", migrate)
		}
		if app.RunOnce || app.MemoryLimit != 1<<30 || app.ShmSize != 128<<20 || app.HealthCheck.StartPeriod != time.Minute {
			t.Errorf("app=%+v", app)
		}
		if app.Entrypoint != nil || app.Command != nil {
			t.Errorf("entrypoint=%q command=%q, want none, so the image's are used", app.Entrypoint, app.Command)
		}
		if want := []deploykit.TemplateMount{
			{Volume: "data", Path: "/data"},
			{Volume: "scratch", Path: "/scratch"},
			{File: "files/app.conf", Path: "/etc/app.conf", ReadOnly: true},
			{File: "templates/secret.conf", Path: "/etc/secret.conf", ReadOnly: true},
		}; !slices.Equal(app.Mounts, want) {
			t.Errorf("mounts=%+v, want %+v", app.Mounts, want)
		}
		for _, e := range app.Environment {
			if e.Name == "SMTP_HOST" && e.Value != nil {
				t.Errorf("SMTP_HOST=%q, want no value", *e.Value)
			}
		}
	})

	for name, tt := range map[string]struct {
		need string
		want deploykit.TemplateNeed
	}{
		"NeedPostgres": {"postgres: 17", deploykit.TemplateNeed{Name: "db", Engine: deploykit.EnginePostgres, Version: "17"}},
		"NeedMySQL":    {"mysql: 8.4", deploykit.TemplateNeed{Name: "db", Engine: deploykit.EngineMySQL, Version: "8.4"}},
		"NeedMariaDB":  {"mariadb: 11.4", deploykit.TemplateNeed{Name: "db", Engine: deploykit.EngineMariaDB, Version: "11.4"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, err := changeNotes(t, "deploykit.yaml", "postgres: 16, extensions: [vector], locale: C", tt.need)
			if err != nil {
				t.Fatal(err)
			}
			if len(got.Needs) != 1 || !reflect.DeepEqual(got.Needs[0], tt.want) {
				t.Errorf("needs=%+v, want only %+v", got.Needs, tt.want)
			}
		})
	}

	t.Run("DependencyConditions", func(t *testing.T) {
		t.Parallel()
		for condition, want := range map[string]deploykit.DependencyCondition{
			"service_started": deploykit.DependencyStarted,
			"service_healthy": deploykit.DependencyHealthy,
		} {
			got, err := changeNotes(t, "compose.yaml", "cache: { condition: service_healthy }", "cache: { condition: "+condition+" }")
			if err != nil {
				t.Fatal(err)
			}
			if cache := got.Containers[1].DependsOn[0]; cache != (deploykit.TemplateDependency{Container: "cache", Condition: want}) {
				t.Errorf("%s: the app depends on %+v, want %s", condition, cache, want)
			}
		}
	})

	t.Run("MergedKeysKept", func(t *testing.T) {
		t.Parallel()
		fsys := newFS()
		f := fsys["apps/notes/compose.yaml"]
		f.Data = []byte("x-more: &more\n  extra: { image: \"redis:7.4-alpine\" }\n" + strings.Replace(string(f.Data), "services:\n", "services:\n  <<: *more\n", 1))
		got, err := findNotes(t, fsys)
		if err != nil {
			t.Fatal(err)
		}
		if last := got.Containers[len(got.Containers)-1].Name; last != "extra" {
			t.Fatalf("last container=%q, want the merged one", last)
		}
	})

	t.Run("ErrFileNotMountedBesideVolumeNamedFiles", func(t *testing.T) {
		t.Parallel()
		fsys := newFS()
		f := fsys["apps/notes/compose.yaml"]
		f.Data = []byte(strings.NewReplacer(
			"      - ./files/app.conf:/etc/app.conf:ro\n", "",
			"data:/data", "files:/data",
			"  data:\n", "  files:\n",
		).Replace(string(f.Data)))
		_, err := findNotes(t, fsys)
		if fields := deploykit.ErrorFields(err); len(fields) != 1 || fields[0].Field != "files/app.conf" {
			t.Fatalf("err=%v, want one on files/app.conf", err)
		}
	})

	t.Run("ErrNotFound", func(t *testing.T) {
		t.Parallel()
		c, err := catalog.Read(newFS())
		if err != nil {
			t.Fatal(err)
		}
		for _, slug := range []string{"other", "", "..", "../apps/notes", "/notes", "notes/"} {
			if _, err := c.FindTemplate(slug); deploykit.ErrorCode(err) != deploykit.ENOTFOUND {
				t.Errorf("FindTemplate(%q): err=%v, want ENOTFOUND", slug, err)
			}
		}
	})
}

func TestCatalog_FindTemplate_Fields(t *testing.T) {
	t.Parallel()
	const m, c = "deploykit.yaml", "compose.yaml"
	for _, tt := range []struct {
		name, file, old, new, field string
	}{
		{"KeyTooLong", m, "  web: {", "  " + strings.Repeat("x", 64) + ": {", "domains." + strings.Repeat("x", 64)},
		{"MemoryOverflows", m, "1GB", "9000000000GB", "services.app.memory_limit"},
		{"NameMissing", m, "name: Notes", "name:", "name"},
		{"UnknownCategory", m, "category: tools", "category: other", "category"},
		{"LinkNotHTTPS", m, "https://example", "javascript://example", "links.source"},
		{"MemoryUnitless", m, "512MB", "512", "recommended_memory"},
		{"MemoryLimitNotASCII", m, "1GB", "ɐɐɐGB", "services.app.memory_limit"},
		{"MemoryLimitInvalid", m, "1GB", "lots", "services.app.memory_limit"},
		{"DomainServiceMissing", m, "web: { service: app,", "web: { service: nope,", "domains.web.service"},
		{"DomainOnRunOnce", m, "web: { service: app,", "web: { service: migrate,", "domains.web.service"},
		{"DomainPortMissing", m, "app, port: 8080", "app", "domains.web.port"},
		{"PortTooHigh", m, "port: 9000", "port: 70000", "ports.sync.port"},
		{"PortNegative", m, "port: 9000", "port: -1", "ports.sync.port"},
		{"ProtocolUnknown", m, "protocol: udp", "protocol: sctp", "ports.sync.protocol"},
		{"FixedAndPrefer", m, "prefer: 9001", "prefer: 9001, fixed: true", "ports.sync.prefer"},
		{"NeedTwoEngines", m, "postgres: 16,", "postgres: 16, mysql: 8.4,", "needs.db"},
		{"NeedVersion", m, "postgres: 16,", "postgres: latest,", "needs.db.postgres"},
		{"NeedExtensionNotOurs", m, "[vector]", "[postgis]", "needs.db.extensions"},
		{"NeedMySQLExtension", m, "postgres: 16", "mysql: 8.4", "needs.db"},
		{"NeedLocaleInjection", m, "locale: C", "locale: \"C' x\"", "needs.db.locale"},
		{"FromUnknown", m, "domains.web.url", "domains.web.path", "variables.URL.from"},
		{"TwoSources", m, "{ from: domains.web.url }", "{ from: domains.web.url, generate: password }", "variables.URL"},
		{"VariableNameInvalid", m, "  URL: {", "  my-url: { generate: password }\n  URL: {", "variables.my-url"},
		{"SecretTooShort", m, "bytes: 32", "bytes: 8", "variables.SECRET.bytes"},
		{"SecretKindUnknown", m, "generate: hex", "generate: uuid", "variables.SECRET.generate"},
		{"AskLabelMissing", m, "label: Theme, ", "", "variables.THEME.ask.label"},
		{"AskDefaultNotOption", m, "default: dark", "default: blue", "variables.THEME.ask.default"},
		{"VariableUnused", m, "variables:\n", "variables:\n  UNUSED: { generate: password }\n", "variables.UNUSED"},
		{"VariableUndeclared", m, "  SECRET: { generate: hex, bytes: 32 }\n", "", "templates/secret.conf"},
		{"ServiceMissing", m, "cache: { kind: redis }", "other: { kind: redis }", "services.other"},
		{"KindUnknown", m, "kind: redis", "kind: oracle", "services.cache.kind"},
		{"VolumeMissing", m, "scratch: {", "other: {", "volumes.other"},
		{"OpenUnknown", m, "open: web", "open: api", "next.open"},
		{"ShowNotGenerated", m, "show: [SECRET]", "show: [URL]", "next.show"},
		{"ImageLatest", c, "redis:7.4-alpine", "redis:latest", "services.cache.image"},
		{"ImageLatestVariant", c, "redis:7.4-alpine", "redis:latest-7", "services.cache.image"},
		{"ImageVariable", c, "redis:7.4-alpine", "redis:${TAG:-7.4}", "services.cache.image"},
		{"ImageUntagged", c, "redis:7.4-alpine", "localhost:5000/redis", "services.cache.image"},
		{"ImageMissing", c, "    image: redis:7.4-alpine", "    shm_size: 64MB", "services.cache.image"},
		{"RestartAlways", c, `restart: "no"`, "restart: always", "services.migrate.restart"},
		{"DockerSocket", c, "scratch:/scratch", "/var/run/docker.sock:/var/run/docker.sock", "services.app.volumes"},
		{"MountUnnamed", c, "- scratch:/scratch", "- \":/scratch\"", "services.app.volumes"},
		{"HostFolder", c, "scratch:/scratch", "../../../etc:/host:ro", "services.app.volumes"},
		{"EscapeFromFiles", c, "./files/app.conf:", "./files/../../../etc/passwd:", "services.app.volumes"},
		{"HomeFolder", c, "scratch:/scratch", "~/.ssh:/host:ro", "services.app.volumes"},
		{"MountVariable", c, "scratch:/scratch", "${HOST}:/host", "services.app.volumes"},
		{"FileWritable", c, "app.conf:ro", "app.conf", "services.app.volumes"},
		{"FileMissing", c, "./files/app.conf:", "./files/other.conf:", "services.app.volumes"},
		{"FileNotMounted", c, "      - ./files/app.conf:/etc/app.conf:ro\n", "", "files/app.conf"},
		{"MountRelativePath", c, "data:/data", "data:data", "services.app.volumes"},
		{"VolumeNotDeclared", c, "volumes:\n  data:\n", "volumes:\n", "services.app.volumes"},
		{"VolumeNotMounted", c, "volumes:\n  data:\n", "volumes:\n  data:\n  spare:\n", "volumes.spare"},
		{"DependencyMissing", c, "cache: {", "nope: {", "services.app.depends_on.nope"},
		{"DependencyConditionUnknown", c, "cache: { condition: service_healthy }", "cache: { condition: service_ready }", "services.app.depends_on.cache"},
		{"DependencyOnRunOnceHealthy", c, "service_completed_successfully", "service_healthy", "services.app.depends_on.migrate"},
		{"DependencyCircle", c, "alpine\n", "alpine\n    depends_on:\n      app: { condition: service_healthy }\n", "services"},
		{"HealthCheckNone", c, `["CMD", "check"]`, `["NONE"]`, "services.app.healthcheck.test"},
		{"DurationInvalid", c, "start_period: 1m", "start_period: soon", "services.app.healthcheck.start_period"},
		{"VariableInCommand", c, "migrate $$URL", "migrate ${URL}", "services.migrate.command"},
		{"VariableWithDefault", c, "URL: ${URL}\n    D", "URL: ${URL:-x}\n    D", "services.app.environment.URL"},
		{"BareDollar", c, "$$5", "$5", "services.app.environment.THEME"},
		{"OptionalInterpolated", c, "SMTP_HOST:", "SMTP_HOST: ${SMTP_HOST}", "services.app.environment.SMTP_HOST"},
		{"PassedByNameUndeclared", c, "SMTP_HOST:", "SMTP_HOST:\n    OTHER:", "services.app.environment.OTHER"},
		{"ReservedName", c, "services:\n", "services:\n  deploykit-db: { image: \"postgres:16\" }\n", "services.deploykit-db"},
		{"ReservedVolumeName", c, "volumes:\n  data:\n", "volumes:\n  data:\n  deploykit-db:\n", "volumes.deploykit-db"},
		{"OptionalInTemplate", "templates/secret.conf", "$host", "${SMTP_HOST}", "templates/secret.conf"},
		{"READMEEmpty", "README.md", "Keeps notes.", " ", "README.md"},
		{"LogoNotSVG", "logo.svg", "<svg/>", "GIF89a", "logo.svg"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := breakNotes(t, tt.file, tt.old, tt.new)
			if code := deploykit.ErrorCode(err); code != deploykit.EINVALID {
				t.Fatalf("err=%v, want EINVALID", err)
			}
			fields := deploykit.ErrorFields(err)
			if !slices.ContainsFunc(fields, func(f deploykit.FieldError) bool { return f.Field == tt.field }) {
				t.Fatalf("no error on %s: %v", tt.field, err)
			}
		})
	}
}

func breakNotes(tb testing.TB, file, old, new string) error {
	tb.Helper()
	_, err := changeNotes(tb, file, old, new)
	return err
}

func changeNotes(tb testing.TB, file, old, new string) (*deploykit.Template, error) {
	tb.Helper()
	fsys := newFS()
	f := fsys["apps/notes/"+file]
	if !strings.Contains(string(f.Data), old) {
		tb.Fatalf("%s doesn't hold %q", file, old)
	}
	f.Data = []byte(strings.Replace(string(f.Data), old, new, 1))
	return findNotes(tb, fsys)
}

func TestCatalog_FindTemplate_Refused(t *testing.T) {
	t.Parallel()
	const m, c = "deploykit.yaml", "compose.yaml"
	for _, tt := range []struct {
		name, file, old, new, want string
	}{
		{"UnknownManifestKey", m, "name: Notes", "name: Notes\npermissions: [docker]", "permissions"},
		{"NewerManifest", m, "manifest: 1", "manifest: 2", "manifest: 1"},
		{"ManifestVersionMissing", m, "manifest: 1\n", "", "manifest: 1"},
		{"DuplicateKey", m, "name: Notes", "name: Notes\nname: Other", "already defined"},
		{"SecondDocument", m, "manifest: 1", "manifest: 1\n---\nmanifest: 1", "only one YAML document"},
		{"Privileged", c, "image: redis", "privileged: true\n    image: redis", "privileged"},
		{"PrivilegedInSharedBlock", c, "x-app: &app\n", "x-app: &app\n  privileged: true\n", "privileged"},
		{"Build", c, "image: redis", "build: .\n    image: redis", "build"},
		{"NetworkModeHost", c, "image: redis", "network_mode: host\n    image: redis", "network_mode"},
		{"HostPorts", c, "image: redis", "ports: [\"80:80\"]\n    image: redis", "ports"},
		{"TopLevelNetworks", c, "services:\n", "networks: {}\nservices:\n", "networks"},
		{"TopLevelMerge", c, "services:\n", "x-net: &net { networks: {} }\n<<: *net\nservices:\n", "networks"},
		{"VolumeDriver", c, "  data:\n  scratch:", "  data: { driver_opts: { device: / } }\n  scratch:", "driver_opts"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := breakNotes(t, tt.file, tt.old, tt.new)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("err=%v, want it to name %q", err, tt.want)
			}
		})
	}

	t.Run("FilesTooLarge", func(t *testing.T) {
		t.Parallel()
		if err := breakNotes(t, "files/app.conf", "proxy", strings.Repeat("x", deploykit.MaxTemplateFilesLen+1)); err == nil {
			t.Fatal("read files over the limit")
		}
	})

	t.Run("SymlinkOutOfTheCatalog", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		secret := filepath.Join(t.TempDir(), "secret")
		if err := os.WriteFile(secret, []byte("secret"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.CopyFS(dir, newFS()); err != nil {
			t.Fatal(err)
		}
		conf := filepath.Join(dir, "apps/notes/files/app.conf")
		if err := os.Remove(conf); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(secret, conf); err != nil {
			t.Fatal(err)
		}
		if _, err := findNotes(t, os.DirFS(dir)); err == nil {
			t.Fatal("read a file outside the catalog through a symlink")
		}
	})
}

func TestCatalog_RealApps_SurviveADeploymentPlan(t *testing.T) {
	t.Parallel()
	c, err := catalog.Read(os.DirFS("testdata"))
	if err != nil {
		t.Fatal(err)
	}
	slugs, err := c.Slugs()
	if err != nil {
		t.Fatal(err)
	}
	if len(slugs) == 0 {
		t.Fatal("testdata holds no apps")
	}
	for _, slug := range slugs {
		t.Run(slug, func(t *testing.T) {
			template, err := c.FindTemplate(slug)
			if err != nil {
				t.Fatal(err)
			}
			facts := map[string]string{}
			for _, n := range template.Needs {
				maps.Copy(facts, n.NewFacts(5432))
			}
			values, secrets := template.NewValues(facts, nil, nil)
			plan := &deploykit.DeploymentPlan{
				Template: template,
				Secrets:  secrets,
				Needs:    facts,
				Spec:     deploykit.NewAppSpec(deploykit.AppID{1}, deploykit.DeploymentID{1}, template.Render(values), facts),
			}
			b, err := json.Marshal(plan)
			if err != nil {
				t.Fatal(err)
			}
			got := &deploykit.DeploymentPlan{}
			if err := json.Unmarshal(b, got); err != nil {
				t.Fatal(err)
			}

			for _, x := range plan.Spec.Containers {
				if got, want := got.Spec.ContainerHash(got.Spec.Container(x.Name)), plan.Spec.ContainerHash(&x); got != want {
					t.Errorf("%s: hash=%s, want %s: a rollback would replace it", x.Name, got, want)
				}
			}
			withoutLogos := *template
			withoutLogos.Logo, withoutLogos.LogoDark = "", ""
			if !reflect.DeepEqual(got.Template, &withoutLogos) {
				t.Errorf("template=%+v, want %+v", got.Template, &withoutLogos)
			}
		})
	}
}

func TestRead(t *testing.T) {
	t.Parallel()
	for name, body := range map[string]string{
		"ErrEmpty":       "",
		"ErrUnknownKey":  "categories: {}\nother: 1\n",
		"ErrTitleAbsent": "categories:\n  tools:\n",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			fsys := newFS()
			fsys["catalog.yaml"] = &fstest.MapFile{Data: []byte(body)}
			if _, err := catalog.Read(fsys); err == nil {
				t.Fatal("read an invalid catalog.yaml")
			}
		})
	}
}
