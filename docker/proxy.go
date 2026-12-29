package docker

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/containerd/errdefs"
	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"

	"github.com/deploykitdev/deploykit"
)

const (
	labelProxy = "deploykit.dev/proxy"

	caddyImage = "caddy:2.11.9"
	caddyAdmin = "unix//run/caddy-admin.sock"
	caddyData  = "/data"

	upstreamsDir = caddyData + "/upstreams"
	savedConfig  = caddyData + "/caddy.json"

	keepWaitingConnectionsOnReload = "net.ipv4.tcp_migrate_req"

	httpPort  = 80
	httpsPort = 443

	proxyStopTimeout       = 10 * time.Second
	proxyLoadTimeout       = 30 * time.Second
	keepWebSocketsOnReload = 24 * time.Hour

	shortIDLen = 12
)

type Proxy struct {
	Name      string
	HTTPPort  int
	HTTPSPort int

	engine *Engine
}

var _ deploykit.ProxyEngine = (*Proxy)(nil)

func NewProxy(engine *Engine) *Proxy {
	return &Proxy{Name: "deploykit-proxy", HTTPPort: httpPort, HTTPSPort: httpsPort, engine: engine}
}

// Docker before 28 knows no gateway priority and takes the network whose name sorts first (seen with 27.5.1, and an
// app's begins with "app_").
func (p *Proxy) networkName() string { return "0-" + p.Name }

func (p *Proxy) labelled() client.Filters {
	return client.Filters{}.Add("label", labelProxy+"="+p.Name)
}

func (p *Proxy) FindProxy(ctx context.Context) (*deploykit.ProxyContainer, error) {
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	x, err := p.find(ctx)
	if err != nil || x == nil {
		return nil, err
	}
	if x.State == nil || x.Config == nil || x.NetworkSettings == nil {
		return nil, fmt.Errorf("container %s: docker left out its state", x.ID)
	}
	found := &deploykit.ProxyContainer{
		ID:        x.ID,
		StartedAt: parseTime(x.State.StartedAt),
		Up:        x.State.Status == container.StateRunning || x.State.Status == container.StateRestarting,
		Outdated:  x.Config.Labels[labelHash] != p.hash() || x.NetworkSettings.Networks[p.networkName()] == nil,
	}
	for name := range x.NetworkSettings.Networks {
		if id, err := deploykit.ParseID[deploykit.App](name); err == nil {
			found.AppNetworks = append(found.AppNetworks, id)
		}
	}
	return found, nil
}

func (p *Proxy) find(ctx context.Context) (*container.InspectResponse, error) {
	list, err := p.engine.docker.ContainerList(ctx, client.ContainerListOptions{All: true, Filters: p.labelled()})
	if err != nil {
		return nil, fmt.Errorf("find the proxy: %w", err)
	}
	if len(list.Items) == 0 {
		return nil, nil
	}
	res, err := p.engine.docker.ContainerInspect(ctx, list.Items[0].ID, client.ContainerInspectOptions{})
	if errdefs.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("inspect the proxy: %w", err)
	}
	return &res.Container, nil
}

func (p *Proxy) PullProxy(ctx context.Context) error { return p.engine.PullImage(ctx, caddyImage) }

func (p *Proxy) config() (*container.Config, *container.HostConfig) {
	exposed, bindings := network.PortSet{}, network.PortMap{}
	for port, hostPort := range map[int]int{httpPort: p.HTTPPort, httpsPort: p.HTTPSPort} {
		inside := network.MustParsePort(strconv.Itoa(port) + "/tcp")
		exposed[inside] = struct{}{}
		bindings[inside] = []network.PortBinding{{HostPort: strconv.Itoa(hostPort)}}
	}
	config := &container.Config{
		Image:        caddyImage,
		Cmd:          []string{"sh", "-c", runScript},
		Env:          []string{"CADDY_ADMIN=" + caddyAdmin, "XDG_DATA_HOME=" + caddyData},
		ExposedPorts: exposed,
	}
	hostConfig := newHostConfig(&deploykit.TemplateContainer{})
	hostConfig.PortBindings = bindings
	hostConfig.Mounts = []mount.Mount{{Type: mount.TypeVolume, Source: p.Name, Target: caddyData}}
	hostConfig.NetworkMode = container.NetworkMode(p.networkName())
	hostConfig.CapDrop = []string{"ALL"}
	hostConfig.CapAdd = []string{"NET_BIND_SERVICE"}
	hostConfig.SecurityOpt = []string{"no-new-privileges"}
	return config, hostConfig
}

