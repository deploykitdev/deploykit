package deploykit_test

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"go/ast"
	"go/constant"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/deploykitdev/deploykit"
)

var update = flag.Bool("update", false, "rewrite testdata/messages.golden from the messages in the code")

const goldenPath = "testdata/messages.golden"

const regenerate = "go test -run TestMessages -update ."

func TestMessages(t *testing.T) {
	t.Parallel()
	m := mustLoadModule(t)

	msgs, problems := checkPackages(m.Packages...)
	if len(msgs) == 0 {
		t.Fatal("found no messages; the search for constants of type deploykit.Text is broken")
	}
	for _, p := range problems {
		t.Error(p)
	}

	sheet := copySheet(msgs)
	if *update {
		if err := os.WriteFile(goldenPath, sheet, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(goldenPath)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	if !bytes.Equal(sheet, want) {
		t.Errorf("%s doesn't match the messages in the code%s; regenerate it with:\n\t%s", goldenPath, firstDiff(want, sheet), regenerate)
	}
}

func TestMessages_Checks(t *testing.T) {
	t.Parallel()
	m := mustLoadModule(t)

	t.Run("ErrEachOffence", func(t *testing.T) {
		const src = `package bad

import "github.com/deploykitdev/deploykit"

func offences(s string, v *deploykit.Invalid) {
	_ = deploykit.Errorf(deploykit.EINVALID, "Use {n, plural, one {# try}}.") // want "needs an other case"
	_ = deploykit.Errorf(deploykit.EINVALID, "Use 5% less.")                  // want "has %"
	_ = deploykit.Errorf(deploykit.EINVALID, "enter a name.")                 // want "capital letter"
	_ = deploykit.Errorf(deploykit.EINVALID, "server|enter a name.")          // want "capital letter"
	_ = deploykit.Errorf(deploykit.EINVALID, "Enter a name")                  // want "full stop"
	_ = deploykit.Errorf(deploykit.EINVALID, deploykit.Text(s))               // want "isn't a constant"
	_ = deploykit.Errorf(deploykit.EINVALID, "Is {name} yours?", deploykit.Params{"name": s}) // want "Params[\"name\"] is a string"
	_ = deploykit.Errorf(deploykit.EINVALID, "Try again in {seconds} seconds.") // want "{seconds}"
	v.Required("name", s, "Use at most {max} characters.")                    // want "{max}"
}
`
		pkg := mustCheckSource(t, m, src)
		_, problems := checkPackages(pkg)

		wants := map[int]string{}
		for i, line := range strings.Split(src, "\n") {
			if _, quoted, ok := strings.Cut(line, "// want "); ok {
				want, err := strconv.Unquote(quoted)
				if err != nil {
					t.Fatalf("line %d: %v", i+1, err)
				}
				wants[i+1] = want
			}
		}
		reported := map[int]bool{}
		for _, p := range problems {
			want, ok := wants[p.Pos.Line]
			if !ok || !strings.Contains(p.Msg, want) {
				t.Errorf("unexpected problem: %s", p)
				continue
			}
			reported[p.Pos.Line] = true
		}
		for _, line := range slices.Sorted(maps.Keys(wants)) {
			if !reported[line] {
				t.Errorf("example.go:%d: not reported, want a problem containing %q", line, wants[line])
			}
		}
	})

	t.Run("OK", func(t *testing.T) {
		const src = `package good

import "github.com/deploykitdev/deploykit"

const nameTooLong deploykit.Text = "server|Use at most {max, plural, one {# character} other {# characters}}."

func clean(t deploykit.Text, v *deploykit.Invalid, p deploykit.Params, name string) error {
	v.Required("name", name, "Enter a name.")
	v.MaxRunes("name", name, 100)
	v.Add("name", deploykit.FieldTooLong, nameTooLong, deploykit.Params{"max": 100})
	v.Add("port", deploykit.FieldInvalid, "Use a port from {min} to {max}.", deploykit.Params{"min": 1, "max": int64(65535)})
	v.Add("name", deploykit.FieldInvalid, t)
	_ = deploykit.Errorf(deploykit.ENOTFOUND, "Is {name} yours?", p)
	return deploykit.Errorf(deploykit.EINVALID, "{name} can't be used here.", deploykit.Params{"name": deploykit.Verbatim(name)})
}
`
		msgs, problems := checkPackages(mustCheckSource(t, m, src))
		for _, p := range problems {
			t.Errorf("unexpected problem: %s", p)
		}
		if got, want := len(msgs), 6; got != want {
			t.Errorf("found %d messages, want %d", got, want)
		}
	})
}

type message struct {
	Text deploykit.Text
	Pos  token.Position // with Filename relative to the module root
}

type problem struct {
	Pos token.Position
	Msg string
}

func (p problem) String() string {
	return fmt.Sprintf("%s:%d: %s", p.Pos.Filename, p.Pos.Line, p.Msg)
}

func checkPackages(pkgs ...*checkedPackage) ([]message, []problem) {
	var msgs []message
	var problems []problem
	for _, pkg := range pkgs {
		msgs = append(msgs, findMessages(pkg)...)
		problems = append(problems, checkConversions(pkg)...)
		problems = append(problems, checkParams(pkg)...)
		problems = append(problems, checkPlaceholders(pkg)...)
	}
	problems = append(problems, checkCopy(msgs)...)
	slices.SortStableFunc(problems, func(a, b problem) int {
		return cmp.Or(strings.Compare(a.Pos.Filename, b.Pos.Filename), cmp.Compare(a.Pos.Line, b.Pos.Line))
	})
	return msgs, problems
}

// findMessages returns every constant expression of type deploykit.Text
// in pkg: each message as it is written, and each use of a named one.
func findMessages(pkg *checkedPackage) []message {
	var msgs []message
	for _, f := range pkg.Files {
		ast.Inspect(f, func(n ast.Node) bool {
			expr, ok := n.(ast.Expr)
			if !ok {
				return true
			}
			tv, ok := pkg.Info.Types[expr]
			if !ok || tv.Value == nil || tv.Value.Kind() != constant.String || !isDeploykit(tv.Type, "Text") {
				return true
			}
			msgs = append(msgs, message{
				Text: deploykit.Text(constant.StringVal(tv.Value)),
				Pos:  pkg.Fset.Position(expr.Pos()),
			})
			// The parts of a constant, such as the halves of "a" + "b",
			// are not messages of their own.
			return false
		})
	}
	return msgs
}

func checkCopy(msgs []message) []problem {
	where := map[deploykit.Text][]token.Position{}
	for _, m := range msgs {
		where[m.Text] = append(where[m.Text], m.Pos)
	}
	var problems []problem
	for text, positions := range where {
		report := func(format string, args ...any) {
			msg := fmt.Sprintf(format, args...)
			if len(positions) > 1 {
				var also []string
				for _, pos := range positions[1:] {
					also = append(also, fmt.Sprintf("%s:%d", pos.Filename, pos.Line))
				}
				msg += " (also used at " + strings.Join(also, ", ") + ")"
			}
			problems = append(problems, problem{Pos: positions[0], Msg: msg})
		}

		s := string(text)
		body := s
		p, err := deploykit.ParseText(s)
		if err != nil {
			report("%v", err)
		} else if p.Context != "" {
			body = s[len(p.Context)+1:]
		}
		if strings.Contains(s, "%") {
			report("%q has %%: a message names its values, such as {max}", s)
		}
		if r, _ := utf8.DecodeRuneInString(body); !unicode.IsUpper(r) && r != '{' {
			report("%q should start with a capital letter or a placeholder", s)
		}
		if !strings.HasSuffix(body, ".") && !strings.HasSuffix(body, "?") {
			report("%q should end with a full stop or a question mark", s)
		}
	}
	return problems
}

func checkConversions(pkg *checkedPackage) []problem {
	var problems []problem
	inspect(pkg, func(call *ast.CallExpr) {
		fun := pkg.Info.Types[call.Fun]
		if !fun.IsType() || !isDeploykit(fun.Type, "Text") || len(call.Args) != 1 {
			return
		}
		if pkg.Info.Types[call].Value != nil || isDeploykit(pkg.Info.TypeOf(call.Args[0]), "Text") {
			return
		}
		problems = append(problems, problem{
			Pos: pkg.Fset.Position(call.Pos()),
			Msg: fmt.Sprintf("deploykit.Text made from %s, which isn't a constant; write the message where it is used, as a constant", types.ExprString(call.Args[0])),
		})
	})
	return problems
}

func checkParams(pkg *checkedPackage) []problem {
	var problems []problem
	for _, f := range pkg.Files {
		ast.Inspect(f, func(n ast.Node) bool {
			lit, ok := n.(*ast.CompositeLit)
			if !ok || !isDeploykit(pkg.Info.TypeOf(lit), "Params") {
				return true
			}
			for _, elt := range lit.Elts {
				kv, ok := elt.(*ast.KeyValueExpr)
				if !ok {
					continue
				}
				typ := pkg.Info.TypeOf(kv.Value)
				if types.Identical(typ, types.Typ[types.Int]) || types.Identical(typ, types.Typ[types.Int64]) || isDeploykit(typ, "Verbatim") {
					continue
				}
				problems = append(problems, problem{
					Pos: pkg.Fset.Position(kv.Pos()),
					Msg: fmt.Sprintf("Params[%s] is a %s; give an int or int64, or mark a string deploykit.Verbatim", types.ExprString(kv.Key), typ),
				})
			}
			return true
		})
	}
	return problems
}

// Values come from Params literals among the
// arguments; a call with Params from anywhere else, such as a variable,
// can't be checked here and is skipped.
func checkPlaceholders(pkg *checkedPackage) []problem {
	var problems []problem
	inspect(pkg, func(call *ast.CallExpr) {
		if pkg.Info.Types[call.Fun].IsType() {
			return
		}
		sig, ok := types.Unalias(pkg.Info.TypeOf(call.Fun)).(*types.Signature)
		if !ok {
			return
		}
		supplied := map[string]bool{}
		var texts []ast.Expr
		for i, arg := range call.Args {
			typ := paramType(sig, i, call.Ellipsis.IsValid() && i == len(call.Args)-1)
			if isDeploykit(typ, "Text") {
				texts = append(texts, arg)
				continue
			}
			if !isDeploykit(typ, "Params") {
				if s, ok := typ.(*types.Slice); ok && isDeploykit(s.Elem(), "Params") {
					return
				}
				continue
			}
			lit, ok := ast.Unparen(arg).(*ast.CompositeLit)
			if !ok {
				return
			}
			for _, elt := range lit.Elts {
				kv, ok := elt.(*ast.KeyValueExpr)
				if !ok {
					return
				}
				key := pkg.Info.Types[kv.Key].Value
				if key == nil || key.Kind() != constant.String {
					return
				}
				supplied[constant.StringVal(key)] = true
			}
		}
		for _, arg := range texts {
			value := pkg.Info.Types[arg].Value
			if value == nil || value.Kind() != constant.String {
				continue
			}
			p, err := deploykit.ParseText(constant.StringVal(value))
			if err != nil {
				continue // checkCopy reports it
			}
			for _, name := range slices.Sorted(maps.Keys(p.Placeholders())) {
				if !supplied[name] {
					problems = append(problems, problem{
						Pos: pkg.Fset.Position(arg.Pos()),
						Msg: fmt.Sprintf("%q names {%s}, and this call doesn't give it a value", constant.StringVal(value), name),
					})
				}
			}
		}
	})
	return problems
}

// paramType returns the type of the parameter that a call's argument i
// goes to. spread says the argument is a slice passed with ...
func paramType(sig *types.Signature, i int, spread bool) types.Type {
	params := sig.Params()
	if params.Len() == 0 {
		return nil
	}
	if !sig.Variadic() || i < params.Len()-1 {
		if i >= params.Len() {
			return nil
		}
		return params.At(i).Type()
	}
	last := params.At(params.Len() - 1).Type()
	if s, ok := last.(*types.Slice); ok && !spread {
		return s.Elem()
	}
	return last
}

func inspect(pkg *checkedPackage, fn func(*ast.CallExpr)) {
	for _, f := range pkg.Files {
		ast.Inspect(f, func(n ast.Node) bool {
			if call, ok := n.(*ast.CallExpr); ok {
				fn(call)
			}
			return true
		})
	}
}

func isDeploykit(t types.Type, name string) bool {
	named, ok := types.Unalias(t).(*types.Named)
	if !ok {
		return false
	}
	obj := named.Obj()
	return obj.Pkg() != nil && obj.Pkg().Path() == modulePath && obj.Name() == name
}

// Files are listed without lines, so moving code doesn't change
// the sheet.
func copySheet(msgs []message) []byte {
	files := map[deploykit.Text][]string{}
	for _, m := range msgs {
		if !slices.Contains(files[m.Text], m.Pos.Filename) {
			files[m.Text] = append(files[m.Text], m.Pos.Filename)
		}
	}
	var b bytes.Buffer
	b.WriteString("# Every message deploykit shows its users: as written in the code, the\n")
	b.WriteString("# files that use it, and how it reads in English with sample values.\n")
	b.WriteString("# TestMessages writes this file. Regenerate it with:\n")
	b.WriteString("#\t" + regenerate + "\n")
	for _, text := range slices.Sorted(maps.Keys(files)) {
		slices.Sort(files[text])
		fmt.Fprintf(&b, "\n%s\n  in: %s\n", text, strings.Join(files[text], ", "))
		for _, s := range samples(text) {
			fmt.Fprintf(&b, "  %s→ %s\n", s.label, text.Format(s.params))
		}
	}
	return b.Bytes()
}

type sample struct {
	label  string
	params deploykit.Params
}

// samples returns the values that show every way text can read in
// English: a plain placeholder gets a stand-in, ‹name›, and a plural one
// gets 1 and 2, the smallest numbers for English's one and other, plus
// the number of each =N case. Several plurals get every combination.
func samples(text deploykit.Text) []sample {
	p, err := deploykit.ParseText(string(text))
	if err != nil {
		return []sample{{}}
	}
	plain := deploykit.Params{}
	var plurals []string
	for name, plural := range p.Placeholders() {
		if plural {
			plurals = append(plurals, name)
		} else {
			plain[name] = deploykit.Verbatim("‹" + name + "›")
		}
	}
	slices.Sort(plurals)

	out := []sample{{params: plain}}
	cases := deploykit.PluralCases(p)
	for _, name := range plurals {
		numbers := []int64{1, 2}
		for _, key := range cases[name] {
			if digits, ok := strings.CutPrefix(key, "="); ok {
				n, _ := strconv.ParseInt(digits, 10, 64)
				if !slices.Contains(numbers, n) {
					numbers = append(numbers, n)
				}
			}
		}
		slices.Sort(numbers)

		var next []sample
		for _, s := range out {
			for _, n := range numbers {
				params := maps.Clone(s.params)
				params[name] = n
				next = append(next, sample{label: s.label + fmt.Sprintf("%s=%d ", name, n), params: params})
			}
		}
		out = next
	}
	return out
}

func firstDiff(want, got []byte) string {
	w, g := strings.Split(string(want), "\n"), strings.Split(string(got), "\n")
	for i := range max(len(w), len(g)) {
		var wl, gl string
		if i < len(w) {
			wl = w[i]
		}
		if i < len(g) {
			gl = g[i]
		}
		if wl != gl {
			return fmt.Sprintf(" from line %d: the file has %q, the code makes %q", i+1, wl, gl)
		}
	}
	return ""
}

const modulePath = "github.com/deploykitdev/deploykit"

type checkedPackage struct {
	Fset  *token.FileSet
	Files []*ast.File
	Info  *types.Info
}

type module struct {
	Packages []*checkedPackage
	exports  map[string]string // export data file by import path
}

var loadModule = sync.OnceValues(func() (*module, error) {
	root, err := os.Getwd() // the root package's directory is the module's
	if err != nil {
		return nil, err
	}
	cmd := exec.Command("go", "list", "-export", "-deps", "-json=ImportPath,Export,Dir,GoFiles,Module", "./...")
	cmd.Dir = root
	out, err := cmd.Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return nil, fmt.Errorf("go list: %v\n%s", err, exit.Stderr)
		}
		return nil, fmt.Errorf("go list: %w", err)
	}

	type listed struct {
		ImportPath, Export, Dir string
		GoFiles                 []string
		Module                  *struct{ Main bool }
	}
	m := &module{exports: map[string]string{}}
	var ours []listed
	var dirs []string
	for dec := json.NewDecoder(bytes.NewReader(out)); dec.More(); {
		var p listed
		if err := dec.Decode(&p); err != nil {
			return nil, fmt.Errorf("go list: %w", err)
		}
		m.exports[p.ImportPath] = p.Export
		if p.Module != nil && p.Module.Main {
			ours = append(ours, p)
			dirs = append(dirs, p.Dir)
		}
	}
	if err := readDirs(root, dirs); err != nil {
		return nil, err
	}

	fset := token.NewFileSet()
	imp := m.importer(fset)
	for _, p := range ours {
		pkg := &checkedPackage{Fset: fset}
		for _, name := range p.GoFiles {
			path := filepath.Join(p.Dir, name)
			src, err := os.ReadFile(path)
			if err != nil {
				return nil, err
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return nil, err
			}
			// Named relative to the module root, so every position in a
			// problem and in the copy sheet is.
			f, err := parser.ParseFile(fset, filepath.ToSlash(rel), src, 0)
			if err != nil {
				return nil, err
			}
			pkg.Files = append(pkg.Files, f)
		}
		if err := pkg.check(p.ImportPath, imp); err != nil {
			return nil, err
		}
		m.Packages = append(m.Packages, pkg)
	}
	return m, nil
})

