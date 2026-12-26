//go:build unix

package linux

import (
	"github.com/deploykitdev/deploykit"
)

type NetworkStore struct {
	path string
}

var _ deploykit.NetworkStore = (*NetworkStore)(nil)

func NewNetworkStore(path string) *NetworkStore { return &NetworkStore{path: path} }

func (s *NetworkStore) LoadNetwork() (*deploykit.NetworkRecord, error) {
	return loadSaved[deploykit.NetworkRecord](s.path)
}

func (s *NetworkStore) SaveNetwork(record *deploykit.NetworkRecord) error {
	return saveJSON(s.path, record)
}
