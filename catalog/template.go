package catalog

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"slices"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/deploykitdev/deploykit"
)

const (
	manifestFile    = "deploykit.yaml"
	composeFile     = "compose.yaml"
	manifestVersion = 1
)

type manifest struct {
	Manifest          int                 `yaml:"manifest"`
	Name              string              `yaml:"name"`
	Tagline           string              `yaml:"tagline"`
	Category          string              `yaml:"category"`
	Version           string              `yaml:"version"`
	License           string              `yaml:"license"`
	Links             links               `yaml:"links"`
	RecommendedMemory string              `yaml:"recommended_memory"`
	Domains           map[string]domain   `yaml:"domains"`
	Ports             map[string]port     `yaml:"ports"`
	Needs             map[string]need     `yaml:"needs"`
	Variables         map[string]variable `yaml:"variables"`
	Services          map[string]service  `yaml:"services"`
	Volumes           map[string]volume   `yaml:"volumes"`
	Next              []step              `yaml:"next"`
	UpdateFrom        string              `yaml:"update_from"`
}

type links struct {
	Website string `yaml:"website"`
	Docs    string `yaml:"docs"`
	Source  string `yaml:"source"`
}

type domain struct {
	Service string `yaml:"service"`
	Port    int    `yaml:"port"`
	About   string `yaml:"about"`
}

type port struct {
	Service  string `yaml:"service"`
	Port     int    `yaml:"port"`
	Protocol string `yaml:"protocol"`
	Prefer   int    `yaml:"prefer"`
	Fixed    bool   `yaml:"fixed"`
	About    string `yaml:"about"`
}

type need struct {
	Postgres   string   `yaml:"postgres"`
	MySQL      string   `yaml:"mysql"`
	MariaDB    string   `yaml:"mariadb"`
	Extensions []string `yaml:"extensions"`
	Locale     string   `yaml:"locale"`
	About      string   `yaml:"about"`
}

type variable struct {
	From     string    `yaml:"from"`
	Generate string    `yaml:"generate"`
	Bytes    int       `yaml:"bytes"`
	Ask      *question `yaml:"ask"`
}

type question struct {
	Label    string            `yaml:"label"`
	Hint     string            `yaml:"hint"`
	Group    string            `yaml:"group"`
	Type     string            `yaml:"type"`
	Options  map[string]string `yaml:"options"`
	Default  string            `yaml:"default"`
	Optional bool              `yaml:"optional"`
	Once     bool              `yaml:"once"`
}

type service struct {
	About       string `yaml:"about"`
	Kind        string `yaml:"kind"`
	MemoryLimit string `yaml:"memory_limit"`
}

type volume struct {
	Backup *bool `yaml:"backup"`
}

type step struct {
	Title string   `yaml:"title"`
	Text  string   `yaml:"text"`
	Open  string   `yaml:"open"`
	Show  []string `yaml:"show"`
}

type compose struct {
	Services map[string]composeService `yaml:"services"`
	Volumes  map[string]*struct{}      `yaml:"volumes"`
	Other    map[string]yaml.Node      `yaml:",inline"`
}

type composeService struct {
	Image       string                `yaml:"image"`
	Entrypoint  []string              `yaml:"entrypoint"`
	Command     []string              `yaml:"command"`
	Environment map[string]*string    `yaml:"environment"`
	Volumes     []string              `yaml:"volumes"`
	DependsOn   map[string]dependency `yaml:"depends_on"`
	HealthCheck *healthCheck          `yaml:"healthcheck"`
	Restart     string                `yaml:"restart"`
	ShmSize     string                `yaml:"shm_size"`
}

type dependency struct {
	Condition string `yaml:"condition"`
}

type healthCheck struct {
	Test        []string `yaml:"test"`
	Interval    string   `yaml:"interval"`
	Timeout     string   `yaml:"timeout"`
	StartPeriod string   `yaml:"start_period"`
	Retries     int      `yaml:"retries"`
}