func (p *Proxy) hash() string {
	config, hostConfig := p.config()
	b, err := json.Marshal([]any{config, hostConfig})
	if err != nil {
		panic("proxy hash: " + err.Error())
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:8])
}

func (p *Proxy) CreateProxy(ctx context.Context) error {
	ctx, cancel := finishing(ctx)
	defer cancel()
	labels := map[string]string{labelProxy: p.Name}
	if err := p.createNetwork(ctx, labels); err != nil {
		return err
	}
	if _, err := p.engine.docker.VolumeCreate(ctx, client.VolumeCreateOptions{Name: p.Name, Labels: labels}); err != nil {
		return refusal(err)
	}
	config, hostConfig := p.config()
	config.Labels = map[string]string{labelProxy: p.Name, labelHash: p.hash()}
	info, err := p.engine.docker.Info(ctx, client.InfoOptions{})
	if err != nil {
		return refusal(err)
	}
	if canMigrateRequests(info.Info.KernelVersion) {
		hostConfig.Sysctls = map[string]string{keepWaitingConnectionsOnReload: "1"}
	}
	_, err = p.engine.docker.ContainerCreate(ctx, client.ContainerCreateOptions{
		Name:       p.Name,
		Config:     config,
		HostConfig: hostConfig,
		NetworkingConfig: &network.NetworkingConfig{EndpointsConfig: map[string]*network.EndpointSettings{
			p.networkName(): {GwPriority: 1},
		}},
	})
	return refusal(err)
}

// Linux 5.14 added it: https://www.kernel.org/doc/html/latest/networking/ip-sysctl.html
func canMigrateRequests(kernelVersion string) bool {
	var major, minor int
	fmt.Sscanf(kernelVersion, "%d.%d", &major, &minor)
	return major > 5 || major == 5 && minor >= 14
}

func (p *Proxy) createNetwork(ctx context.Context, labels map[string]string) error {
	withIPv6 := true
	err := p.engine.createNetwork(ctx, p.networkName(), client.NetworkCreateOptions{Labels: labels, EnableIPv6: &withIPv6})
	// Docker makes no IPv6 network where the kernel has IPv6 off, and before 27 none without address pools set up for it.
	if isRefusal(err) {
		return p.engine.createNetwork(ctx, p.networkName(), client.NetworkCreateOptions{Labels: labels})
	}
	return err
}

func (p *Proxy) StartProxy(ctx context.Context) error {
	ctx, cancel := finishing(ctx)
	defer cancel()
	x, err := p.mustFind(ctx)
	if err != nil {
		return err
	}
	_, err = p.engine.docker.ContainerStart(ctx, x.ID, client.ContainerStartOptions{})
	return refusal(err)
}

func (p *Proxy) mustFind(ctx context.Context) (*container.InspectResponse, error) {
	x, err := p.find(ctx)
	if err == nil && x == nil {
		return nil, &deploykit.AppProblem{Code: deploykit.ProblemContainerGone}
	}
	return x, err
}

func (p *Proxy) DeleteProxyButItsCertificates(ctx context.Context) error {
	ctx, cancel := finishing(ctx)
	defer cancel()
	x, err := p.find(ctx)
	if err != nil {
		return err
	}
	if x != nil {
		seconds := int(proxyStopTimeout.Seconds())
		if _, err := p.engine.docker.ContainerStop(ctx, x.ID, client.ContainerStopOptions{Timeout: &seconds}); ignoreNotFound(err) != nil {
			return refusal(err)
		}
		if _, err := p.engine.docker.ContainerRemove(ctx, x.ID, client.ContainerRemoveOptions{RemoveVolumes: true, Force: true}); ignoreNotFound(err) != nil {
			return refusal(err)
		}
	}
	list, err := p.engine.docker.NetworkList(ctx, client.NetworkListOptions{Filters: p.labelled()})
	if err != nil {
		return fmt.Errorf("find the proxy's network: %w", err)
	}
	for _, n := range list.Items {
		if _, err := p.engine.docker.NetworkRemove(ctx, n.ID, client.NetworkRemoveOptions{}); ignoreNotFound(err) != nil {
			return refusal(err)
		}
	}
	return nil
}

