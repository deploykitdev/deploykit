package catalog

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

func readYAML(fsys fs.FS, name string, out any) (*yaml.Node, error) {
	b, err := readFile(fsys, name, maxYAMLLen)
	if err != nil {
		return nil, err
	}
	dec := yaml.NewDecoder(bytes.NewReader(b))
	dec.KnownFields(true)
	if err := dec.Decode(out); errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%s is empty", name)
	} else if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	if err := dec.Decode(&yaml.Node{}); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%s: only one YAML document is allowed", name)
	}
	var root yaml.Node
	if err := yaml.Unmarshal(b, &root); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return root.Content[0], nil
}

func readFile(fsys fs.FS, name string, limit int64) ([]byte, error) {
	f, err := fsys.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", name, err)
	}
	if int64(len(b)) > limit {
		return nil, fmt.Errorf("%s is larger than %d KiB", name, limit>>10)
	}
	return b, nil
}

func keysAsWritten[T any](m map[string]T, root *yaml.Node, path ...string) []string {
	node := root
	for _, key := range path {
		node = child(node, key)
	}
	var keys []string
	if node != nil && node.Kind == yaml.MappingNode {
		for i := 0; i < len(node.Content); i += 2 {
			if _, ok := m[node.Content[i].Value]; ok {
				keys = append(keys, node.Content[i].Value)
			}
		}
	}
	return appendMergedKeys(keys, m)
}

func appendMergedKeys[T any](keys []string, m map[string]T) []string {
	for _, key := range slices.Sorted(maps.Keys(m)) {
		if !slices.Contains(keys, key) {
			keys = append(keys, key)
		}
	}
	return keys
}

func child(node *yaml.Node, key string) *yaml.Node {
	if node == nil || node.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i < len(node.Content); i += 2 {
		if node.Content[i].Value == key {
			value := node.Content[i+1]
			if value.Kind == yaml.AliasNode {
				return value.Alias
			}
			return value
		}
	}
	return nil
}

const maxSizeNumberBits = 32

func parseSize(s string) (int64, bool) {
	number := strings.TrimRight(s, "GMKBgmkb")
	shift, ok := map[string]int{"KB": 10, "MB": 20, "GB": 30}[strings.ToUpper(s[len(number):])]
	n, err := strconv.ParseInt(number, 10, maxSizeNumberBits)
	if !ok || err != nil || n <= 0 {
		return 0, false
	}
	return n << shift, true
}

func parseDuration(s string) (time.Duration, bool) {
	d, err := time.ParseDuration(s)
	return d, err == nil && d > 0
}
