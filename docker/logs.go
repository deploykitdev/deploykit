package docker

import (
	"bytes"
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/containerd/errdefs"
	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/client"

	"github.com/deploykitdev/deploykit"
)

const maxLogLineLen = 64 << 10

func (e *Engine) ReadLogs(ctx context.Context, c *deploykit.Container, filter deploykit.LogFilter, each func(*deploykit.LogLine) error) error {
	options := client.ContainerLogsOptions{ShowStdout: true, ShowStderr: true, Timestamps: true, Follow: filter.Follow}
	if filter.Tail > 0 {
		options.Tail = strconv.Itoa(filter.Tail)
	}
	if !filter.After.IsZero() {
		options.Since = filter.After.UTC().Format(time.RFC3339Nano)
	}
	stream, err := e.docker.ContainerLogs(ctx, c.ID, options)
	beingDeleted := errdefs.IsConflict(err)
	if beingDeleted || errdefs.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read logs of %s: %w", c.Name, err)
	}
	defer stream.Close()

	keep := func(line *deploykit.LogLine) error {
		if !line.Time.After(filter.After) {
			return nil
		}
		return each(line)
	}
	stdout := &lineWriter{line: deploykit.LogLine{Container: c.Name}, each: keep}
	stderr := &lineWriter{line: deploykit.LogLine{Container: c.Name, Stderr: true}, each: keep}
	if _, err := stdcopy.StdCopy(stdout, stderr, stream); err != nil {
		return fmt.Errorf("read logs of %s: %w", c.Name, err)
	}
	for _, w := range []*lineWriter{stdout, stderr} {
		if err := w.flush(); err != nil {
			return err
		}
	}
	return nil
}

type lineWriter struct {
	line deploykit.LogLine
	text bytes.Buffer
	each func(*deploykit.LogLine) error
}

func (w *lineWriter) Write(message []byte) (int, error) {
	stamp, text, _ := bytes.Cut(message, []byte(" "))
	if w.text.Len() == 0 {
		w.line.Time = parseTime(string(stamp))
	}
	ended := bytes.HasSuffix(text, []byte("\n"))
	w.text.Write(bytes.TrimSuffix(text, []byte("\n")))
	if ended || w.text.Len() >= maxLogLineLen {
		return len(message), w.emit()
	}
	return len(message), nil
}

func (w *lineWriter) flush() error {
	if w.text.Len() == 0 {
		return nil
	}
	return w.emit()
}

func (w *lineWriter) emit() error {
	line := w.line
	line.Text = strings.TrimSuffix(w.text.String(), "\r")
	w.text.Reset()
	return w.each(&line)
}