func (p *Proxy) JoinAppNetwork(ctx context.Context, id deploykit.AppID) error {
	ctx, cancel := finishing(ctx)
	defer cancel()
	x, err := p.mustFind(ctx)
	if err != nil {
		return err
	}
	_, err = p.engine.docker.NetworkConnect(ctx, networkName(id), client.NetworkConnectOptions{Container: x.ID})
	appHasNoNetworkYet := errdefs.IsNotFound(err)
	if appHasNoNetworkYet {
		return nil
	}
	return refusal(err)
}

func (p *Proxy) LeaveAppNetwork(ctx context.Context, id deploykit.AppID) error {
	ctx, cancel := finishing(ctx)
	defer cancel()
	x, err := p.mustFind(ctx)
	if err != nil {
		return err
	}
	_, err = p.engine.docker.NetworkDisconnect(ctx, networkName(id), client.NetworkDisconnectOptions{Container: x.ID, Force: true})
	return refusal(ignoreNotFound(err))
}

func (p *Proxy) LoadRoutes(ctx context.Context, routes []deploykit.Route) error {
	ctx, cancel := finishing(ctx)
	defer cancel()
	ctx, cancelLoad := context.WithTimeout(ctx, proxyLoadTimeout)
	defer cancelLoad()
	config, err := json.Marshal(newCaddyConfig(routes))
	if err != nil {
		return err
	}
	addresses := map[string]string{}
	for _, r := range routes {
		addresses[r.Host] = dialAddress(r)
	}
	return p.load(ctx, config, addresses)
}

// Caddy reads a {file.*} placeholder on every request, and leaves its listeners alone when it is given the config it
// has. Any other config makes it close HTTP/1 connections whose first request it is still reading.
const loadScript = `set -e
exec 9>/dev/shm/load.lock
flock 9
rm -rf /dev/shm/next
mkdir -p /dev/shm/next ` + upstreamsDir + `
tar -xf - -C /dev/shm/next
cd /dev/shm/next/upstreams
save() {
	cp "$1" ` + caddyData + `/saving
	mv -f ` + caddyData + `/saving "$2"
}
for host in *; do
	[ -e "` + upstreamsDir + `/$host" ] || save "$host" "` + upstreamsDir + `/$host"
done
caddy reload --config ../caddy.json --address "$CADDY_ADMIN"
cmp -s ../caddy.json ` + savedConfig + ` || save ../caddy.json ` + savedConfig + `
for host in *; do
	read -r wanted <"$host"
	read -r saved <"` + upstreamsDir + `/$host" || saved=
	[ "$wanted" = "$saved" ] || save "$host" "` + upstreamsDir + `/$host"
done
for saved in ` + upstreamsDir + `/*; do
	[ -e "${saved##*/}" ] || rm "$saved"
done`

const runScript = `caddy validate --config ` + savedConfig + ` && exec caddy run --config ` + savedConfig + `
exec caddy run`

func (p *Proxy) load(ctx context.Context, config []byte, addresses map[string]string) error {
	x, err := p.mustFind(ctx)
	if err != nil {
		return err
	}
	archive, err := newLoadArchive(config, addresses)
	if err != nil {
		return err
	}
	exec, err := p.engine.docker.ExecCreate(ctx, x.ID, client.ExecCreateOptions{
		Cmd:          []string{"sh", "-c", loadScript},
		AttachStdin:  true,
		AttachStderr: true,
	})
	if err != nil {
		return refusal(err)
	}
	said, err := p.converse(ctx, exec.ID, archive)
	if err != nil {
		return fmt.Errorf("load the proxy's config: %w", err)
	}
	ended, err := p.engine.docker.ExecInspect(ctx, exec.ID, client.ExecInspectOptions{})
	if err != nil {
		return refusal(err)
	}
	if ended.ExitCode != 0 {
		return &deploykit.AppProblem{Code: deploykit.ProblemRefused, Detail: lastLine(said)}
	}
	return nil
}

