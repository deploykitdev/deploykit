package deploykit

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"maps"
	"net/netip"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	MaxTemplateNameLen     = 50
	MaxTemplateTaglineLen  = 100
	MaxTemplateKeyLen      = 63
	MaxTemplateReadmeLen   = 256 << 10
	MaxTemplateLogoLen     = 64 << 10
	MaxTemplateFilesLen    = 1 << 20
	MinTemplateSecretBytes = 16
	MaxTemplateSecretBytes = 1024
	MaxTemplateAnswerLen   = 8 << 10
)

const (
	TemplateFilesDir    = "files"
	TemplateRenderedDir = "templates"
)

const ReservedContainerPrefix = "deploykit-"

type Template struct {
	Slug     string        `json:"slug"`
	Name     string        `json:"name"`
	Tagline  string        `json:"tagline"`
	Category string        `json:"category"`
	Version  string        `json:"version"`
	License  string        `json:"license"`
	Links    TemplateLinks `json:"links"`

	Readme   string `json:"readme"`
	Logo     string `json:"-"`
	LogoDark string `json:"-"`

	RecommendedMemory int64 `json:"recommendedMemory"`

	Domains    []TemplateDomain    `json:"domains,omitempty"`
	Ports      []TemplatePort      `json:"ports,omitempty"`
	Needs      []TemplateNeed      `json:"needs,omitempty"`
	Variables  []TemplateVariable  `json:"variables,omitempty"`
	Containers []TemplateContainer `json:"services"`
	Volumes    []TemplateVolume    `json:"volumes,omitempty"`
	Files      []TemplateFile      `json:"files,omitempty"`
	Next       []TemplateStep      `json:"next,omitempty"`

	UpdateFrom string `json:"updateFrom,omitempty"`
}

type TemplateLinks struct {
	Website string `json:"website,omitempty"`
	Docs    string `json:"docs,omitempty"`
	Source  string `json:"source"`
}

type TemplateDomain struct {
	Name      string `json:"name"`
	Container string `json:"service"`
	Port      int    `json:"port"`
	About     string `json:"about,omitempty"`
}

type TemplatePort struct {
	Name      string   `json:"name"`
	Container string   `json:"service"`
	Port      int      `json:"port"`
	Protocol  Protocol `json:"protocol"`
	Prefer    int      `json:"prefer,omitempty"`
	Fixed     bool     `json:"fixed,omitempty"`
	About     string   `json:"about,omitempty"`
}

type Protocol string

const (
	ProtocolTCP Protocol = "tcp"
	ProtocolUDP Protocol = "udp"
)

func (p Protocol) Valid() bool { return p == ProtocolTCP || p == ProtocolUDP }

type TemplateNeed struct {
	Name       string         `json:"name"`
	Engine     DatabaseEngine `json:"engine"`
	Version    string         `json:"version"`
	Extensions []string       `json:"extensions,omitempty"`
	Locale     string         `json:"locale,omitempty"`
	About      string         `json:"about,omitempty"`
}

type DatabaseEngine string

const (
	EnginePostgres DatabaseEngine = "postgres"
	EngineMySQL    DatabaseEngine = "mysql"
	EngineMariaDB  DatabaseEngine = "mariadb"
)

var extensionsMadeByDeploykit = []string{"pg_stat_statements", "vector"}

type TemplateVariable struct {
	Name     string            `json:"name"`
	From     string            `json:"from,omitempty"`
	Generate *TemplateSecret   `json:"generate,omitempty"`
	Ask      *TemplateQuestion `json:"ask,omitempty"`
}

type TemplateSecret struct {
	Kind  SecretKind `json:"kind"`
	Bytes int        `json:"bytes,omitempty"`
}

type SecretKind string

const (
	SecretPassword SecretKind = "password"
	SecretHex      SecretKind = "hex"
	SecretBase64   SecretKind = "base64"
)

func (s *TemplateSecret) New() string {
	if s.Kind == SecretPassword {
		return rand.Text()
	}
	b := make([]byte, s.Bytes)
	rand.Read(b)
	if s.Kind == SecretHex {
		return hex.EncodeToString(b)
	}
	return base64.StdEncoding.EncodeToString(b)
}

