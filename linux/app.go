//go:build unix

package linux

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/deploykitdev/deploykit"
)

type AppRecordStore struct {
	dir string
}

var _ deploykit.AppRecordStore = (*AppRecordStore)(nil)

func NewAppRecordStore(dir string) *AppRecordStore { return &AppRecordStore{dir: dir} }

func (s *AppRecordStore) path(id deploykit.AppID) string {
	return filepath.Join(s.dir, id.String()+".json")
}

func (s *AppRecordStore) LoadAppRecord(id deploykit.AppID) (*deploykit.AppRecord, error) {
	b, err := os.ReadFile(s.path(id))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var record deploykit.AppRecord
	if err := json.Unmarshal(b, &record); err != nil {
		return nil, err
	}
	return &record, nil
}

func (s *AppRecordStore) SaveAppRecord(id deploykit.AppID, record *deploykit.AppRecord) error {
	b, err := json.Marshal(record)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(s.dir, ".app-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(b)
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	if err := os.Rename(f.Name(), s.path(id)); err != nil {
		return err
	}
	return syncDir(s.dir)
}

func (s *AppRecordStore) DeleteAppRecord(id deploykit.AppID) error {
	err := os.Remove(s.path(id))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}