type templateReader struct {
	*deploykit.Invalid
	manifest     manifest
	manifestNode *yaml.Node
	compose      compose
	composeNode  *yaml.Node
}

func readTemplate(dir fs.FS, slug string, v *deploykit.Invalid) (*deploykit.Template, error) {
	r := templateReader{Invalid: v}
	var err error
	if r.manifestNode, err = readYAML(dir, manifestFile, &r.manifest); err != nil {
		return nil, err
	}
	if r.manifest.Manifest != manifestVersion {
		return nil, fmt.Errorf("%s: this deploykit reads manifest: %d, not %d", manifestFile, manifestVersion, r.manifest.Manifest)
	}
	if r.composeNode, err = readYAML(dir, composeFile, &r.compose); err != nil {
		return nil, err
	}
	for _, key := range slices.Sorted(maps.Keys(r.compose.Other)) {
		if !strings.HasPrefix(key, "x-") {
			return nil, fmt.Errorf("%s: %s isn't allowed", composeFile, key)
		}
	}

	m := &r.manifest
	t := &deploykit.Template{
		Slug:     slug,
		Name:     m.Name,
		Tagline:  m.Tagline,
		Category: m.Category,
		Version:  m.Version,
		License:  m.License,
		Links:    deploykit.TemplateLinks(m.Links),

		RecommendedMemory: r.size("recommended_memory", m.RecommendedMemory),
		UpdateFrom:        m.UpdateFrom,
	}
	r.readReach(t)
	r.readNeeds(t)
	r.readVariables(t)
	r.readContainers(t)
	r.readVolumes(t)
	for _, s := range m.Next {
		t.Next = append(t.Next, deploykit.TemplateStep(s))
	}
	for _, page := range []struct {
		name  string
		limit int64
		to    *string
	}{
		{"README.md", deploykit.MaxTemplateReadmeLen, &t.Readme},
		{"logo.svg", deploykit.MaxTemplateLogoLen, &t.Logo},
		{"logo.dark.svg", deploykit.MaxTemplateLogoLen, &t.LogoDark},
	} {
		b, err := readFile(dir, page.name, page.limit)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		*page.to = string(b)
	}
	if t.Files, err = readFiles(dir); err != nil {
		return nil, err
	}
	return t, nil
}

func (r *templateReader) size(field, s string) int64 {
	if s == "" {
		return 0
	}
	n, ok := parseSize(s)
	if !ok {
		r.Add(field, deploykit.FieldInvalid, "Enter an amount such as 512MB or 2GB.")
	}
	return n
}

func (r *templateReader) duration(field, s string) time.Duration {
	if s == "" {
		return 0
	}
	d, ok := parseDuration(s)
	if !ok {
		r.Add(field, deploykit.FieldInvalid, "Enter a time such as 30s or 1m.")
	}
	return d
}

func (r *templateReader) readReach(t *deploykit.Template) {
	for _, name := range keysAsWritten(r.manifest.Domains, r.manifestNode, "domains") {
		d := r.manifest.Domains[name]
		t.Domains = append(t.Domains, deploykit.TemplateDomain{Name: name, Container: d.Service, Port: d.Port, About: d.About})
	}
	for _, name := range keysAsWritten(r.manifest.Ports, r.manifestNode, "ports") {
		p := r.manifest.Ports[name]
		protocol := deploykit.Protocol(p.Protocol)
		if protocol == "" {
			protocol = deploykit.ProtocolTCP
		}
		t.Ports = append(t.Ports, deploykit.TemplatePort{
			Name: name, Container: p.Service, Port: p.Port, Protocol: protocol,
			Prefer: p.Prefer, Fixed: p.Fixed, About: p.About,
		})
	}
}

func (r *templateReader) readNeeds(t *deploykit.Template) {
	for _, name := range keysAsWritten(r.manifest.Needs, r.manifestNode, "needs") {
		n := r.manifest.Needs[name]
		engine, version := onlyEngine(n)
		t.Needs = append(t.Needs, deploykit.TemplateNeed{
			Name: name, Engine: engine, Version: version,
			Extensions: n.Extensions, Locale: n.Locale, About: n.About,
		})
	}
}

