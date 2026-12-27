package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/agentdist"
	"github.com/deploykitdev/deploykit/argon2"
	"github.com/deploykitdev/deploykit/catalog"
	"github.com/deploykitdev/deploykit/hetzner"
	"github.com/deploykitdev/deploykit/http"
	"github.com/deploykitdev/deploykit/multipass"
	"github.com/deploykitdev/deploykit/sqlite"
	"github.com/deploykitdev/deploykit/ssh"
	"github.com/deploykitdev/deploykit/ui"
	"github.com/deploykitdev/deploykit/wireguard"
	"github.com/deploykitdev/deploykit/ximage"
)

func keepTimeouts(*http.Server) {}

func runServe(ctx context.Context, args []string, getenv func(string) string, stderr io.Writer, limiter deploykit.RateLimiter, setTimeouts func(*http.Server)) error {
	fs := flag.NewFlagSet("deploykit serve", flag.ContinueOnError)
	fs.SetOutput(stderr)
	httpAddr := fs.String("http", envOr(getenv, "DEPLOYKIT_HTTP", ":8080"), "HTTP listen `address`")
	dataDir := addDataFlag(fs, getenv)
	keyFile := fs.String("key-file", getenv("DEPLOYKIT_KEY_FILE"), "app key `file`, which must exist (default: key in the data directory, made on first start)")
	insecureHTTPDefault, err := envBool(getenv, "DEPLOYKIT_INSECURE_HTTP", false)
	if err != nil {
		return err
	}
	insecureHTTP := fs.Bool("insecure-http", insecureHTTPDefault, "send the session cookie without Secure, so login works over plain HTTP (for trying deploykit out only)")
	allowSignupDefault, err := envBool(getenv, "DEPLOYKIT_ALLOW_SIGNUP", false)
	if err != nil {
		return err
	}
	allowSignup := fs.Bool("allow-signup", allowSignupDefault, "let anyone register, not only the first user")
	proxies, err := parsePrefixes(getenv("DEPLOYKIT_TRUSTED_PROXIES"))
	if err != nil {
		return fmt.Errorf("DEPLOYKIT_TRUSTED_PROXIES: %w", err)
	}
	fs.Var(proxies, "trusted-proxy", "reverse proxy `CIDR` or address whose X-Forwarded-For is believed, replacing the default of loopback and private ranges; repeat for several, or \"none\"")
	agentURL := fs.String("agent-url", getenv("DEPLOYKIT_AGENT_URL"), "`URL` servers reach deploykit at, for their agents to dial and installs to fetch from (default: none; an install then uses the dashboard's address)")
	agentDist := fs.String("agent-dist", getenv("DEPLOYKIT_AGENT_DIST"), "`directory` of agent builds to serve in place of the built-in ones: deploykit-agent-linux-amd64, deploykit-agent-linux-arm64 and a file version")
	agentReleaseURL := fs.String("agent-release-url", envOr(getenv, "DEPLOYKIT_AGENT_RELEASE_URL", "https://github.com/deploykitdev/deploykit/releases/download"), "`URL` of the agent's public builds, which installs fall back to")
	upgradeAgentsDefault, err := envBool(getenv, "DEPLOYKIT_UPGRADE_AGENTS", true)
	if err != nil {
		return err
	}
	upgradeAgents := fs.Bool("upgrade-agents", upgradeAgentsDefault, "upgrade servers' agents to deploykit's version on their own, one at a time")
	privateNetworkDefault, err := envBool(getenv, "DEPLOYKIT_PRIVATE_NETWORK", true)
	if err != nil {
		return err
	}
	privateNetwork := fs.Bool("private-network", privateNetworkDefault, "join each organization's servers with WireGuard tunnels, over UDP port "+strconv.Itoa(deploykit.NetworkPort)+", or one from 52000 up for each further server behind the same router; turning it off takes the tunnels down")
	networkObserver := fs.String("network-observer", envOr(getenv, "DEPLOYKIT_NETWORK_OBSERVER", ":"+strconv.Itoa(deploykit.ObserverPort)), "`[host]:port` where servers reach deploykit over UDP, to learn the addresses their routers give them; without a host it is the one their agents dial, and \"none\" turns it off")
	catalogURL := fs.String("catalog-url", envOr(getenv, "DEPLOYKIT_CATALOG_URL", catalog.DefaultURL), "`URL` of the app catalog, as a zip archive of its repository")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if err := checkAgentURL(*agentURL); err != nil {
		return fmt.Errorf("--agent-url: %w", err)
	}
	observerHost, observerPort, err := parseObserver(*networkObserver)
	if err != nil {
		return fmt.Errorf("--network-observer: %w", err)
	}

	logger := slog.New(slog.NewTextHandler(stderr, nil))

	if err := os.MkdirAll(*dataDir, 0o700); err != nil {
		return fmt.Errorf("create data directory: %w", err)
	}
	db := sqlite.NewDB(filepath.Join(*dataDir, "deploykit.db"))
	db.Logger = logger
	if err := db.Open(); err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer db.Close()

	keys, err := loadKeys(ctx, logger, getenv, *keyFile, *dataDir, sqlite.NewKeyService(db))
	if err != nil {
		return err
	}
	fileURLs, err := deploykit.NewFileURLSigner(keys.Derive("file URL")...)
	if err != nil {
		return fmt.Errorf("file URL signer: %w", err)
	}

	sealer, err := deploykit.NewSealer(keys, "connection credentials")
	if err != nil {
		return fmt.Errorf("credentials sealer: %w", err)
	}
	connections := sqlite.NewConnectionService(db, sealer)
	if n, err := connections.Reseal(ctx); err != nil {
		return fmt.Errorf("reseal credentials: %w", err)
	} else if n > 0 {
		logger.Info("resealed credentials under the current key", "connections", n, "key", keys.Current)
	}
	planSealer, err := deploykit.NewSealer(keys, "deployment plan")
	if err != nil {
		return fmt.Errorf("deployment plan sealer: %w", err)
	}
	deployments := sqlite.NewDeploymentService(db, planSealer)
	if n, err := deployments.Reseal(ctx); err != nil {
		return fmt.Errorf("reseal deployment plans: %w", err)
	} else if n > 0 {
		logger.Info("resealed deployment plans under the current key", "deployments", n, "key", keys.Current)
	}
	servers := sqlite.NewServerService(db)

	metrics := sqlite.NewMetricService(db)
	serverAgents := sqlite.NewServerAgentService(db)
	jobs := sqlite.NewJobService(db)
	agents := ssh.NewAgentService(keys, servers, serverAgents, jobs, metrics)
	agents.Version = version
	agents.URL = strings.TrimSuffix(*agentURL, "/")
	agents.ReleaseURL = *agentReleaseURL
	agents.Client = http.ClientKey
	agents.Logger = logger
	buildVersion, builds := agentdist.Builds()
	if *agentDist != "" {
		buildVersion, builds = agentdist.Read(os.DirFS(*agentDist))
	}
	switch {
	case builds == nil:
		logger.Warn("no agent builds, so servers can't be added; build deploykit after go generate ./agentdist, or give --agent-dist")
	case buildVersion != version:
		logger.Warn("the agent builds are of another version, so servers can't be added; build both as one version", "agents", buildVersion, "deploykit", version)
	default:
		agents.Builds = builds
	}
	serverApps := sqlite.NewServerAppService(db, planSealer)
	serverApps.PrivateNetwork = *privateNetwork
	sender := deploykit.NewServerSender(agents, serverApps)
	sender.Logger = logger
	agents.OnSession = sender.ServeSession
	if *privateNetwork && *networkObserver != noObserver {
		observer := wireguard.NewObserver(keys.Current.Derive("network observer"), observerPort, sender.RecordSighting)
		observer.Logger = logger
		if err := observer.Open(); err != nil {
			logger.Warn("two servers behind different routers may not find each other, since deploykit can't listen for them", "err", err)
		} else {
			defer observer.Close()
			serverApps.NetworkObserver = observer.ReachedAt(observerHost)
		}
	}
	if err := agents.Open(); err != nil {
		return fmt.Errorf("open agents: %w", err)
	}
	defer agents.Close()

	if *upgradeAgents && agents.Builds != nil {
		upgrader := deploykit.NewAgentUpgrader(version, agents, serverAgents, servers, jobs)
		upgrader.Logger = logger
		if err := upgrader.Open(); err != nil {
			return fmt.Errorf("open agent upgrader: %w", err)
		}
		defer upgrader.Close()
	}

	providers := []deploykit.Provider{hetzner.NewProvider()}
	if path := getenv("DEPLOYKIT_DEV_MULTIPASS"); path != "" {
		mp := multipass.NewProvider()
		mp.Path = path
		providers = append(providers, mp)
	}
	clouds := deploykit.NewClouds(deploykit.NewProviders(providers...), connections, servers, agents, sender)
	clouds.Logger = logger
	if err := clouds.Open(); err != nil {
		return fmt.Errorf("open clouds: %w", err)
	}
	defer clouds.Close()

	entries := catalog.NewCatalogService(*catalogURL, filepath.Join(*dataDir, "catalog.zip"))
	entries.Logger = logger
	if err := entries.Open(); err != nil {
		return fmt.Errorf("open catalog: %w", err)
	}
	defer entries.Close()
	apps := sqlite.NewAppService(db, planSealer)
	deployer := deploykit.NewDeployer(entries, apps, deployments, sender)

	users := sqlite.NewUserService(db)
	sessions := sqlite.NewSessionService(db)
	passwords := sqlite.NewPasswordService(db)
	organizations := sqlite.NewOrganizationService(db)
	hasher := argon2.NewHasher()
	tokens := sqlite.NewAccessTokenService(db)
	logins := deploykit.NewPasswordLogin(users, passwords, sessions, hasher, limiter)
	signups := deploykit.NewPasswordSignup(users, passwords, organizations, sessions, hasher, limiter)
	signups.Open = *allowSignup
	publicFiles := sqlite.NewPublicFileStorage(db, http.PublicFilesPath)
	privateFiles := sqlite.NewPrivateFileStorage(db, http.PrivateFilesPath, fileURLs)
	avatars := deploykit.NewAvatars(users, publicFiles, ximage.NewAvatarEncoder(), limiter)

	srv := http.NewServer(logger, sessions, tokens, sqlite.NewDeviceLoginService(db), logins, signups, users, logins, avatars, organizations, sqlite.NewMemberService(db), connections, servers, clouds, agents, metrics, jobs, entries, apps, deployments, deployer, limiter)
	setTimeouts(srv)
	srv.Addr = *httpAddr
	srv.InsecureHTTP = *insecureHTTP
	srv.UI = ui.Dist()
	srv.TrustedProxies = proxies.prefixes
	srv.PublicFiles = publicFiles
	srv.PrivateFiles = privateFiles
	srv.FileURLSigner = fileURLs
	srv.AgentHandler = agents.Handler()
	srv.AgentURL = agents.URL
	srv.AgentVersion = version
	if proxies.isDefault {
		// Clients may share the private ranges with the proxy, so only
		// the entry the proxy wrote is believed.
		srv.ProxyHops = 1
	}
	if *insecureHTTP {
		logger.Warn("insecure HTTP: the session cookie travels without Secure, so anyone on the network can read it and act as the user; put deploykit behind HTTPS for real use")
	}
	if err := srv.Open(); err != nil {
		return fmt.Errorf("open http server: %w", err)
	}
	defer srv.Close()

	logger.Info("listening", "url", srv.URL())
	<-ctx.Done()
	return nil
}

