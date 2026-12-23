# The root package: domain

The domain is what deploykit does, described without saying how: the things you would explain to someone who has never seen the code. Servers, sites, deployments, users and the operations on them belong here. SQL, HTTP, SSH and YAML don't.

The root holds:
- entity structs;
- service interfaces;
- filter and update structs;
- the error type and its codes;
- context helpers;
- rules that depend only on these.

It imports only the standard library.

## Entity file shape

One file per noun, in this order. The noun used here is an example; the fields are not a design.

```go
package deploykit

// MaxServerNameLen is the longest name a server can have.
const MaxServerNameLen = 100

// Server is a machine that deploykit provisions and deploys to.
type Server struct {
	ID   int    `json:"id"`
	Name string `json:"name"`

	// Sites deployed to this server. Attached by FindServerByID.
	Sites []*Site `json:"sites,omitempty"`

	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// Validate returns an error if the server has invalid fields.
// It only performs basic checks that need no I/O.
func (s *Server) Validate() error {
	if s.Name == "" {
		return Errorf(EINVALID, "Server name required.")
	}
	if utf8.RuneCountInString(s.Name) > MaxServerNameLen {
		return Errorf(EINVALID, "Server name too long.")
	}
	return nil
}

// ServerService represents a service for managing servers.
type ServerService interface {
	// FindServerByID retrieves a server by ID along with its sites.
	// Returns ENOTFOUND if the server does not exist.
	FindServerByID(ctx context.Context, id int) (*Server, error)

	// FindServers retrieves a list of servers by filter. Also returns the
	// total count of matching servers, which may differ from the number
	// returned if filter.Limit is set.
	FindServers(ctx context.Context, filter ServerFilter) ([]*Server, int, error)

	// CreateServer creates a new server and sets server.ID and timestamps.
	CreateServer(ctx context.Context, server *Server) error

	// UpdateServer updates a server. Returns the server's new state even
	// if an error occurs. Returns ENOTFOUND if the server does not exist.
	UpdateServer(ctx context.Context, id int, upd ServerUpdate) (*Server, error)

	// DeleteServer permanently deletes a server.
	// Returns ENOTFOUND if the server does not exist.
	DeleteServer(ctx context.Context, id int) error
}

// ServerFilter represents a filter passed to FindServers.
type ServerFilter struct {
	ID   *int    `json:"id"`
	Name *string `json:"name"`

	Offset int `json:"offset"`
	Limit  int `json:"limit"`
}

// ServerUpdate represents a set of fields to update on a server.
type ServerUpdate struct {
	Name *string `json:"name"`
}
```

Notes on the shape:

- **Fields are primitives, `time.Time`, and other domain types.** No `sql.NullString`, no driver types. JSON tags are a convenience for the control plane's API. The agent's wire messages are separate types in their transport adapter, because they carry a protocol version (see [main.md](main.md#the-agent)).
- **Doc comments on interface methods are the contract.** Each one says which error codes the method returns and which authorization rule applies. Adapters implement to that contract, and mocks are written against it.
- **`Validate()` holds the checks that need no I/O.** The storage adapter calls it before writing. A check that needs the database (a unique name, permission on a related row) belongs in the storage helper, not here. The schema enforces uniqueness, and the helper turns the violation into `ECONFLICT` (see [storage.md](storage.md#helpers-where-the-sql-lives)).
- **Behaviour that needs only domain types may live here**: rules like `CanEditSite(ctx, site) bool`, and workflows that reach the outside world only through root interfaces (see [Workflows](#workflows)). Code that imports a driver or a client library belongs in an adapter.
- **Hiding equals not finding.** Once authorization exists, a row the current user may not see is reported as `ENOTFOUND`, never `EUNAUTHORIZED`, so its existence doesn't leak. `EUNAUTHORIZED` means "log in", or "you can see this but not change it".

## The service interface shape

Nearly every entity gets the same five methods, so they read the same everywhere.

| Method | Returns | Rule |
|---|---|---|
| `Find<Noun>ByID(ctx, id)` | `(*Noun, error)` | Never `nil, nil`. Not found is an error (`ENOTFOUND`), so callers check only `err`. |
| `Find<Noun>s(ctx, filter)` | `([]*Noun, int, error)` | Finding nothing is not an error: return a nil slice and 0. The `int` is the total match count, for pagination. |
| `Create<Noun>(ctx, *Noun)` | `error` | Sets `ID` and timestamps on the argument. Children in the struct (a server's initial sites) are created in the same transaction. |
| `Update<Noun>(ctx, id, <Noun>Update)` | `(*Noun, error)` | Pointer fields: nil means unchanged. Returns the object **even on error**, so a stateless form can show what the user tried to save. |
| `Delete<Noun>(ctx, id)` | `error` | Enforces the same authorization as update. |

- **Filters:** pointer fields, AND-ed together, plus `Offset` and `Limit`. A new filter is a new field, so no caller breaks. Sorting takes a fixed set of named keys (`"name_asc"`, `"updated_at_desc"`), never a raw column.
- **More fields, not more methods:** a new kind of change is a new field on `<Noun>Update`, not a `ReassignServer` method.
- **Storage operations beyond CRUD** (`SetSiteBranch`, `ArchiveServer`) are additional methods on the same interface, named as verbs, documented the same way. An operation that involves more than storage, such as deploying, which needs the agent, is a workflow.
- **Related data:** each method returns "a generally useful set" of it. Always attach the parent (`Site.Server`). Attach children only when there are few and callers nearly always need them. Accept an extra query now and optimise once a path is measured as hot.
- **Transactions stay inside:** each service method is one transaction, and the transaction never crosses the interface. Callers never compose transactions. If two writes must be atomic, they are one method.

## Errors

Errors belong to the domain as much as `Server` does. Three audiences read them:
- the program, which branches on a **code**;
- the user, who reads a **message** written for them;
- the operator, who needs the full chain of wrapped causes in the log.

```go
package deploykit

// Application error codes. They are generic on purpose and map well to
// HTTP status codes. Add one only when a caller must branch on it.
const (
	ECONFLICT       = "conflict"
	EINTERNAL       = "internal"
	EINVALID        = "invalid"
	ENOTFOUND       = "not_found"
	ENOTIMPLEMENTED = "not_implemented"
	EUNAUTHORIZED   = "unauthorized"
)

// Error represents an application-specific error. Any error that is not
// an *Error (a disk failure, a driver error) is reported as EINTERNAL,
// and users see only "Internal error."; the details go to the log.
type Error struct {
	Code    string // machine-readable code
	Message string // human-readable message for the end user
}

func (e *Error) Error() string {
	return fmt.Sprintf("deploykit error: code=%s message=%s", e.Code, e.Message)
}

// ErrorCode unwraps an application error and returns its code.
// Non-application errors always return EINTERNAL.
func ErrorCode(err error) string {
	if err == nil {
		return ""
	}
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	return EINTERNAL
}

// ErrorMessage unwraps an application error and returns its message.
// Non-application errors always return "Internal error."
func ErrorMessage(err error) string {
	if err == nil {
		return ""
	}
	var e *Error
	if errors.As(err, &e) {
		return e.Message
	}
	return "Internal error."
}

// Errorf is a helper function to return an Error with a given code and formatted message.
func Errorf(code string, format string, args ...any) *Error {
	return &Error{Code: code, Message: fmt.Sprintf(format, args...)}
}
```

How each layer uses it:

- **Domain and adapters return codes for the expected failures.** `Validate` returns `EINVALID` with a sentence the user can act on. A lookup that finds nothing returns `ENOTFOUND`.
- **Adapters translate at their edge.** `sql.ErrNoRows` becomes `ENOTFOUND`. A UNIQUE constraint violation becomes `ECONFLICT` with a message ("A server with that name already exists."). The domain never sees `sql.ErrNoRows`. An error leaving an adapter is either a `*deploykit.Error` or something that will be reported as internal.
- **Wrap to describe what you called**, not the function you're in: `fmt.Errorf("find server: %w", err)`. `errors.As` still finds the code through the wrapping, and the operator gets a readable chain. Skip the wrap only when it would repeat the callee's own text.
- **Branch on codes**, not on string matches or driver types: `if deploykit.ErrorCode(err) == deploykit.ENOTFOUND`.
- **One funnel per transport.** HTTP maps the code to a status and writes the message (see [http.md](http.md#errors)). The CLI prints `ErrorMessage` for an `*Error` and the full error otherwise. Only `EINTERNAL` is logged as an error and reported to the operator.
- **No `errors` subpackage, no error code per call site.** Generic codes plus a good message cover nearly everything. Sentinel values (`var ErrX = errors.New(...)`) are for low-level library code. Domain errors are coded.
- **`panic` is for programmer errors only**, such as a nil dependency passed to a constructor. It is never for input or I/O.

## Workflows

Some operations span several services: record a deployment, tell the agent to run it, mark the result, notify someone on failure. No adapter can own that, because adapters don't import each other. So a workflow is a root type, named for its job, that takes root interfaces and does all of its I/O through them. This is domain behaviour that depends only on domain types, exactly like a cache that wraps any `ServerService`.

```go
// Deployer deploys sites to their servers.
type Deployer struct {
	deployments DeploymentService
	agents      AgentService
	notifier    Notifier
}

// NewDeployer returns a Deployer that records deployments in deployments,
// runs them through agents, and reports failures to notifier.
func NewDeployer(deployments DeploymentService, agents AgentService, notifier Notifier) *Deployer {
	return &Deployer{deployments: deployments, agents: agents, notifier: notifier}
}

// DeploySite deploys the site at the given commit and returns the deployment.
func (d *Deployer) DeploySite(ctx context.Context, siteID int, commit string) (*Deployment, error) {
	deployment := &Deployment{SiteID: siteID, Commit: commit, Status: DeploymentPending}
	if err := d.deployments.CreateDeployment(ctx, deployment); err != nil {
		return nil, fmt.Errorf("create deployment: %w", err)
	}
	// ...call d.agents, record each status change, notify on failure.
	return deployment, nil
}
```

- **Steps across systems aren't atomic.** Record each state change (pending → running → succeeded or failed) through the service before and after each remote step. A crash then leaves a row that says where it stopped. Each service call is still one transaction.
- **A background worker is its own workflow type with `Open`/`Close`**, named for its job (`DeploymentWorker` in `deployment_worker.go`), separate from the `Deployer` it drives. Its constructor takes a `*slog.Logger` and the root interfaces it needs, including the `SiteDeployer` interface that `Deployer` satisfies. An exported `PollInterval` has a default, `Open` starts the loop, and `Close` stops it and waits for it. The worker logs a failed iteration and keeps going.
- **Workflows that log take a `*slog.Logger` as a constructor argument**, like any other dependency.
- **Transports call workflows the way they call services: through a root interface.** For example, `type SiteDeployer interface { DeploySite(ctx, siteID int, commit string) (*Deployment, error) }`, which `*Deployer` satisfies and `mock` fakes. The handler takes the interface as an argument, and `cmd` passes the `*Deployer` it built from the concrete adapters.
- **The interfaces a workflow needs** (`AgentService`, `Notifier`) are root interfaces, implemented by adapters (`postmark.Notifier`) and by `mock`.

The noun names in this example (`Deployment`, `AgentService`, `Notifier`) show the shape. They are not a design: agree on the real names and fields with the user.

## Context helpers

Values that travel with a request are set and read through root functions. The key type is unexported, so no other package can collide with it.

```go
type contextKey int

const userContextKey = contextKey(iota + 1)

// NewContextWithUser returns a new context with the given user.
func NewContextWithUser(ctx context.Context, user *User) context.Context {
	return context.WithValue(ctx, userContextKey, user)
}

// UserFromContext returns the current logged-in user, or nil.
func UserFromContext(ctx context.Context) *User {
	user, _ := ctx.Value(userContextKey).(*User)
	return user
}

// UserIDFromContext returns the current logged-in user's ID, or zero.
func UserIDFromContext(ctx context.Context) int {
	if user := UserFromContext(ctx); user != nil {
		return user.ID
	}
	return 0
}
```

Authentication middleware in `http` puts the user in the context. The storage adapter reads it and enforces authorization inside its queries (see [storage.md](storage.md#authorization)). The context carries request-scoped facts, such as the actor or a request ID. Dependencies and optional parameters never go in the context.