func onlyEngine(n need) (deploykit.DatabaseEngine, string) {
	switch {
	case n.MySQL == "" && n.MariaDB == "" && n.Postgres != "":
		return deploykit.EnginePostgres, n.Postgres
	case n.Postgres == "" && n.MariaDB == "" && n.MySQL != "":
		return deploykit.EngineMySQL, n.MySQL
	case n.Postgres == "" && n.MySQL == "" && n.MariaDB != "":
		return deploykit.EngineMariaDB, n.MariaDB
	}
	return "", ""
}

func (r *templateReader) readVariables(t *deploykit.Template) {
	for _, name := range keysAsWritten(r.manifest.Variables, r.manifestNode, "variables") {
		x := r.manifest.Variables[name]
		variable := deploykit.TemplateVariable{Name: name, From: x.From}
		if x.Generate != "" || x.Bytes != 0 {
			variable.Generate = &deploykit.TemplateSecret{Kind: deploykit.SecretKind(x.Generate), Bytes: x.Bytes}
		}
		if q := x.Ask; q != nil {
			ask := &deploykit.TemplateQuestion{
				Label: q.Label, Hint: q.Hint, Group: q.Group, Type: deploykit.QuestionType(q.Type),
				Default: q.Default, Optional: q.Optional, Once: q.Once,
			}
			if ask.Type == "" {
				ask.Type = deploykit.QuestionText
			}
			for _, value := range keysAsWritten(q.Options, r.manifestNode, "variables", name, "ask", "options") {
				ask.Options = append(ask.Options, deploykit.TemplateOption{Value: value, Label: q.Options[value]})
			}
			variable.Ask = ask
		}
		t.Variables = append(t.Variables, variable)
	}
}

func (r *templateReader) readContainers(t *deploykit.Template) {
	for _, name := range keysAsWritten(r.compose.Services, r.composeNode, "services") {
		s, about := r.compose.Services[name], r.manifest.Services[name]
		field := "services." + name
		c := deploykit.TemplateContainer{
			Name:        name,
			About:       about.About,
			Kind:        deploykit.ContainerKind(about.Kind),
			MemoryLimit: r.size(field+".memory_limit", about.MemoryLimit),
			Image:       s.Image,
			Entrypoint:  r.arguments(field+".entrypoint", s.Entrypoint),
			Command:     r.arguments(field+".command", s.Command),
			ShmSize:     r.size(field+".shm_size", s.ShmSize),
			RunOnce:     s.Restart == "no",
		}
		if s.Restart != "" && s.Restart != "no" {
			r.Add(field+".restart", deploykit.FieldInvalid, `Remove this, or use "no" for a service that runs once. deploykit restarts the others.`)
		}
		for _, key := range slices.Sorted(maps.Keys(s.Environment)) {
			c.Environment = append(c.Environment, deploykit.TemplateEnv{Name: key, Value: s.Environment[key]})
		}
		for _, m := range s.Volumes {
			if mount, ok := r.mount(field+".volumes", m); ok {
				c.Mounts = append(c.Mounts, mount)
			}
		}
		for _, on := range slices.Sorted(maps.Keys(s.DependsOn)) {
			c.DependsOn = append(c.DependsOn, deploykit.TemplateDependency{Container: on, Condition: r.condition(field+".depends_on."+on, s.DependsOn[on].Condition)})
		}
		if h := s.HealthCheck; h != nil {
			field := field + ".healthcheck"
			c.HealthCheck = &deploykit.TemplateHealthCheck{
				Test:        r.arguments(field+".test", h.Test),
				Interval:    r.duration(field+".interval", h.Interval),
				Timeout:     r.duration(field+".timeout", h.Timeout),
				StartPeriod: r.duration(field+".start_period", h.StartPeriod),
				Retries:     h.Retries,
			}
		}
		t.Containers = append(t.Containers, c)
	}
	for _, name := range keysAsWritten(r.manifest.Services, r.manifestNode, "services") {
		if _, ok := r.compose.Services[name]; !ok {
			r.Add("services."+name, deploykit.FieldInvalid, "Name a service in compose.yaml.")
		}
	}
}