func newLoadArchive(config []byte, addresses map[string]string) ([]byte, error) {
	var b bytes.Buffer
	w := tar.NewWriter(&b)
	add := func(name string, content []byte) error {
		err := w.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(content))})
		if err != nil {
			return err
		}
		_, err = w.Write(content)
		return err
	}
	for host, address := range addresses {
		if err := add("upstreams/"+host, []byte(address+"\n")); err != nil {
			return nil, err
		}
	}
	if err := add("caddy.json", config); err != nil {
		return nil, err
	}
	err := w.Close()
	return b.Bytes(), err
}

func (p *Proxy) converse(ctx context.Context, execID string, stdin []byte) (stderr string, err error) {
	attached, err := p.engine.docker.ExecAttach(ctx, execID, client.ExecAttachOptions{})
	if err != nil {
		return "", err
	}
	defer attached.Close()
	stop := context.AfterFunc(ctx, attached.Close)
	defer stop()
	if _, err := attached.Conn.Write(stdin); err != nil {
		return "", err
	}
	if err := attached.CloseWrite(); err != nil {
		return "", err
	}
	var said bytes.Buffer
	_, err = stdcopy.StdCopy(io.Discard, &said, attached.Reader)
	return said.String(), errors.Join(err, ctx.Err())
}

func lastLine(s string) string {
	s = strings.TrimSpace(s)
	return s[strings.LastIndexByte(s, '\n')+1:]
}

type caddyConfig struct {
	Admin caddyAdminConfig `json:"admin"`
	Apps  struct {
		HTTP struct {
			Servers map[string]caddyServer `json:"servers"`
		} `json:"http"`
	} `json:"apps"`
}

type caddyAdminConfig struct {
	Listen string             `json:"listen"`
	Config caddyPersistConfig `json:"config"`
}

type caddyPersistConfig struct {
	Persist bool `json:"persist"`
}

type caddyServer struct {
	Listen         []string       `json:"listen"`
	AutomaticHTTPS caddyAutoHTTPS `json:"automatic_https"`
	Routes         []caddyRoute   `json:"routes"`
}

type caddyAutoHTTPS struct {
	Disable bool `json:"disable"`
}

type caddyRoute struct {
	Match    []caddyMatch   `json:"match,omitempty"`
	Handle   []caddyHandler `json:"handle"`
	Terminal bool           `json:"terminal,omitempty"`
}

type caddyMatch struct {
	Host []string `json:"host"`
}

type caddyHandler struct {
	Handler    string          `json:"handler"`
	Upstreams  []caddyUpstream `json:"upstreams,omitempty"`
	StatusCode int             `json:"status_code,omitempty"`

	StreamCloseDelay time.Duration `json:"stream_close_delay,omitempty"`
}

type caddyUpstream struct {
	Dial string `json:"dial"`
}

func newCaddyConfig(routes []deploykit.Route) *caddyConfig {
	server := caddyServer{Listen: []string{":" + strconv.Itoa(httpPort)}, AutomaticHTTPS: caddyAutoHTTPS{Disable: true}}
	for _, r := range routes {
		server.Routes = append(server.Routes, caddyRoute{
			Match: []caddyMatch{{Host: []string{r.Host}}},
			Handle: []caddyHandler{{
				Handler:          "reverse_proxy",
				Upstreams:        []caddyUpstream{{Dial: "{file." + upstreamsDir + "/" + r.Host + "}"}},
				StreamCloseDelay: keepWebSocketsOnReload,
			}},
			Terminal: true,
		})
	}
	unknownHost := caddyRoute{Handle: []caddyHandler{{Handler: "static_response", StatusCode: 404}}}
	server.Routes = append(server.Routes, unknownHost)
	config := &caddyConfig{Admin: caddyAdminConfig{Listen: caddyAdmin}}
	config.Apps.HTTP.Servers = map[string]caddyServer{"apps": server}
	return config
}

// On a network of its own making Docker answers to the first 12 characters of a container's ID. Its full name can be
// longer than the 63 characters DNS allows a label.
func dialAddress(r deploykit.Route) string {
	if r.LeadsNowhere() {
		return ""
	}
	return net.JoinHostPort(r.ContainerID[:min(shortIDLen, len(r.ContainerID))], strconv.Itoa(r.Port))
}
