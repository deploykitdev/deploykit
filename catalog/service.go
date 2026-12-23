package catalog

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"sync"
	"time"

	"github.com/deploykitdev/deploykit"
)

const DefaultURL = "https://github.com/deploykitdev/catalog/archive/refs/heads/main.zip"

const (
	maxArchiveLen   = 32 << 20
	downloadTimeout = 30 * time.Second
)

var errNotDownloaded = deploykit.Errorf(deploykit.ECONFLICT, "The app catalog couldn't be downloaded. deploykit tries again every minute.")

var _ deploykit.CatalogService = (*CatalogService)(nil)

type CatalogService struct {
	url  string
	file string

	Logger        *slog.Logger
	Client        *http.Client
	Interval      time.Duration
	RetryInterval time.Duration

	mu      sync.Mutex
	catalog *deploykit.Catalog
	etag    string

	settled chan struct{}
	settle  func()
	cancel  context.CancelFunc
	done    chan struct{}
}

func NewCatalogService(url, file string) *CatalogService {
	settled := make(chan struct{})
	return &CatalogService{
		url:           url,
		file:          file,
		Logger:        slog.New(slog.DiscardHandler),
		Client:        &http.Client{Timeout: downloadTimeout},
		Interval:      24 * time.Hour,
		RetryInterval: time.Minute,
		settled:       settled,
		settle:        sync.OnceFunc(func() { close(settled) }),
	}
}

func (s *CatalogService) Open() error {
	if s.cancel != nil {
		return errors.New("already opened")
	}
	if u, err := url.Parse(s.url); err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return fmt.Errorf("want an http:// or https:// URL of a zip archive, not %q", s.url)
	}
	if err := s.readFile(); err != nil && !errors.Is(err, fs.ErrNotExist) {
		s.Logger.Warn("read the last downloaded catalog", "file", s.file, "err", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	s.cancel, s.done = cancel, make(chan struct{})
	go func() {
		defer close(s.done)
		for {
			wait := s.Interval
			if err := s.download(ctx); err != nil && ctx.Err() == nil {
				s.Logger.Warn("download the catalog", "url", s.url, "err", err)
				wait = s.RetryInterval
			}
			s.settle()
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
			}
		}
	}()
	return nil
}

func (s *CatalogService) Close() error {
	if s.cancel == nil {
		return nil
	}
	s.cancel()
	<-s.done
	return nil
}

func (s *CatalogService) FindCatalog(ctx context.Context) (*deploykit.Catalog, error) {
	select {
	case <-s.settled:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.catalog == nil {
		return nil, errNotDownloaded
	}
	return s.catalog, nil
}

func (s *CatalogService) readFile() error {
	archive, err := os.ReadFile(s.file)
	if err != nil {
		return err
	}
	list, _, err := readArchive(archive)
	if err != nil {
		return err
	}
	s.replace(list, "")
	s.settle()
	return nil
}

func (s *CatalogService) replace(list *deploykit.Catalog, etag string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.catalog, s.etag = list, etag
}

func (s *CatalogService) lastETag() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.etag
}

func (s *CatalogService) download(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.url, nil)
	if err != nil {
		return err
	}
	if etag := s.lastETag(); etag != "" {
		req.Header.Set("If-None-Match", etag)
	}
	resp, err := s.Client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotModified {
		return nil
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("unexpected status %s", resp.Status)
	}
	archive, err := io.ReadAll(io.LimitReader(resp.Body, maxArchiveLen+1))
	if err != nil {
		return err
	}
	if len(archive) > maxArchiveLen {
		return fmt.Errorf("the archive is larger than %d MiB", maxArchiveLen>>20)
	}
	list, skipped, err := readArchive(archive)
	if err != nil {
		return err
	}
	for slug, err := range skipped {
		s.Logger.Warn("left an app out of the catalog, which a newer deploykit may read", "app", slug, "err", err)
	}
	s.replace(list, resp.Header.Get("ETag"))
	if err := writeFile(s.file, archive); err != nil {
		s.Logger.Warn("keep the downloaded catalog", "file", s.file, "err", err)
	}
	return nil
}

func readArchive(archive []byte) (*deploykit.Catalog, SkippedTemplates, error) {
	zr, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		return nil, nil, err
	}
	root, err := repositoryRoot(zr)
	if err != nil {
		return nil, nil, err
	}
	c, err := Read(root)
	if err != nil {
		return nil, nil, err
	}
	return c.FindTemplates()
}

func repositoryRoot(archive fs.FS) (fs.FS, error) {
	entries, err := fs.ReadDir(archive, ".")
	if err != nil {
		return nil, err
	}
	if len(entries) == 1 && entries[0].IsDir() {
		return fs.Sub(archive, entries[0].Name())
	}
	return archive, nil
}

func writeFile(name string, data []byte) error {
	next := name + ".next"
	if err := os.WriteFile(next, data, 0o600); err != nil {
		return err
	}
	return os.Rename(next, name)
}