func (r *templateReader) arguments(field string, args []string) []string {
	if args == nil {
		return nil
	}
	out := []string{}
	for _, a := range args {
		literal := strings.ReplaceAll(a, "$$", "")
		if strings.Contains(literal, "$") {
			r.Add(field, deploykit.FieldInvalid, "Write a dollar sign as $$. Variables go in the environment, where the command can read them.")
			return args
		}
		out = append(out, strings.ReplaceAll(a, "$$", "$"))
	}
	return out
}

func (r *templateReader) mount(field, s string) (deploykit.TemplateMount, bool) {
	parts := strings.Split(s, ":")
	readOnly := len(parts) == 3 && parts[2] == "ro"
	if parts[0] == "" || len(parts) != 2 && !readOnly {
		r.Add(field, deploykit.FieldInvalid, "Write each as volume:/path, or ./files/name:/path:ro.")
		return deploykit.TemplateMount{}, false
	}
	m := deploykit.TemplateMount{Path: parts[1], ReadOnly: readOnly}
	source := parts[0]
	if isVolumeName(source) {
		m.Volume = source
		return m, true
	}
	m.File = path.Clean(source)
	top, _, _ := strings.Cut(m.File, "/")
	if top != deploykit.TemplateFilesDir && top != deploykit.TemplateRenderedDir {
		r.Add(field, deploykit.FieldInvalid, "Mount only the app's own volumes, and files from ./files and ./templates.")
		return deploykit.TemplateMount{}, false
	}
	return m, true
}

func isVolumeName(source string) bool {
	return !strings.ContainsAny(source, "./~$")
}

func (r *templateReader) condition(field, s string) deploykit.DependencyCondition {
	switch s {
	case "service_started":
		return deploykit.DependencyStarted
	case "service_healthy":
		return deploykit.DependencyHealthy
	case "service_completed_successfully":
		return deploykit.DependencyCompleted
	}
	r.Add(field, deploykit.FieldInvalid, "Use the condition service_healthy, service_started or service_completed_successfully.")
	return deploykit.DependencyStarted
}

func (r *templateReader) readVolumes(t *deploykit.Template) {
	for _, name := range keysAsWritten(r.compose.Volumes, r.composeNode, "volumes") {
		backup := r.manifest.Volumes[name].Backup
		t.Volumes = append(t.Volumes, deploykit.TemplateVolume{Name: name, Backup: backup == nil || *backup})
	}
	for _, name := range keysAsWritten(r.manifest.Volumes, r.manifestNode, "volumes") {
		if _, ok := r.compose.Volumes[name]; !ok {
			r.Add("volumes."+name, deploykit.FieldInvalid, "Name a volume in compose.yaml.")
		}
	}
}

func readFiles(dir fs.FS) ([]deploykit.TemplateFile, error) {
	var files []deploykit.TemplateFile
	left := int64(deploykit.MaxTemplateFilesLen)
	for _, top := range []string{deploykit.TemplateFilesDir, deploykit.TemplateRenderedDir} {
		err := fs.WalkDir(dir, top, func(name string, e fs.DirEntry, err error) error {
			if errors.Is(err, fs.ErrNotExist) && name == top {
				return nil
			}
			if err != nil || e.IsDir() {
				return err
			}
			if !e.Type().IsRegular() {
				return fmt.Errorf("%s isn't a regular file", name)
			}
			b, err := readFile(dir, name, left)
			if err != nil {
				return err
			}
			left -= int64(len(b))
			files = append(files, deploykit.TemplateFile{Path: name, Content: b})
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return files, nil
}