type TemplateQuestion struct {
	Label    string           `json:"label"`
	Hint     string           `json:"hint,omitempty"`
	Group    string           `json:"group,omitempty"`
	Type     QuestionType     `json:"type"`
	Options  []TemplateOption `json:"options,omitempty"`
	Default  string           `json:"default,omitempty"`
	Optional bool             `json:"optional,omitempty"`
	Once     bool             `json:"once,omitempty"`
}

type QuestionType string

const (
	QuestionText     QuestionType = "text"
	QuestionEmail    QuestionType = "email"
	QuestionPassword QuestionType = "password"
	QuestionNumber   QuestionType = "number"
)

type TemplateOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

type TemplateContainer struct {
	Name        string        `json:"name"`
	About       string        `json:"about,omitempty"`
	Kind        ContainerKind `json:"kind,omitempty"`
	MemoryLimit int64         `json:"memoryLimit,omitempty"`

	Image       string               `json:"image"`
	Entrypoint  []string             `json:"entrypoint,omitzero"`
	Command     []string             `json:"command,omitzero"`
	Environment []TemplateEnv        `json:"environment,omitempty"`
	Mounts      []TemplateMount      `json:"mounts,omitempty"`
	DependsOn   []TemplateDependency `json:"dependsOn,omitempty"`
	HealthCheck *TemplateHealthCheck `json:"healthCheck,omitempty"`
	RunOnce     bool                 `json:"runOnce,omitempty"`

	ShmSize int64 `json:"shmSize,omitempty"`
}

type ContainerKind string

const (
	KindPostgres   ContainerKind = "postgres"
	KindMySQL      ContainerKind = "mysql"
	KindMariaDB    ContainerKind = "mariadb"
	KindMongoDB    ContainerKind = "mongodb"
	KindClickHouse ContainerKind = "clickhouse"
	KindRedis      ContainerKind = "redis"
)

func (k ContainerKind) Valid() bool {
	switch k {
	case KindPostgres, KindMySQL, KindMariaDB, KindMongoDB, KindClickHouse, KindRedis:
		return true
	}
	return false
}

type TemplateEnv struct {
	Name  string  `json:"name"`
	Value *string `json:"value"`
}

type TemplateMount struct {
	Volume   string `json:"volume,omitempty"`
	File     string `json:"file,omitempty"`
	Path     string `json:"path"`
	ReadOnly bool   `json:"readOnly,omitempty"`
}

type TemplateDependency struct {
	Container string              `json:"service"`
	Condition DependencyCondition `json:"condition"`
}

type DependencyCondition string

const (
	DependencyStarted   DependencyCondition = "started"
	DependencyHealthy   DependencyCondition = "healthy"
	DependencyCompleted DependencyCondition = "completed"
)

func (c DependencyCondition) Valid() bool {
	switch c {
	case DependencyStarted, DependencyHealthy, DependencyCompleted:
		return true
	}
	return false
}

type TemplateHealthCheck struct {
	Test        []string      `json:"test"`
	Interval    time.Duration `json:"interval,omitempty"`
	Timeout     time.Duration `json:"timeout,omitempty"`
	StartPeriod time.Duration `json:"startPeriod,omitempty"`
	Retries     int           `json:"retries,omitempty"`
}

type TemplateVolume struct {
	Name   string `json:"name"`
	Backup bool   `json:"backup"`
}

type TemplateFile struct {
	Path    string `json:"path"`
	Content []byte `json:"content"`
}

func (f TemplateFile) Rendered() bool {
	return strings.HasPrefix(f.Path, TemplateRenderedDir+"/")
}

type TemplateStep struct {
	Title string   `json:"title"`
	Text  string   `json:"text,omitempty"`
	Open  string   `json:"open,omitempty"`
	Show  []string `json:"show,omitempty"`
}

const (
	notInCompose Text = "Name a service in compose.yaml."
	reservedName Text = "Use a name that doesn't start with deploykit-, which deploykit uses for its own."
)

