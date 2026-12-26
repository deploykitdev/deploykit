//go:build unix

package linux

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/deploykitdev/deploykit"
)

type AppRecordStore struct {
	files appFiles
}

var _ deploykit.AppRecordStore = (*AppRecordStore)(nil)

func NewAppRecordStore(dir string) *AppRecordStore { return &AppRecordStore{appFiles{dir}} }

func (s *AppRecordStore) LoadAppRecord(id deploykit.AppID) (*deploykit.AppRecord, error) {
	return loadSaved[deploykit.AppRecord](s.files.path(id))
}

func (s *AppRecordStore) SaveAppRecord(id deploykit.AppID, record *deploykit.AppRecord) error {
	return s.files.save(id, record)
}

func (s *AppRecordStore) DeleteAppRecord(id deploykit.AppID) error { return s.files.delete(id) }

type AppSpecStore struct {
	files appFiles
}

var _ deploykit.AppSpecStore = (*AppSpecStore)(nil)

func NewAppSpecStore(dir string) *AppSpecStore { return &AppSpecStore{appFiles{dir}} }

func (s *AppSpecStore) FindSavedApps() ([]deploykit.AppID, error) { return s.files.find() }

func (s *AppSpecStore) LoadAppSpec(id deploykit.AppID) (*deploykit.AppSpec, error) {
	var spec deploykit.AppSpec
	if err := s.files.load(id, &spec); err != nil {
		return nil, err
	}
	return &spec, nil
}

func (s *AppSpecStore) SaveAppSpec(spec *deploykit.AppSpec) error {
	return s.files.save(spec.AppID, spec)
}

func (s *AppSpecStore) DeleteAppSpec(id deploykit.AppID) error { return s.files.delete(id) }

type appFiles struct {
	dir string
}

const appFileExt = ".json"

func (f appFiles) path(id deploykit.AppID) string {
	return filepath.Join(f.dir, id.String()+appFileExt)
}

func (f appFiles) find() ([]deploykit.AppID, error) {
	entries, err := os.ReadDir(f.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var ids []deploykit.AppID
	for _, e := range entries {
		name, isAppFile := strings.CutSuffix(e.Name(), appFileExt)
		if id, err := deploykit.ParseID[deploykit.App](name); isAppFile && err == nil {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

func (f appFiles) load(id deploykit.AppID, v any) error { return loadJSON(f.path(id), v) }

func (f appFiles) save(id deploykit.AppID, v any) error { return saveJSON(f.path(id), v) }

func (f appFiles) delete(id deploykit.AppID) error {
	err := os.Remove(f.path(id))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

func loadJSON(path string, v any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

func loadSaved[T any](path string) (*T, error) {
	var v T
	err := loadJSON(path, &v)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &v, nil
}

func saveJSON(path string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if saved, err := os.ReadFile(path); err == nil && bytes.Equal(saved, b) {
		return nil
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".saving-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(b)
	if err = errors.Join(err, tmp.Sync(), tmp.Close()); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return err
	}
	return syncDir(dir)
}
