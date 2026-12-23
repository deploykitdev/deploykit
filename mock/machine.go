package mock

import (
	"context"
	"io"

	"github.com/deploykitdev/deploykit"
)

var _ deploykit.Machine = (*Machine)(nil)

type Machine struct {
	InfoFn func(ctx context.Context) (*deploykit.AgentInfo, error)
	ExecFn func(ctx context.Context, argv []string, stdout, stderr io.Writer) (int, error)
	PutFn  func(ctx context.Context, upload *deploykit.Upload) error
}

func (m *Machine) Info(ctx context.Context) (*deploykit.AgentInfo, error) {
	return m.InfoFn(ctx)
}

func (m *Machine) Exec(ctx context.Context, argv []string, stdout, stderr io.Writer) (int, error) {
	return m.ExecFn(ctx, argv, stdout, stderr)
}

func (m *Machine) Put(ctx context.Context, upload *deploykit.Upload) error {
	return m.PutFn(ctx, upload)
}