var (
	templateSlug     = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	templateKey      = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)
	templateVariable = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	fileRefOrEscape  = regexp.MustCompile(`\$?\$\{([A-Za-z_][A-Za-z0-9_]*)\}`)
	envRefOrEscape   = regexp.MustCompile(`\$\$|\$\{[A-Za-z_][A-Za-z0-9_]*\}`)
	databaseVersion  = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?$`)
	answerNumber     = regexp.MustCompile(`^-?[0-9]+(\.[0-9]+)?$`)
	databaseLocale   = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)
)

func (t *Template) Validate() error {
	var v Invalid
	t.validateListing(&v)
	t.validateReach(&v)
	t.validateNeeds(&v)
	t.validateVariables(&v)
	t.validateContainers(&v)
	t.validateReferences(&v)
	t.validateStorage(&v)
	t.validateNext(&v)
	return v.Err()
}

func (t *Template) validateListing(v *Invalid) {
	if !templateSlug.MatchString(t.Slug) {
		v.Add("slug", FieldInvalid, "Name the folder with lowercase letters, digits and single hyphens.")
	}
	v.Required("name", t.Name, "template|Enter a name.")
	v.MaxRunes("name", t.Name, MaxTemplateNameLen)
	v.Required("tagline", t.Tagline, "Say in one sentence what the app does.")
	v.MaxRunes("tagline", t.Tagline, MaxTemplateTaglineLen)
	v.Required("category", t.Category, "Choose a category from catalog.yaml.")
	v.Required("version", t.Version, "Enter the app's version.")
	v.Required("license", t.License, "Enter the license as an SPDX identifier.")
	v.Required("links.source", t.Links.Source, "Link to the source code.")
	validateLink(v, "links.source", t.Links.Source)
	validateLink(v, "links.website", t.Links.Website)
	validateLink(v, "links.docs", t.Links.Docs)
	if t.RecommendedMemory <= 0 {
		v.Add("recommended_memory", FieldRequired, "Enter how much memory the whole app runs well with, such as 512MB or 2GB.")
	}
	v.Required("README.md", strings.TrimSpace(t.Readme), "Add the text for the app's page.")
	v.Required("logo.svg", t.Logo, "Add the app's logo.")
	validateLogo(v, "logo.svg", t.Logo)
	validateLogo(v, "logo.dark.svg", t.LogoDark)
}

func validateLink(v *Invalid, field, link string) {
	if link == "" {
		return
	}
	if u, err := url.Parse(link); err != nil || u.Scheme != "https" || u.Host == "" {
		v.Add(field, FieldInvalid, "Use a link that starts with https://.")
	}
}

func validateLogo(v *Invalid, field, svg string) {
	if svg != "" && !strings.Contains(svg, "<svg") {
		v.Add(field, FieldInvalid, "Use an SVG image.")
	}
}

func (t *Template) validateReach(v *Invalid) {
	if len(t.Domains) == 0 && len(t.Ports) == 0 {
		v.Add("domains", FieldRequired, "Add a domain or a port, so people can reach the app.")
	}
	for _, d := range t.Domains {
		field := "domains." + d.Name
		validateKey(v, field, d.Name)
		t.validateServes(v, field, d.Container, d.Port)
	}
	for _, p := range t.Ports {
		field := "ports." + p.Name
		validateKey(v, field, p.Name)
		t.validateServes(v, field, p.Container, p.Port)
		if !p.Protocol.Valid() {
			v.Add(field+".protocol", FieldInvalid, "Use tcp or udp.")
		}
		validatePort(v, field+".prefer", p.Prefer)
		if p.Fixed && p.Prefer != 0 {
			v.Add(field+".prefer", FieldInvalid, "Remove this, since a fixed port is always its own number.")
		}
	}
}

func (t *Template) validateServes(v *Invalid, field, container string, port int) {
	c := t.container(container)
	if c == nil {
		v.Add(field+".service", FieldInvalid, notInCompose)
	} else if c.RunOnce {
		v.Add(field+".service", FieldInvalid, "Name a service that keeps running.")
	}
	if port == 0 {
		v.Add(field+".port", FieldRequired, "Enter the port the service listens on.")
	}
	validatePort(v, field+".port", port)
}

func validateKey(v *Invalid, field, key string) {
	if !templateKey.MatchString(key) {
		v.Add(field, FieldInvalid, "Use a name of lowercase letters, digits, hyphens and underscores.")
	}
	v.MaxRunes(field, key, MaxTemplateKeyLen)
}

func (t *Template) validateNeeds(v *Invalid) {
	for _, n := range t.Needs {
		field := "needs." + n.Name
		validateKey(v, field, n.Name)
		switch n.Engine {
		case EnginePostgres, EngineMySQL, EngineMariaDB:
		default:
			v.Add(field, FieldInvalid, "Ask for one database: postgres, mysql or mariadb.")
			continue
		}
		if !databaseVersion.MatchString(n.Version) {
			v.Add(field+"."+string(n.Engine), FieldInvalid, "Enter the version the app was tested with, such as 16 or 8.4.")
		}
		if n.Engine != EnginePostgres && (len(n.Extensions) > 0 || n.Locale != "") {
			v.Add(field, FieldInvalid, "Only postgres takes extensions and a locale.")
		}
		for _, x := range n.Extensions {
			if !slices.Contains(extensionsMadeByDeploykit, x) {
				v.Add(field+".extensions", FieldInvalid, "Use only pg_stat_statements and vector. The app can create the ones Postgres trusts itself, and bring its own database for any other.")
				break
			}
		}
		if n.Locale != "" && !databaseLocale.MatchString(n.Locale) {
			v.Add(field+".locale", FieldInvalid, "Use a locale such as C or en_US.UTF-8.")
		}
	}
}

func (t *Template) facts() []string {
	var facts []string
	for _, d := range t.Domains {
		for _, f := range []string{"url", "host", "scheme"} {
			facts = append(facts, "domains."+d.Name+"."+f)
		}
	}
	for _, p := range t.Ports {
		facts = append(facts, "ports."+p.Name+".port")
	}
	for _, n := range t.Needs {
		for _, f := range []string{"url", "host", "port", "name", "user", "password"} {
			facts = append(facts, "needs."+n.Name+"."+f)
		}
	}
	return facts
}

func (t *Template) validateVariables(v *Invalid) {
	facts := t.facts()
	for _, x := range t.Variables {
		field := "variables." + x.Name
		if !templateVariable.MatchString(x.Name) {
			v.Add(field, FieldInvalid, "Use a name of letters, digits and underscores.")
		}
		sources := 0
		if x.From != "" {
			sources++
			if !slices.Contains(facts, x.From) {
				v.Add(field+".from", FieldInvalid, "Name something this app has, such as domains.web.url or needs.db.url.")
			}
		}
		if x.Generate != nil {
			sources++
			x.Generate.validate(v, field)
		}
		if x.Ask != nil {
			sources++
			x.Ask.validate(v, field+".ask")
		}
		if sources != 1 {
			v.Add(field, FieldInvalid, "Give it exactly one of from, generate and ask.")
		}
	}
}

func (s *TemplateSecret) validate(v *Invalid, field string) {
	switch s.Kind {
	case SecretPassword:
		if s.Bytes != 0 {
			v.Add(field+".bytes", FieldInvalid, "Remove this, since a password's length is fixed.")
		}
	case SecretHex, SecretBase64:
		if s.Bytes < MinTemplateSecretBytes || s.Bytes > MaxTemplateSecretBytes {
			v.Add(field+".bytes", FieldInvalid, "Use from {min} to {max} bytes.", Params{"min": MinTemplateSecretBytes, "max": MaxTemplateSecretBytes})
		}
	default:
		v.Add(field+".generate", FieldInvalid, "Use password, hex or base64.")
	}
}

func (q *TemplateQuestion) validate(v *Invalid, field string) {
	v.Required(field+".label", q.Label, "Enter the field's label.")
	switch q.Type {
	case QuestionText, QuestionEmail, QuestionPassword, QuestionNumber:
	default:
		v.Add(field+".type", FieldInvalid, "Use text, email, password or number.")
	}
	if len(q.Options) > 0 && q.Default != "" && !q.hasOption(q.Default) {
		v.Add(field+".default", FieldInvalid, "Use one of the options.")
	}
}

func (q *TemplateQuestion) hasOption(value string) bool {
	return slices.ContainsFunc(q.Options, func(o TemplateOption) bool { return o.Value == value })
}

func (t *Template) container(name string) *TemplateContainer {
	for i := range t.Containers {
		if t.Containers[i].Name == name {
			return &t.Containers[i]
		}
	}
	return nil
}

func (t *Template) validateContainers(v *Invalid) {
	if len(t.Containers) == 0 {
		v.Add("services", FieldRequired, "Add a service to compose.yaml.")
	}
	for i := range t.Containers {
		c := &t.Containers[i]
		field := "services." + c.Name
		validateKey(v, field, c.Name)
		if strings.HasPrefix(c.Name, ReservedContainerPrefix) {
			v.Add(field, FieldInvalid, reservedName)
		}
		if c.Kind != "" && !c.Kind.Valid() {
			v.Add(field+".kind", FieldInvalid, "Use postgres, mysql, mariadb, mongodb, clickhouse or redis.")
		}
		if !hasNumberedTag(c.Image) {
			v.Add(field+".image", FieldInvalid, "Use an image with an exact version, such as postgres:16-alpine and never latest.")
		}
		if h := c.HealthCheck; h != nil && (len(h.Test) < 2 || h.Test[0] != "CMD" && h.Test[0] != "CMD-SHELL") {
			v.Add(field+".healthcheck.test", FieldInvalid, "Write it as a list that starts with CMD or CMD-SHELL.")
		}
		if c.RunOnce && c.HealthCheck != nil {
			v.Add(field+".healthcheck", FieldInvalid, "Remove this, since a service that runs once has nothing to check.")
		}
		t.validateDependencies(v, field+".depends_on", c)
	}
	if t.dependsInCircle() {
		v.Add("services", FieldInvalid, "Remove the circle in depends_on, since none of its services could start first.")
	}
}

func hasNumberedTag(image string) bool {
	if strings.ContainsAny(image, "$ \t\r\n") {
		return false
	}
	name, _, _ := strings.Cut(image, "@")
	base := name[strings.LastIndexByte(name, '/')+1:]
	repo, tag, _ := strings.Cut(base, ":")
	latest := tag == "latest" || strings.HasPrefix(tag, "latest-")
	return repo != "" && !latest && strings.ContainsAny(tag, "0123456789")
}

func (t *Template) validateDependencies(v *Invalid, field string, c *TemplateContainer) {
	for _, d := range c.DependsOn {
		on := t.container(d.Container)
		field := field + "." + d.Container
		switch {
		case on == nil:
			v.Add(field, FieldInvalid, notInCompose)
		case on.RunOnce && d.Condition != DependencyCompleted:
			v.Add(field, FieldInvalid, "Use the condition service_completed_successfully, since this service runs once.")
		case !on.RunOnce && d.Condition == DependencyCompleted:
			v.Add(field, FieldInvalid, "Use the condition service_healthy, since this service keeps running.")
		}
	}
}

func (t *Template) dependsInCircle() bool {
	const (
		visiting = 1
		done     = 2
	)
	state := map[string]int{}
	var visit func(name string) bool
	visit = func(name string) bool {
		c := t.container(name)
		if c == nil || state[name] == done {
			return false
		}
		if state[name] == visiting {
			return true
		}
		state[name] = visiting
		for _, d := range c.DependsOn {
			if visit(d.Container) {
				return true
			}
		}
		state[name] = done
		return false
	}
	return slices.ContainsFunc(t.Containers, func(c TemplateContainer) bool { return visit(c.Name) })
}

func (t *Template) validateReferences(v *Invalid) {
	variables := map[string]*TemplateVariable{}
	for i := range t.Variables {
		variables[t.Variables[i].Name] = &t.Variables[i]
	}
	used := map[string]bool{}
	useMayBeEmpty := func(field, name string) bool {
		used[name] = true
		x := variables[name]
		if x == nil {
			v.Add(field, FieldInvalid, "Add {name} to the variables in deploykit.yaml.", Params{"name": Verbatim(name)})
			return false
		}
		return x.Ask != nil && x.Ask.Optional && x.Ask.Default == ""
	}
	for _, c := range t.Containers {
		for _, e := range c.Environment {
			field := "services." + c.Name + ".environment." + e.Name
			if e.Value == nil {
				used[e.Name] = true
				if variables[e.Name] == nil {
					v.Add(field, FieldInvalid, "Give it a value, or add it to the variables in deploykit.yaml.")
				}
				continue
			}
			names, ok := environmentRefs(*e.Value)
			if !ok {
				v.Add(field, FieldInvalid, "Write a variable as {reference}, and any other dollar sign as $$.", Params{"reference": Verbatim("${NAME}")})
			}
			for _, name := range names {
				if useMayBeEmpty(field, name) {
					v.Add(field, FieldInvalid, "Write {name} by name alone, with no value, since it may be left empty.", Params{"name": Verbatim(name)})
				}
			}
		}
	}
	for _, f := range t.Files {
		if !f.Rendered() {
			continue
		}
		for _, name := range fileRefs(f.Content) {
			if useMayBeEmpty(f.Path, name) {
				v.Add(f.Path, FieldInvalid, "Give {name} a default, or pass it in an environment instead, since it may be left empty.", Params{"name": Verbatim(name)})
			}
		}
	}
	for _, x := range t.Variables {
		if !used[x.Name] {
			v.Add("variables."+x.Name, FieldInvalid, "Remove this, or use it in an environment or a file in templates.")
		}
	}
}

func fileRefs(content []byte) []string {
	var names []string
	for _, m := range fileRefOrEscape.FindAllSubmatch(content, -1) {
		escaped := strings.HasPrefix(string(m[0]), "$$")
		if !escaped {
			names = append(names, string(m[1]))
		}
	}
	return names
}

func environmentRefs(s string) ([]string, bool) {
	var names []string
	rest := envRefOrEscape.ReplaceAllStringFunc(s, func(m string) string {
		if m != "$$" {
			names = append(names, m[len("${"):len(m)-len("}")])
		}
		return ""
	})
	return names, !strings.Contains(rest, "$")
}

func (t *Template) CompleteAnswers(given map[string]string) (map[string]string, error) {
	var v Invalid
	answers := map[string]string{}
	asked := map[string]bool{}
	for _, x := range t.Variables {
		if x.Ask == nil {
			continue
		}
		asked[x.Name] = true
		answer := given[x.Name]
		if answer == "" {
			answer = x.Ask.Default
		}
		if answer == "" {
			if !x.Ask.Optional {
				v.Add(x.Name, FieldRequired, "Enter a value.")
			}
			continue
		}
		if len(x.Ask.Options) > 0 && !x.Ask.hasOption(answer) {
			v.Add(x.Name, FieldInvalid, "Choose one of the options.")
		}
		x.Ask.validateAnswer(&v, x.Name, answer)
		answers[x.Name] = answer
	}
	for _, name := range slices.Sorted(maps.Keys(given)) {
		if !asked[name] {
			v.Add(name, FieldInvalid, "The app doesn't ask for this.")
		}
	}
	if err := v.Err(); err != nil {
		return nil, err
	}
	return answers, nil
}

func (q *TemplateQuestion) validateAnswer(v *Invalid, field, answer string) {
	v.MaxRunes(field, answer, MaxTemplateAnswerLen)
	switch q.Type {
	case QuestionEmail:
		v.Email(field, answer, "Enter an email address, like you@company.com.")
	case QuestionNumber:
		if !answerNumber.MatchString(answer) {
			v.Add(field, FieldInvalid, "Enter a number.")
		}
	}
}

func (t *Template) Publish(domains []AppDomain, ports []AppPort, on netip.Addr) (facts map[string]string, published []PortSpec) {
	facts = map[string]string{}
	for _, d := range domains {
		field := "domains." + d.Name
		facts[field+".url"], facts[field+".host"], facts[field+".scheme"] = d.URL(), d.Host, d.scheme()
	}
	for _, p := range ports {
		facts["ports."+p.Name+".port"] = strconv.Itoa(p.HostPort)
	}
	for _, x := range t.Domains {
		for _, d := range domains {
			if d.Name == x.Name && !d.ThroughProxy() {
				published = append(published, PortSpec{Container: x.Container, Port: x.Port, Protocol: ProtocolTCP, HostIP: on, HostPort: d.HostPort})
			}
		}
	}
	for _, x := range t.Ports {
		for _, p := range ports {
			if p.Name == x.Name {
				published = append(published, PortSpec{Container: x.Container, Port: x.Port, Protocol: x.Protocol, HostIP: on, HostPort: p.HostPort})
			}
		}
	}
	return facts, published
}

func (t *Template) DomainsThroughProxy(domains []AppDomain) []DomainSpec {
	var specs []DomainSpec
	for _, x := range t.Domains {
		for _, d := range domains {
			if d.Name == x.Name && d.ThroughProxy() {
				specs = append(specs, DomainSpec{Host: d.Host, Container: x.Container, Port: x.Port})
			}
		}
	}
	return specs
}

func (t *Template) NewValues(facts, answers, keptSecrets map[string]string) (values, secrets map[string]string) {
	values, secrets = map[string]string{}, map[string]string{}
	for _, x := range t.Variables {
		if x.From != "" {
			values[x.Name] = facts[x.From]
		}
		if x.Generate != nil {
			secret, kept := keptSecrets[x.Name]
			if !kept {
				secret = x.Generate.New()
			}
			values[x.Name], secrets[x.Name] = secret, secret
		}
		if answer, ok := answers[x.Name]; ok {
			values[x.Name] = answer
		}
	}
	return values, secrets
}

func (t *Template) Render(values map[string]string) *Template {
	rendered := *t
	rendered.Containers = slices.Clone(t.Containers)
	for i := range rendered.Containers {
		c := &rendered.Containers[i]
		var environment []TemplateEnv
		for _, e := range c.Environment {
			value, ok := values[e.Name]
			if e.Value != nil {
				value, ok = renderEnvironment(*e.Value, values), true
			}
			if ok {
				environment = append(environment, TemplateEnv{Name: e.Name, Value: &value})
			}
		}
		c.Environment = environment
	}
	rendered.Files = slices.Clone(t.Files)
	for i := range rendered.Files {
		if f := &rendered.Files[i]; f.Rendered() {
			f.Content = renderFile(f.Content, values)
		}
	}
	return &rendered
}

func renderEnvironment(s string, values map[string]string) string {
	return envRefOrEscape.ReplaceAllStringFunc(s, func(m string) string {
		if m == "$$" {
			return "$"
		}
		return values[m[len("${"):len(m)-len("}")]]
	})
}

func renderFile(content []byte, values map[string]string) []byte {
	return fileRefOrEscape.ReplaceAllFunc(content, func(m []byte) []byte {
		if ref, escaped := strings.CutPrefix(string(m), "$$"); escaped {
			return []byte("$" + ref)
		}
		return []byte(values[string(m[len("${"):len(m)-len("}")])])
	})
}

func (t *Template) validateStorage(v *Invalid) {
	mountedVolumes, mountedFiles := map[string]bool{}, map[string]bool{}
	for _, c := range t.Containers {
		field := "services." + c.Name + ".volumes"
		for _, m := range c.Mounts {
			mountedVolumes[m.Volume] = true
			mountedFiles[m.File] = true
			switch {
			case !path.IsAbs(m.Path) || path.Clean(m.Path) == "/":
				v.Add(field, FieldInvalid, "Mount each volume and file at a full path inside the container.")
			case m.Volume != "" && !slices.ContainsFunc(t.Volumes, func(x TemplateVolume) bool { return x.Name == m.Volume }):
				v.Add(field, FieldInvalid, "Add the volume {name} to the volumes in compose.yaml.", Params{"name": Verbatim(m.Volume)})
			case m.File != "" && !m.ReadOnly:
				v.Add(field, FieldInvalid, "Mount {path} read-only, with :ro at the end.", Params{"path": Verbatim(m.File)})
			case m.File != "" && !t.hasFile(m.File):
				v.Add(field, FieldInvalid, "Add the file {path}.", Params{"path": Verbatim(m.File)})
			}
		}
	}
	for _, x := range t.Volumes {
		validateKey(v, "volumes."+x.Name, x.Name)
		if strings.HasPrefix(x.Name, ReservedContainerPrefix) {
			v.Add("volumes."+x.Name, FieldInvalid, reservedName)
		}
		if !mountedVolumes[x.Name] {
			v.Add("volumes."+x.Name, FieldInvalid, "Remove this volume, or mount it in a service.")
		}
	}
	for _, f := range t.Files {
		if !isMounted(f.Path, mountedFiles) {
			v.Add(f.Path, FieldInvalid, "Remove this file, or mount it in a service.")
		}
	}
}

func (t *Template) hasFile(name string) bool {
	return slices.ContainsFunc(t.Files, func(f TemplateFile) bool {
		return f.Path == name || strings.HasPrefix(f.Path, name+"/")
	})
}

func isMounted(name string, mountedFiles map[string]bool) bool {
	for dir := name; dir != "."; dir = path.Dir(dir) {
		if mountedFiles[dir] {
			return true
		}
	}
	return false
}

func (t *Template) validateNext(v *Invalid) {
	for _, s := range t.Next {
		v.Required("next.title", s.Title, "Enter a title for each step.")
		if s.Open != "" && !slices.ContainsFunc(t.Domains, func(d TemplateDomain) bool { return d.Name == s.Open }) {
			v.Add("next.open", FieldInvalid, "Name one of the app's domains.")
		}
		for _, name := range s.Show {
			if !slices.ContainsFunc(t.Variables, func(x TemplateVariable) bool { return x.Name == name && x.Generate != nil }) {
				v.Add("next.show", FieldInvalid, "Name a variable that deploykit generates.")
			}
		}
	}
}
