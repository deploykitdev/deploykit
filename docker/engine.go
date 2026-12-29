package docker

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/containerd/errdefs"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/events"
	"github.com/moby/moby/api/types/jsonstream"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"
	"github.com/moby/moby/client/pkg/versions"

	"github.com/deploykitdev/deploykit"
)

const (
	labelApp        = "deploykit.dev/app"
	labelDeployment = "deploykit.dev/deployment"
	labelContainer  = "deploykit.dev/container"
	labelHash       = "deploykit.dev/hash"

	logDriver   = "local"
	maxLogSize  = "10m"
	maxLogFiles = "3"

	pingTimeout   = 10 * time.Second
	readTimeout   = time.Minute
	changeTimeout = 2 * time.Minute

	maxReaders = 4

	// Docker 29 picks a free network of the size asked for. An older one
	// takes 0.0.0.0 as the address, and nothing starts on such a network.
	picksNetworkOfSizeSince = "1.52"
)

var anyNetworkFor253Containers = netip.MustParsePrefix("0.0.0.0/24")

type Engine struct {
	Logins    *Logins
	PullStall time.Duration

	host     string
	filesDir string
	docker   *client.Client
	readers  chan struct{}
}

var _ deploykit.ContainerEngine = (*Engine)(nil)

func NewEngine(host, filesDir string) *Engine {
	return &Engine{host: host, filesDir: filesDir, PullStall: 5 * time.Minute, readers: make(chan struct{}, maxReaders)}
}

func (e *Engine) Open() error {
	docker, err := e.connect()
	if err != nil {
		return err
	}
	e.docker = docker
	return nil
}

func (e *Engine) connect() (*client.Client, error) {
	docker, err := client.New(client.WithHost(e.host))
	if err != nil {
		return nil, fmt.Errorf("docker: %w", err)
	}
	return docker, nil
}

func (e *Engine) Ping(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, pingTimeout)
	defer cancel()
	if _, err := e.docker.Ping(ctx, client.PingOptions{NegotiateAPIVersion: true}); err != nil {
		return fmt.Errorf("docker: %w", err)
	}
	return nil
}

func (e *Engine) Version(ctx context.Context) (string, error) {
	// A moby client's first call locks out all others, whatever their
	// deadline, until Docker answers it.
	docker, err := e.connect()
	if err != nil {
		return "", err
	}
	defer docker.Close()
	v, err := docker.ServerVersion(ctx, client.ServerVersionOptions{})
	if err != nil {
		return "", fmt.Errorf("docker: %w", err)
	}
	return v.Version, nil
}

func (e *Engine) Close() error {
	if e.docker == nil {
		return nil
	}
	return e.docker.Close()
}

