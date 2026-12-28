package docker

import "context"

func (p *Proxy) LoadConfig(ctx context.Context, config string) error {
	return p.load(ctx, []byte(config), map[string]string{"app.test": "nowhere:1"})
}
