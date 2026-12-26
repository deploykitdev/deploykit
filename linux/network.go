//go:build unix

package linux

import (
	"errors"
	"io/fs"

	"github.com/deploykitdev/deploykit"
)

type NetworkStore struct {
	path string
}

var _ deploykit.NetworkStore = (*NetworkStore)(nil)

func NewNetworkStore(path string) *NetworkStore { return &NetworkStore{path: path} }

func (s *NetworkStore) LoadNetwork() (*deploykit.NetworkRecord, error) {
	var record deploykit.NetworkRecord
	err := loadJSON(s.path, &record)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &record, nil
}

func (s *NetworkStore) SaveNetwork(record *deploykit.NetworkRecord) error {
	return saveJSON(s.path, record)
}