func (e *Engine) FindContainers(ctx context.Context, id deploykit.AppID) ([]*deploykit.Container, error) {
	if id.IsZero() {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	select {
	case e.readers <- struct{}{}:
		defer func() { <-e.readers }()
	case <-ctx.Done():
		return nil, fmt.Errorf("wait to list containers: %w", ctx.Err())
	}
	gone := map[string]bool{}
	for {
		found, newlyGone, err := e.look(ctx, id, gone)
		if err != nil || len(newlyGone) == 0 {
			return found, err
		}
		for _, id := range newlyGone {
			gone[id] = true
		}
	}
}

func (e *Engine) look(ctx context.Context, id deploykit.AppID, gone map[string]bool) (found []*deploykit.Container, newlyGone []string, err error) {
	list, err := e.docker.ContainerList(ctx, client.ContainerListOptions{All: true, Filters: labelled(id)})
	if err != nil {
		return nil, nil, fmt.Errorf("list containers: %w", err)
	}
	for _, x := range list.Items {
		c, err := e.inspect(ctx, x.ID)
		switch {
		case errdefs.IsNotFound(err) && gone[x.ID]:
		case errdefs.IsNotFound(err):
			newlyGone = append(newlyGone, x.ID)
		case err != nil:
			return nil, nil, err
		default:
			found = append(found, c)
		}
	}
	return found, newlyGone, nil
}

func labelled(id deploykit.AppID) client.Filters {
	return client.Filters{}.Add("label", labelApp+"="+id.String())
}

func (e *Engine) inspect(ctx context.Context, idOrName string) (*deploykit.Container, error) {
	res, err := e.docker.ContainerInspect(ctx, idOrName, client.ContainerInspectOptions{})
	if err != nil {
		return nil, fmt.Errorf("inspect container: %w", err)
	}
	return newContainer(&res.Container)
}

func newContainer(x *container.InspectResponse) (*deploykit.Container, error) {
	if x.State == nil || x.Config == nil {
		return nil, fmt.Errorf("container %s: docker left out its state", x.ID)
	}
	labels := x.Config.Labels
	appID, err := deploykit.ParseID[deploykit.App](labels[labelApp])
	if err != nil {
		return nil, fmt.Errorf("container %s: label %s: %w", x.ID, labelApp, err)
	}
	deploymentID, err := deploykit.ParseID[deploykit.Deployment](labels[labelDeployment])
	if err != nil {
		return nil, fmt.Errorf("container %s: label %s: %w", x.ID, labelDeployment, err)
	}
	c := &deploykit.Container{
		ID:           x.ID,
		AppID:        appID,
		DeploymentID: deploymentID,
		Name:         labels[labelContainer],
		Hash:         labels[labelHash],
		Status:       statusOf(x.State),
		OutOfMemory:  x.State.OOMKilled,
		Restarts:     x.RestartCount,
		StartedAt:    parseTime(x.State.StartedAt),
		CreatedAt:    parseTime(x.Created),
	}
	if x.HostConfig != nil {
		c.Ports, c.Volumes = heldPorts(x.HostConfig), writtenVolumes(appID, x.HostConfig)
	}
	if c.Status == deploykit.ContainerExited || c.Status == deploykit.ContainerRestarting {
		c.ExitCode = &x.State.ExitCode
	}
	return c, nil
}

func heldPorts(x *container.HostConfig) []deploykit.PortSpec {
	var held []deploykit.PortSpec
	for port, bindings := range x.PortBindings {
		for _, b := range bindings {
			if hostPort, err := strconv.Atoi(b.HostPort); err == nil {
				held = append(held, deploykit.PortSpec{Port: int(port.Num()), Protocol: deploykit.Protocol(port.Proto()), HostIP: b.HostIP, HostPort: hostPort})
			}
		}
	}
	return held
}

func writtenVolumes(id deploykit.AppID, x *container.HostConfig) []string {
	var names []string
	for _, m := range x.Mounts {
		if m.Type == mount.TypeVolume && !m.ReadOnly {
			names = append(names, strings.TrimPrefix(m.Source, volumeName(id, "")))
		}
	}
	return names
}

func statusOf(s *container.State) deploykit.ContainerStatus {
	switch s.Status {
	case container.StateCreated:
		return deploykit.ContainerCreated
	case container.StateRestarting:
		return deploykit.ContainerRestarting
	case container.StatePaused:
		return deploykit.ContainerUnhealthy
	case container.StateRunning:
		if s.Health == nil {
			return deploykit.ContainerRunning
		}
		switch s.Health.Status {
		case container.Starting:
			return deploykit.ContainerStarting
		case container.Healthy:
			return deploykit.ContainerHealthy
		case container.Unhealthy:
			return deploykit.ContainerUnhealthy
		}
		return deploykit.ContainerRunning
	}
	return deploykit.ContainerExited
}

func parseTime(s string) time.Time {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return time.Time{}
	}
	return t.UTC()
}

