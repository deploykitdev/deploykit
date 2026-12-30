package http_test

import (
	"log/slog"
	"testing"

	"github.com/deploykitdev/deploykit"
	dkhttp "github.com/deploykitdev/deploykit/http"
	"github.com/deploykitdev/deploykit/inmem"
)

func TestServer_Open_ErrPrivateFilesWithoutSigner(t *testing.T) {
	t.Parallel()

	srv := dkhttp.NewServer(slog.New(slog.DiscardHandler), nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, inmem.NewRateLimiter())
	srv.Addr = "127.0.0.1:0"
	srv.PrivateFiles = struct{ deploykit.FileStorage }{}
	if err := srv.Open(); err == nil {
		srv.Close()
		t.Fatal("Open succeeded, want an error")
	}
}