// readDirs reads each package's directory and those above it, up to
// the module root. go test caches a passing result against the files and
// directories the test itself opened, and the root package imports none
// of the others, so without this a file or package added elsewhere, with
// a message in it, would leave a stale pass in the cache.
func readDirs(root string, dirs []string) error {
	read := map[string]bool{}
	for _, dir := range dirs {
		for ; !read[dir]; dir = filepath.Dir(dir) {
			read[dir] = true
			if _, err := os.ReadDir(dir); err != nil {
				return err
			}
			if dir == root || dir == filepath.Dir(dir) {
				break
			}
		}
	}
	return nil
}

// importer returns an importer that reads the export data go list made.
// It is not safe for concurrent use, so each caller makes its own.
func (m *module) importer(fset *token.FileSet) types.Importer {
	return importer.ForCompiler(fset, "gc", func(path string) (io.ReadCloser, error) {
		file := m.exports[path]
		if file == "" {
			return nil, fmt.Errorf("no export data for %s", path)
		}
		return os.Open(file)
	})
}

func (pkg *checkedPackage) check(path string, imp types.Importer) error {
	pkg.Info = &types.Info{
		Types:      map[ast.Expr]types.TypeAndValue{},
		Uses:       map[*ast.Ident]types.Object{},
		Selections: map[*ast.SelectorExpr]*types.Selection{},
	}
	if _, err := (&types.Config{Importer: imp}).Check(path, pkg.Fset, pkg.Files, pkg.Info); err != nil {
		return fmt.Errorf("type-check %s: %w", path, err)
	}
	return nil
}

func mustLoadModule(tb testing.TB) *module {
	tb.Helper()
	m, err := loadModule()
	if err != nil {
		tb.Fatal(err)
	}
	return m
}

// mustCheckSource type-checks src, one file that may import any package
// the module does, as a package of its own.
func mustCheckSource(tb testing.TB, m *module, src string) *checkedPackage {
	tb.Helper()
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "example.go", src, 0)
	if err != nil {
		tb.Fatal(err)
	}
	pkg := &checkedPackage{Fset: fset, Files: []*ast.File{f}}
	if err := pkg.check("example.com/"+f.Name.Name, m.importer(fset)); err != nil {
		tb.Fatal(err)
	}
	return pkg
}