func (e *Engine) WatchContainers(ctx context.Context, changed func(deploykit.AppID)) error {
	stream := e.docker.Events(ctx, client.EventsListOptions{Filters: client.Filters{}.
		Add("type", string(events.ContainerEventType)).
		Add("label", labelApp).
		Add("event", string(events.ActionStart), string(events.ActionDie), string(events.ActionDestroy), string(events.ActionHealthStatus))})
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case err := <-stream.Err:
			return err
		case m := <-stream.Messages:
			if id, err := deploykit.ParseID[deploykit.App](m.Actor.Attributes[labelApp]); err == nil {
				changed(id)
			}
		}
	}
}

func (e *Engine) PullImage(ctx context.Context, image string) error {
	_, err := e.docker.ImageInspect(ctx, image)
	if err == nil {
		return nil
	}
	if !errdefs.IsNotFound(err) {
		return refusal(err)
	}
	pulling, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	stalled := time.AfterFunc(e.PullStall, func() {
		stop(&deploykit.AppProblem{Code: deploykit.ProblemPullFailed, Detail: fmt.Sprintf("no progress for %s", e.PullStall)})
	})
	defer stalled.Stop()
	err = e.pull(pulling, image, func() { stalled.Reset(e.PullStall) })
	if cause := context.Cause(pulling); err != nil && isRefusal(cause) {
		return cause
	}
	return pullRefusal(err)
}

func (e *Engine) pull(ctx context.Context, image string, progressed func()) error {
	pull, err := e.docker.ImagePull(ctx, image, client.ImagePullOptions{RegistryAuth: e.Logins.forImage(image)})
	if err != nil {
		return err
	}
	defer pull.Close()
	last := map[string]string{}
	for m, err := range pull.JSONMessages(ctx) {
		if err != nil {
			return err
		}
		if m.Error != nil {
			return m.Error
		}
		said := m.Status
		if m.Progress != nil {
			said += fmt.Sprint(" ", m.Progress.Current)
		}
		if last[m.ID] != said {
			last[m.ID] = said
			progressed()
		}
	}
	return ctx.Err()
}

func finishing(ctx context.Context) (context.Context, context.CancelFunc) {
	if ctx.Err() != nil {
		return ctx, func() {}
	}
	return context.WithTimeout(context.WithoutCancel(ctx), changeTimeout)
}

func (e *Engine) CreateContainer(ctx context.Context, app *deploykit.AppSpec, name string) (*deploykit.Container, error) {
	ctx, cancel := finishing(ctx)
	defer cancel()
	c := app.Container(name)
	if c == nil {
		return nil, fmt.Errorf("the app has no container %s", name)
	}
	labels := map[string]string{labelApp: app.AppID.String()}
	if err := e.createAppNetwork(ctx, app.AppID); err != nil {
		return nil, err
	}
	for _, m := range c.Mounts {
		if m.Volume == "" {
			continue
		}
		if _, err := e.docker.VolumeCreate(ctx, client.VolumeCreateOptions{Name: volumeName(app.AppID, m.Volume), Labels: labels}); err != nil {
			return nil, refusal(err)
		}
	}

	hash := app.ContainerHash(c)
	fullName := containerName(app.AppID, name, hash)
	mounts, err := e.writeMounts(app, c, fullName)
	if err != nil {
		return nil, errors.Join(&deploykit.AppProblem{Code: deploykit.ProblemRefused, Detail: err.Error()}, e.deleteFiles(fullName))
	}
	config := newConfig(c)
	config.Labels = map[string]string{
		labelApp:        app.AppID.String(),
		labelDeployment: app.DeploymentID.String(),
		labelContainer:  name,
		labelHash:       hash,
	}
	hostConfig := newHostConfig(c)
	hostConfig.Mounts = mounts
	hostConfig.NetworkMode = container.NetworkMode(networkName(app.AppID))
	if config.ExposedPorts, hostConfig.PortBindings, err = publish(app.PortsOf(name)); err != nil {
		return nil, err
	}
	created, err := e.docker.ContainerCreate(ctx, client.ContainerCreateOptions{
		Name:       fullName,
		Config:     config,
		HostConfig: hostConfig,
		NetworkingConfig: &network.NetworkingConfig{EndpointsConfig: map[string]*network.EndpointSettings{
			networkName(app.AppID): endpoint(name),
		}},
	})
	if errdefs.IsConflict(err) {
		return e.inspect(ctx, fullName)
	}
	if err != nil {
		if err := refusal(err); isRefusal(err) {
			return nil, errors.Join(err, e.deleteFiles(fullName))
		}
		return nil, err
	}
	return e.inspect(ctx, created.ID)
}

