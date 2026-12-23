# Code inside a file

The goal is code that is obvious, not clever. Someone coming back to it later should be able to read it top to bottom without decoding anything.

## Line of sight

The happy path runs down the left edge, and errors and edge cases are indented away from it.

```go
func (s *Thing) Do(ctx context.Context) (*Result, error) {
	if !s.ready {
		return nil, errors.New("not ready")
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	v, err := s.fetch(ctx)
	if err != nil {
		return nil, fmt.Errorf("fetch: %w", err)
	}
	return v.Result(), nil
}
```

- Return early. When you reach for `else`, flip the condition and return from the `if` instead.
- The success return is the last line.
- Use `defer` for unlocking and closing, even on hot paths, unless profiling says otherwise.
- Pull an expression out of the `if` (`v, err := f()`, then `if err != nil`) when a later line needs `v`.

## Naming

- **Use short Go names that read well with the package qualifier**: `Close`, not `TearDown`; `Parse`, not `ParseString`; `deploykit.Server`, not `deploykit.ServerModel`.
- **Name receivers with one or two letters**, the same everywhere for a type.
- **Name a test-helper package after its parent plus `test`**, as the standard library does with `httptest`: `sqlitetest.MustOpenDB(t)`.
- **Lots of identifiers sharing a prefix** (`DockerRun`, `DockerPull`, `DockerClient` in the root) means a dependency is hiding in the wrong layer: move that code into its adapter (`docker.Client`, `Run`, `Pull`).

## Things this codebase doesn't use

Each has a plainer alternative.

| Instead of | Write |
|---|---|
| `new(T)` | `&T{}` |
| named results and bare `return` | explicit returns; if the results need names, return a struct |
| labels and `goto` | a small function or closure that returns |
| unkeyed struct literals | keyed fields: `&Server{Name: "web-1"}` |
| a single-value type assertion that can panic | the two-value form: `v, ok := x.(T)` |
| `init()` with side effects, or a blank `_` import that registers something | an explicit call from `main` (the one exception is a `database/sql` driver import inside `sqlite`) |
| package-level `var`s that change | a field on a value that `run` builds |
| `panic` for errors | a returned error; `panic` is only for a programmer error, with a message naming the misuse |
| channels used for locking | a `sync.Mutex`, locked and unlocked in the same function |
| a goroutine started inside a library call | a synchronous API, so the caller decides; components start goroutines only in `Open` |
| a named middleware or option type | the plain function signature |
| `interface{}` | `any` |

## Abstraction

- **Wait for the third time.** Copy code once, and on the third copy extract it, now that real cases exist to design from.
- **A little copying beats a little dependency.** Before adding a module, check whether the standard library or 30 lines of your own code does the job. Every dependency is something to learn, audit and upgrade.
- **Accept the narrowest type that works** (`io.Writer`, not `*os.File`), and return concrete types.

## Comments

- **Every exported identifier has a doc comment that starts with its name.** A root interface method's comment states its error codes and authorization rule.
- **Comments say why, not what the next line does.** For a hard piece of code, write out the thinking before the code.
