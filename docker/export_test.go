package docker

import "context"

func (p *Proxy) LoadConfig(ctx context.Context, config string) error {
	return p.loadConfig(ctx, []byte(config))
}