func containerName(id deploykit.AppID, name, hash string) string {
	return name + "-" + id.String() + "-" + hash
}

func networkName(id deploykit.AppID) string { return id.String() }

func volumeName(id deploykit.AppID, name string) string { return id.String() + "-" + name }

func (e *Engine) createAppNetwork(ctx context.Context, id deploykit.AppID) error {
	return e.createNetwork(ctx, networkName(id), client.NetworkCreateOptions{Labels: map[string]string{labelApp: id.String()}})
}

func (e *Engine) createNetwork(ctx context.Context, name string, options client.NetworkCreateOptions) error {
	_, err := e.docker.NetworkInspect(ctx, name, client.NetworkInspectOptions{})
	if err == nil || !errdefs.IsNotFound(err) {
		return refusal(err)
	}
	// A moby client keeps the version it first met, and Docker may have been
	// upgraded since.
	now, err := e.docker.Ping(ctx, client.PingOptions{})
	if err != nil {
		return refusal(err)
	}
	options.Driver = "bridge"
	if versions.GreaterThanOrEqualTo(now.APIVersion, picksNetworkOfSizeSince) {
		small := options
		small.IPAM = &network.IPAM{Config: []network.IPAMConfig{{Subnet: anyNetworkFor253Containers}}}
		_, err := e.docker.NetworkCreate(ctx, name, small)
		smallerPoolsOrFull := errdefs.IsInvalidArgument(err)
		if !smallerPoolsOrFull {
			return refusal(err)
		}
	}
	_, err = e.docker.NetworkCreate(ctx, name, options)
	return refusal(err)
}

func newConfig(c *deploykit.TemplateContainer) *container.Config {
	config := &container.Config{Image: c.Image, Entrypoint: c.Entrypoint, Cmd: c.Command}
	for _, x := range c.Environment {
		if x.Value != nil {
			config.Env = append(config.Env, x.Name+"="+*x.Value)
		}
	}
	if h := c.HealthCheck; h != nil {
		config.Healthcheck = &container.HealthConfig{
			Test:        h.Test,
			Interval:    h.Interval,
			Timeout:     h.Timeout,
			StartPeriod: h.StartPeriod,
			Retries:     h.Retries,
		}
	}
	return config
}

func newHostConfig(c *deploykit.TemplateContainer) *container.HostConfig {
	restart := container.RestartPolicyUnlessStopped
	if c.RunOnce {
		restart = container.RestartPolicyDisabled
	}
	return &container.HostConfig{
		RestartPolicy: container.RestartPolicy{Name: restart},
		LogConfig:     container.LogConfig{Type: logDriver, Config: map[string]string{"max-size": maxLogSize, "max-file": maxLogFiles}},
		ShmSize:       c.ShmSize,
		Resources:     container.Resources{Memory: c.MemoryLimit},
	}
}

func publish(ports []deploykit.PortSpec) (network.PortSet, network.PortMap, error) {
	exposed, bindings := network.PortSet{}, network.PortMap{}
	for _, p := range ports {
		port, err := network.ParsePort(strconv.Itoa(p.Port) + "/" + string(p.Protocol))
		if err != nil {
			return nil, nil, err
		}
		exposed[port] = struct{}{}
		bindings[port] = append(bindings[port], network.PortBinding{HostIP: p.HostIP, HostPort: strconv.Itoa(p.HostPort)})
	}
	return exposed, bindings, nil
}

