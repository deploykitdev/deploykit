package multipass

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/netip"
	"os"
	"runtime"
	"strconv"
	"strings"

	"github.com/deploykitdev/deploykit"
)

const region = "local"

type size struct {
	id       string
	cpus     int
	memoryGB int
	diskGB   int
}

var sizes = []size{
	{id: "small", cpus: 1, memoryGB: 1, diskGB: 10},
	{id: "medium", cpus: 2, memoryGB: 2, diskGB: 20},
	{id: "large", cpus: 4, memoryGB: 4, diskGB: 40},
}

// launchTimeout is how long CreateServer waits for an instance to start,
// longer than multipass's own 5 minutes, since the first launch downloads
// an image. An instance that takes longer is left starting, and FindServer
// finds it.
const launchTimeout = 600 // seconds

func (c *Cloud) ServerOptions(ctx context.Context) (*deploykit.ServerOptions, error) {
	host, err := os.Hostname()
	if err != nil {
		return nil, fmt.Errorf("hostname: %w", err)
	}
	opts := &deploykit.ServerOptions{
		Regions: []deploykit.Region{{ID: region, Name: host}},
	}
	for _, s := range sizes {
		opts.Sizes = append(opts.Sizes, deploykit.Size{
			ID:       s.id,
			Arch:     runtime.GOARCH,
			CPUs:     s.cpus,
			MemoryMB: s.memoryGB * 1024,
			DiskGB:   s.diskGB,
			Regions:  []deploykit.SizeRegion{{Region: region}},
		})
	}
	return opts, nil
}

func (c *Cloud) CreateServer(ctx context.Context, req deploykit.ServerRequest) (*deploykit.CloudServer, error) {
	if req.ID.IsZero() {
		return nil, fmt.Errorf("multipass: create server: no ID")
	}
	if req.Region != region {
		return nil, deploykit.Errorf(deploykit.EINVALID, "Multipass has no region {region}.", deploykit.Params{"region": deploykit.Verbatim(req.Region)})
	}
	s, ok := findSize(req.Size)
	if !ok {
		return nil, deploykit.Errorf(deploykit.EINVALID, "Multipass has no size {size}.", deploykit.Params{"size": deploykit.Verbatim(req.Size)})
	}
	name := instanceName(req.ID)
	args := []string{"launch", "26.04",
		"--name", name,
		"--cpus", strconv.Itoa(s.cpus),
		"--memory", strconv.Itoa(s.memoryGB) + "G",
		"--disk", strconv.Itoa(s.diskGB) + "G",
		"--timeout", strconv.Itoa(launchTimeout),
	}
	var stdin io.Reader
	if req.UserData != "" {
		args, stdin = append(args, "--cloud-init", "-"), strings.NewReader(req.UserData)
	}
	_, err := c.runInput(ctx, stdin, args...)
	if failed(err, `instance "`+name+`" already exists`) {
		return nil, deploykit.Errorf(deploykit.ECONFLICT, "Multipass already has an instance named {name}.", deploykit.Params{"name": deploykit.Verbatim(name)})
	}
	if err != nil {
		return nil, err
	}
	return c.FindServer(ctx, req.ID)
}

// FindServer returns ENOTFOUND for an instance deleted but not purged,
// which multipass still lists and won't launch another under its name.
func (c *Cloud) FindServer(ctx context.Context, id deploykit.ServerID) (*deploykit.CloudServer, error) {
	if id.IsZero() {
		return nil, errNoServer
	}
	name := instanceName(id)
	out, err := c.run(ctx, "info", name, "--format", "json")
	if failed(err, `instance "`+name+`" does not exist`) {
		return nil, errNotFound(name)
	}
	if err != nil {
		return nil, err
	}
	var info struct {
		Info map[string]struct {
			State string   `json:"state"`
			IPv4  []string `json:"ipv4"`
		} `json:"info"`
	}
	if err := json.Unmarshal(out, &info); err != nil {
		return nil, fmt.Errorf("multipass info: %w", err)
	}
	inst, ok := info.Info[name]
	if !ok {
		return nil, fmt.Errorf("multipass info: no %q in its answer", name)
	}
	if inst.State == "Deleted" {
		return nil, errNotFound(name)
	}
	cs := &deploykit.CloudServer{CloudID: name, Running: inst.State == "Running"}
	for _, s := range inst.IPv4 {
		if addr, err := netip.ParseAddr(s); err == nil && addr.Is4() {
			cs.IPv4 = addr
			break
		}
	}
	return cs, nil
}

func (c *Cloud) DeleteServer(ctx context.Context, id deploykit.ServerID) error {
	if id.IsZero() {
		return errNoServer
	}
	name := instanceName(id)
	_, err := c.run(ctx, "delete", "--purge", name)
	if failed(err, `instance "`+name+`" does not exist`) {
		return errNotFound(name)
	}
	return err
}

// instanceName is id with its "_" as "-", since multipass names take only
// letters, digits and hyphens.
func instanceName(id deploykit.ServerID) string {
	return strings.Replace(id.String(), "_", "-", 1)
}

func findSize(id string) (size, bool) {
	for _, s := range sizes {
		if s.id == id {
			return s, true
		}
	}
	return size{}, false
}

var errNoServer = deploykit.Errorf(deploykit.ENOTFOUND, "Server not found.")

func errNotFound(name string) error {
	return deploykit.Errorf(deploykit.ENOTFOUND, "Multipass has no instance named {name}.", deploykit.Params{"name": deploykit.Verbatim(name)})
}
