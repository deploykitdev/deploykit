package docker

import (
	"github.com/distribution/reference"
	"github.com/docker/cli/cli/config"
	"github.com/docker/cli/cli/config/configfile"
	"github.com/moby/moby/api/pkg/authconfig"
	"github.com/moby/moby/api/types/registry"
)

const (
	dockerHub      = "docker.io"
	dockerHubLogin = "https://index.docker.io/v1/"
)

type Logins struct {
	file *configfile.ConfigFile
}

func FindLogins(getenv func(string) string) (*Logins, error) {
	file, err := config.Load(configDir(getenv))
	if err != nil {
		return nil, err
	}
	return &Logins{file: file}, nil
}

func (l *Logins) forImage(image string) string {
	if l == nil {
		return ""
	}
	name, err := reference.ParseNormalizedNamed(image)
	if err != nil {
		return ""
	}
	host := reference.Domain(name)
	if host == dockerHub {
		host = dockerHubLogin
	}
	login, err := l.file.GetAuthConfig(host)
	if err != nil || login.Username == "" && login.IdentityToken == "" && login.RegistryToken == "" {
		return ""
	}
	encoded, err := authconfig.Encode(registry.AuthConfig{
		Username:      login.Username,
		Password:      login.Password,
		ServerAddress: login.ServerAddress,
		IdentityToken: login.IdentityToken,
		RegistryToken: login.RegistryToken,
	})
	if err != nil {
		return ""
	}
	return encoded
}