func (e *Engine) writeMounts(app *deploykit.AppSpec, c *deploykit.TemplateContainer, containerName string) ([]mount.Mount, error) {
	var mounts []mount.Mount
	dir := ""
	for _, m := range c.Mounts {
		if m.Volume != "" {
			mounts = append(mounts, mount.Mount{Type: mount.TypeVolume, Source: volumeName(app.AppID, m.Volume), Target: m.Path, ReadOnly: m.ReadOnly})
			continue
		}
		if dir == "" {
			var err error
			if dir, err = e.newFilesDir(containerName); err != nil {
				return nil, err
			}
		}
		for _, f := range app.FilesAt(m.File) {
			if err := writeFile(dir, f); err != nil {
				return nil, fmt.Errorf("write %s: %w", f.Path, err)
			}
		}
		mounts = append(mounts, mount.Mount{Type: mount.TypeBind, Source: filepath.Join(dir, filepath.FromSlash(m.File)), Target: m.Path, ReadOnly: true})
	}
	return mounts, nil
}

func (e *Engine) newFilesDir(containerName string) (string, error) {
	if err := os.MkdirAll(e.filesDir, 0o700); err != nil {
		return "", err
	}
	neverUsedBefore, err := os.MkdirTemp(e.filesDir, containerName+"-")
	if err != nil {
		return "", err
	}
	return neverUsedBefore, os.Chmod(neverUsedBefore, 0o755)
}

func (e *Engine) deleteFiles(nameContains string) error {
	dirs, err := os.ReadDir(e.filesDir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	for _, d := range dirs {
		if strings.Contains(d.Name(), nameContains) {
			if err := os.RemoveAll(filepath.Join(e.filesDir, d.Name())); err != nil {
				return err
			}
		}
	}
	return nil
}

func writeFile(dir string, f deploykit.TemplateFile) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	name := filepath.FromSlash(f.Path)
	if err := root.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		return err
	}
	return root.WriteFile(name, f.Content, 0o644)
}

func (e *Engine) StartContainer(ctx context.Context, c *deploykit.Container) error {
	ctx, cancel := finishing(ctx)
	defer cancel()
	_, err := e.docker.ContainerStart(ctx, c.ID, client.ContainerStartOptions{})
	if errdefs.IsNotFound(err) {
		if err := e.reconnect(ctx, c); err != nil {
			return refusal(err)
		}
		_, err = e.docker.ContainerStart(ctx, c.ID, client.ContainerStartOptions{})
	}
	return refusal(err)
}

func (e *Engine) reconnect(ctx context.Context, c *deploykit.Container) error {
	if _, err := e.inspect(ctx, c.ID); err != nil {
		return err
	}
	if err := e.createAppNetwork(ctx, c.AppID); err != nil {
		return err
	}
	name := networkName(c.AppID)
	if _, err := e.docker.NetworkDisconnect(ctx, name, client.NetworkDisconnectOptions{Container: c.ID, Force: true}); err != nil {
		return err
	}
	_, err := e.docker.NetworkConnect(ctx, name, client.NetworkConnectOptions{Container: c.ID, EndpointConfig: endpoint(c.Name)})
	return err
}

func endpoint(containerName string) *network.EndpointSettings {
	return &network.EndpointSettings{Aliases: []string{containerName}}
}

func (e *Engine) StopContainer(ctx context.Context, c *deploykit.Container, timeout time.Duration) error {
	ctx, cancel := finishing(ctx)
	defer cancel()
	seconds := int(timeout.Seconds())
	_, err := e.docker.ContainerStop(ctx, c.ID, client.ContainerStopOptions{Timeout: &seconds})
	return refusal(ignoreNotFound(err))
}