const noObserver = "none"

func parseObserver(s string) (host string, port uint16, err error) {
	if s == noObserver {
		return "", 0, nil
	}
	host, number, err := net.SplitHostPort(s)
	n, portErr := strconv.ParseUint(number, 10, 16)
	if err != nil || portErr != nil {
		return "", 0, fmt.Errorf("want a port with or without a host, such as :%d or deploykit.example.com:%d, or none, not %q", deploykit.ObserverPort, deploykit.ObserverPort, s)
	}
	if address, err := netip.ParseAddr(host); err == nil && address.IsUnspecified() {
		return "", 0, fmt.Errorf("servers can't reach deploykit at %s; leave the host out to use the one their agents dial, as in :%s", host, number)
	}
	return host, uint16(n), nil
}

func checkAgentURL(s string) error {
	if s == "" {
		return nil
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil ||
		strings.Trim(u.Path, "/") != "" || u.RawQuery != "" || u.Fragment != "" || strings.ContainsAny(s, "'\"` \t\n\\$") {
		return fmt.Errorf("want http:// or https:// and a host, such as https://deploykit.example.com, not %q", s)
	}
	return nil
}

// defaultTrustedProxies are where a reverse proxy usually runs: on the
// same host, or on a private network in front of it. Only one hop of
// X-Forwarded-For is read from them, so a client behind the proxy can't
// pass a forged entry through it; one that reaches deploykit from these
// ranges without a proxy, directly or through NAT, can still pick its
// own address for the per-client limits.
var defaultTrustedProxies = []netip.Prefix{
	netip.MustParsePrefix("127.0.0.0/8"),
	netip.MustParsePrefix("::1/128"),
	netip.MustParsePrefix("10.0.0.0/8"),
	netip.MustParsePrefix("172.16.0.0/12"),
	netip.MustParsePrefix("192.168.0.0/16"),
	netip.MustParsePrefix("fc00::/7"),
}

// prefixesFlag is a repeatable flag of CIDR prefixes or bare addresses,
// or "none". Its first use on the command line replaces the default from
// the environment, so a flag beats its env var.
type prefixesFlag struct {
	prefixes  []netip.Prefix
	set       bool
	isDefault bool
}

// parsePrefixes parses a comma-separated list for prefixesFlag's default.
// An empty list means defaultTrustedProxies; "none" means none.
func parsePrefixes(list string) (*prefixesFlag, error) {
	f := &prefixesFlag{}
	switch strings.TrimSpace(list) {
	case "":
		f.prefixes, f.isDefault = slices.Clone(defaultTrustedProxies), true
		return f, nil
	case "none":
		return f, nil
	}
	for s := range strings.SplitSeq(list, ",") {
		if s = strings.TrimSpace(s); s == "" {
			continue
		}
		p, err := parsePrefix(s)
		if err != nil {
			return nil, err
		}
		f.prefixes = append(f.prefixes, p)
	}
	return f, nil
}

func (f *prefixesFlag) String() string {
	if f == nil {
		return ""
	}
	s := make([]string, len(f.prefixes))
	for i, p := range f.prefixes {
		s[i] = p.String()
	}
	return strings.Join(s, ",")
}

func (f *prefixesFlag) Set(s string) error {
	if !f.set {
		f.prefixes, f.set, f.isDefault = nil, true, false
	}
	if s == "none" {
		f.prefixes = nil
		return nil
	}
	p, err := parsePrefix(s)
	if err != nil {
		return err
	}
	f.prefixes = append(f.prefixes, p)
	return nil
}

// parsePrefix parses a CIDR prefix, or an address as a prefix of just
// itself.
func parsePrefix(s string) (netip.Prefix, error) {
	if strings.Contains(s, "/") {
		p, err := netip.ParsePrefix(s)
		if err != nil {
			return netip.Prefix{}, fmt.Errorf("invalid CIDR %q", s)
		}
		if a := p.Addr(); a.Is4In6() && p.Bits() >= 96 {
			// Peers are compared unmapped, so the prefix must be too.
			p = netip.PrefixFrom(a.Unmap(), p.Bits()-96)
		}
		return p.Masked(), nil
	}
	addr, err := netip.ParseAddr(s)
	if err != nil {
		return netip.Prefix{}, fmt.Errorf("invalid address %q", s)
	}
	addr = addr.Unmap()
	return netip.PrefixFrom(addr, addr.BitLen()), nil
}
