package deploykit_test

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"github.com/deploykitdev/deploykit"
)

func TestText_Vectors(t *testing.T) {
	t.Parallel()

	data, err := os.ReadFile("testdata/text.json")
	if err != nil {
		t.Fatal(err)
	}
	var vectors struct {
		Format []struct {
			Text   deploykit.Text
			Params map[string]any
			Want   string
		}
		Refused []string
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if err := dec.Decode(&vectors); err != nil {
		t.Fatal(err)
	}
	if len(vectors.Format) == 0 || len(vectors.Refused) == 0 {
		t.Fatal("no vectors")
	}

	for _, v := range vectors.Format {
		if _, err := deploykit.ParseText(string(v.Text)); err != nil {
			t.Errorf("ParseText(%q): %v", v.Text, err)
			continue
		}
		if got := v.Text.Format(vectorParams(t, v.Params)); got != v.Want {
			t.Errorf("Format(%q, %v)=%q, want %q", v.Text, v.Params, got, v.Want)
		}
	}
	for _, s := range vectors.Refused {
		if _, err := deploykit.ParseText(s); err == nil {
			t.Errorf("ParseText(%q) succeeded, want an error", s)
		}
	}
}

func vectorParams(tb testing.TB, raw map[string]any) deploykit.Params {
	tb.Helper()
	params := deploykit.Params{}
	for name, v := range raw {
		switch v := v.(type) {
		case json.Number:
			n, err := v.Int64()
			if err != nil {
				tb.Fatalf("param %s: %v", name, err)
			}
			params[name] = int(n)
		case string:
			params[name] = deploykit.Verbatim(v)
		default:
			tb.Fatalf("param %s: unexpected %T", name, v)
		}
	}
	return params
}

func TestText_Format(t *testing.T) {
	t.Parallel()

	t.Run("PlainString", func(t *testing.T) {
		if got, want := deploykit.Text("Hello {name}.").Format(deploykit.Params{"name": "Jo"}), "Hello {name}."; got != want {
			t.Fatalf("Format()=%q, want %q", got, want)
		}
	})

	t.Run("Int64", func(t *testing.T) {
		got := deploykit.Text("{n, plural, one {# server} other {# servers}} of {max}.").Format(deploykit.Params{"n": int64(1), "max": int64(5000000000)})
		if want := "1 server of 5000000000."; got != want {
			t.Fatalf("Format()=%q, want %q", got, want)
		}
	})

	t.Run("Unparsed", func(t *testing.T) {
		if got, want := deploykit.Text("Hello {name").Format(deploykit.Params{"name": deploykit.Verbatim("Jo")}), "Hello {name"; got != want {
			t.Fatalf("Format()=%q, want %q", got, want)
		}
	})
}

func TestTextPattern_Context(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct{ text, want string }{
		{text: "server|Enter a name.", want: "server"},
		{text: "Enter a name.", want: ""},
	} {
		p, err := deploykit.ParseText(tt.text)
		if err != nil {
			t.Fatal(err)
		}
		if p.Context != tt.want {
			t.Errorf("ParseText(%q).Context=%q, want %q", tt.text, p.Context, tt.want)
		}
	}
}

func TestTextPattern_Placeholders(t *testing.T) {
	t.Parallel()

	p, err := deploykit.ParseText("{n, plural, one {# day for {name}} other {# days for {name}}} from {start}, {count} and {count, plural, other {#}}.")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"n": true, "name": false, "start": false, "count": true}
	if got := p.Placeholders(); !reflect.DeepEqual(got, want) {
		t.Fatalf("Placeholders()=%v, want %v", got, want)
	}
}

// A translation's own plural rule picks among all the cases it wrote.
func TestTextPattern_Format(t *testing.T) {
	t.Parallel()

	p, err := deploykit.ParseText("{n, plural, one {# plik} few {# pliki} many {# plików} other {# pliku}}")
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		n    int
		want string
	}{
		{n: 1, want: "1 plik"},
		{n: 3, want: "3 pliki"},
		{n: 22, want: "22 pliki"},
		{n: 5, want: "5 plików"},
		{n: 12, want: "12 plików"},
	} {
		if got := p.Format(deploykit.Params{"n": tt.n}, polishPlural); got != tt.want {
			t.Errorf("Format(%d)=%q, want %q", tt.n, got, tt.want)
		}
	}
}

// polishPlural is CLDR's plural rule for Polish, for whole numbers.
func polishPlural(n int64) string {
	if n < 0 {
		n = -n
	}
	switch {
	case n == 1:
		return "one"
	case n%10 >= 2 && n%10 <= 4 && (n%100 < 12 || n%100 > 14):
		return "few"
	default:
		return "many"
	}
}