func (e *Engine) DeleteContainer(ctx context.Context, c *deploykit.Container) error {
	ctx, cancel := finishing(ctx)
	defer cancel()
	_, err := e.docker.ContainerRemove(ctx, c.ID, client.ContainerRemoveOptions{RemoveVolumes: true, Force: true})
	if err := refusal(ignoreNotFound(err)); err != nil {
		return err
	}
	return e.deleteFiles(containerName(c.AppID, c.Name, c.Hash))
}

func (e *Engine) DeleteNetworkAndFiles(ctx context.Context, id deploykit.AppID) error {
	if id.IsZero() {
		return nil
	}
	ctx, cancel := finishing(ctx)
	defer cancel()
	_, err := e.docker.NetworkRemove(ctx, networkName(id), client.NetworkRemoveOptions{})
	if err := refusal(ignoreNotFound(err)); err != nil {
		return err
	}
	return e.deleteFiles(id.String())
}

func (e *Engine) FindVolumes(ctx context.Context, id deploykit.AppID) ([]string, error) {
	if id.IsZero() {
		return nil, nil
	}
	list, err := e.docker.VolumeList(ctx, client.VolumeListOptions{Filters: labelled(id)})
	if err != nil {
		return nil, fmt.Errorf("list volumes: %w", err)
	}
	var names []string
	for _, x := range list.Items {
		names = append(names, x.Name)
	}
	return names, nil
}

func (e *Engine) DeleteVolumes(ctx context.Context, id deploykit.AppID) error {
	names, err := e.FindVolumes(ctx, id)
	if err != nil {
		return err
	}
	for _, name := range names {
		if _, err := e.docker.VolumeRemove(ctx, name, client.VolumeRemoveOptions{}); err != nil && !errdefs.IsNotFound(err) {
			return refusal(err)
		}
	}
	return nil
}

func ignoreNotFound(err error) error {
	if errdefs.IsNotFound(err) {
		return nil
	}
	return err
}

func refusal(err error) error {
	if err == nil || !answered(err) {
		return err
	}
	said := err.Error()
	code := deploykit.ProblemRefused
	switch {
	case strings.Contains(said, "port is already allocated"), strings.Contains(said, "address already in use"), strings.Contains(said, "ports are not available"):
		code = deploykit.ProblemPortTaken
	case strings.Contains(said, "no space left on device"):
		code = deploykit.ProblemDiskFull
	case strings.Contains(said, "address pools have been fully subnetted"), strings.Contains(said, "non-overlapping IPv4 address pool"):
		code = deploykit.ProblemNoNetworkLeft
	case strings.Contains(said, "No such image"):
		code = deploykit.ProblemImageNotFound
	case strings.Contains(said, "No such container"):
		code = deploykit.ProblemContainerGone
	}
	return &deploykit.AppProblem{Code: code, Detail: said}
}

func pullRefusal(err error) error {
	var failed *jsonstream.Error
	if err == nil || !answered(err) && !errors.As(err, &failed) {
		return err
	}
	said := err.Error()
	code := deploykit.ProblemPullFailed
	switch {
	case strings.Contains(said, "denied"), strings.Contains(said, "unauthorized"):
		code = deploykit.ProblemImageDenied
	case strings.Contains(said, "no space left on device"):
		code = deploykit.ProblemDiskFull
	case strings.Contains(said, "not found"), strings.Contains(said, "manifest unknown"), strings.Contains(said, "no matching manifest"):
		code = deploykit.ProblemImageNotFound
	}
	return &deploykit.AppProblem{Code: code, Detail: said}
}

func isRefusal(err error) bool {
	var p *deploykit.AppProblem
	return errors.As(err, &p)
}

func answered(err error) bool {
	return errdefs.IsInternal(err) || errdefs.IsInvalidArgument(err) || errdefs.IsNotFound(err) || errdefs.IsConflict(err) ||
		errdefs.IsPermissionDenied(err) || errdefs.IsUnauthorized(err) || errdefs.IsNotImplemented(err)
}
