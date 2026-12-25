package http_test

import (
	"log/slog"
	"testing"

	dkhttp "github.com/deploykitdev/deploykit/http"
	"github.com/deploykitdev/deploykit/inmem"
	"github.com/deploykitdev/deploykit/internal/sqlitetest"
	"github.com/deploykitdev/deploykit/sqlite"
)

func TestServer_Open_ErrPrivateFilesWithoutSigner(t *testing.T) {
	t.Parallel()

	db := sqlitetest.MustOpenDB(t)
	srv := dkhttp.NewServer(slog.New(slog.DiscardHandler), nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, inmem.NewRateLimiter())
	srv.Addr = "127.0.0.1:0"
	srv.PrivateFiles = sqlite.NewPublicFileStorage(db, dkhttp.PrivateFilesPath)
	if err := srv.Open(); err == nil {
		srv.Close()
		t.Fatal("Open succeeded, want an error")
	}
}
