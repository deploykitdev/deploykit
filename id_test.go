package deploykit_test

import (
	"encoding/binary"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/deploykitdev/deploykit"
)

type server struct{}

func (server) IDPrefix() string { return "srv" }

type site struct{}

func (site) IDPrefix() string { return "site" }

func TestParseID(t *testing.T) {
	t.Parallel()

	t.Run("OK", func(t *testing.T) {
		const s = "srv_01m9v8b92xe71atb8rm422yxhq"
		id, err := deploykit.ParseID[server](s)
		if err != nil {
			t.Fatal(err)
		}
		if got := id.String(); got != s {
			t.Fatalf("String()=%q, want %q", got, s)
		}
	})

	for _, tt := range []struct{ name, s string }{
		{"ErrOtherKind", "site_01m9v8b92xe71atb8rm422yxhq"},
		{"ErrNoPrefix", "01m9v8b92xe71atb8rm422yxhq"},
		{"ErrUppercase", "srv_01M9V8B92XE71ATB8RM422YXHQ"},
		{"ErrShort", "srv_01m9v8b92xe71atb8rm422yxh"},
		{"ErrUUID", "01a27685-a45d-71c2-ad2d-18a1042f7637"},
		{"ErrZero", "srv_00000000000000000000000000"},
		{"ErrEmpty", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, err := deploykit.ParseID[server](tt.s)
			if code := deploykit.ErrorCode(err); code != deploykit.EINVALID {
				t.Fatalf("code=%q, want %q", code, deploykit.EINVALID)
			}
			if msg, want := deploykit.ErrorMessage(err), "Invalid ID: want srv_ followed by 26 characters."; msg != want {
				t.Fatalf("message=%q, want %q", msg, want)
			}
		})
	}
}

func TestID_Zero(t *testing.T) {
	t.Parallel()

	var id deploykit.ID[server]
	if !id.IsZero() {
		t.Fatal("zero ID: IsZero()=false")
	}
	if s := id.String(); s != "" {
		t.Fatalf("String()=%q, want empty", s)
	}
}

func TestID_JSON(t *testing.T) {
	t.Parallel()

	type record struct {
		ID     deploykit.ID[server] `json:"id"`
		Parent deploykit.ID[server] `json:"parent,omitzero"`
	}

	t.Run("RoundTrip", func(t *testing.T) {
		in := record{ID: deploykit.NewID[server](&deploykit.IDGenerator{}, time.Now())}
		b, err := json.Marshal(in)
		if err != nil {
			t.Fatal(err)
		}
		if want := `{"id":"` + in.ID.String() + `"}`; string(b) != want {
			t.Fatalf("json=%s, want %s", b, want)
		}
		var out record
		if err := json.Unmarshal(b, &out); err != nil {
			t.Fatal(err)
		}
		if out != in {
			t.Fatalf("out=%+v, want %+v", out, in)
		}
	})

	t.Run("EmptyIsZero", func(t *testing.T) {
		var out record
		if err := json.Unmarshal([]byte(`{"id":"srv_01m9v8b92xe71atb8rm422yxhq","parent":""}`), &out); err != nil {
			t.Fatal(err)
		}
		if !out.Parent.IsZero() {
			t.Fatalf("parent=%v, want zero", out.Parent)
		}
	})

	t.Run("ErrOtherKind", func(t *testing.T) {
		var out record
		err := json.Unmarshal([]byte(`{"id":"site_01m9v8b92xe71atb8rm422yxhq"}`), &out)
		if code := deploykit.ErrorCode(err); code != deploykit.EINVALID {
			t.Fatalf("err=%v, want %s", err, deploykit.EINVALID)
		}
	})
}

func TestNewID(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 15, 9, 30, 0, 123_456_789, time.UTC)

	t.Run("UUIDv7", func(t *testing.T) {
		id := deploykit.NewID[site](&deploykit.IDGenerator{}, now)
		if got, want := idMillis(id), now.UnixMilli(); got != want {
			t.Errorf("timestamp=%d, want %d", got, want)
		}
		if v := id[6] >> 4; v != 7 {
			t.Errorf("version=%d, want 7", v)
		}
		if v := id[8] >> 6; v != 0b10 {
			t.Errorf("variant=%b, want 10", v)
		}
		if s := id.String(); !strings.HasPrefix(s, "site_") || len(s) != len("site_")+26 {
			t.Errorf("String()=%q, want site_ and 26 characters", s)
		}
	})

	// 10,000 IDs in one millisecond overflow the 12-bit counter at least
	// twice, so this also covers moving on to the next millisecond.
	t.Run("OrderedWithinMillisecond", func(t *testing.T) {
		g := &deploykit.IDGenerator{}
		last := deploykit.NewID[site](g, now)
		for range 10_000 {
			id := deploykit.NewID[site](g, now)
			if id.String() <= last.String() {
				t.Fatalf("%s after %s, want later", id, last)
			}
			last = id
		}
		if got := idMillis(last); got <= now.UnixMilli() || got > now.UnixMilli()+5 {
			t.Fatalf("timestamp=%d, want just after %d", got, now.UnixMilli())
		}
	})

	t.Run("OrderedWhenClockStepsBack", func(t *testing.T) {
		g := &deploykit.IDGenerator{}
		first := deploykit.NewID[site](g, now)
		second := deploykit.NewID[site](g, now.Add(-time.Second))
		if second.String() <= first.String() {
			t.Fatalf("%s after %s, want later", second, first)
		}
		if got, want := idMillis(second), now.UnixMilli(); got != want {
			t.Fatalf("timestamp=%d, want %d", got, want)
		}
	})

	t.Run("Concurrent", func(t *testing.T) {
		g := &deploykit.IDGenerator{}
		var mu sync.Mutex
		seen := make(map[deploykit.ID[site]]bool)
		var wg sync.WaitGroup
		for range 8 {
			wg.Go(func() {
				for range 1000 {
					id := deploykit.NewID[site](g, time.Now())
					mu.Lock()
					if seen[id] {
						t.Errorf("duplicate %s", id)
					}
					seen[id] = true
					mu.Unlock()
				}
			})
		}
		wg.Wait()
	})
}

func idMillis[K deploykit.IDKind](id deploykit.ID[K]) int64 {
	var b [8]byte
	copy(b[2:], id[:6])
	return int64(binary.BigEndian.Uint64(b[:]))
}
