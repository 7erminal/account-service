# Account service tracing notes

## Operational decisions and limits

- `LOG_LEVEL` controls normal JSON slog output; the single `http_request` record
  stays at info regardless of that setting. Output is stdout. `orm.Debug` is
  always disabled (including production). Beego's access flag is enabled only
  to suppress its separate dev-mode diagnostic; an always-skip filter suppresses
  all built-in access records, including static ones.
- The only reference to the previous `../logs/account_service.log` was the
  file adapter in `main.go`; it was removed. Deployment log shippers outside
  this checkout should be checked for that path.
- Legacy response bodies and status codes are unchanged; response headers
  provide the request ID. The standard nested error is used for new error paths
  and panics only. The optional legacy-body feature was not implemented because
  no body change was requested in this change.
- For a panic after headers were sent, the server cannot replace the response:
  it logs the panic and retains the already-sent status/body. The panic value
  itself is deliberately not logged; stack locations contain no arguments.
- The pinned gateway module lacks Resolve, Detached, Forwarder and queue APIs.
  See `go-common/README.md`. Future clients must install
  `observability.TraceTransport`, and set `INTERNAL_TRACE_HOSTS` to exact,
  comma-separated internal DNS hostnames. The transport strips preexisting trace
  headers and rechecks the allowlist on every hop, including redirects. Empty
  allowlist means no forwarding. No outbound service HTTP hosts (internal or
  external), cache client, queue publisher/consumer, scheduler, application
  background goroutine, or startup job was found in this checkout. MySQL is the
  only configured outbound dependency; its configured host is localhost in the
  checked-in dev configuration. No tracing headers are sent to the database.
- The active account and customer-account-anomaly controller model calls now
  use bounded request contexts for reads and bounded `WithoutCancel` contexts
  for writes. Other generated model functions, and controllers not mounted by
  `routers/router.go`, are not migrated. The pinned module has no queue helpers;
  queue propagation is not implemented in the absence of a producer/consumer.
- Credit/debit and balance update are read-modify-write operations without an
  enclosing transaction or atomic update; credit/debit then separately insert
  history. Concurrent requests can lose updates, and a history failure can
  occur after the balance changed. No in-service retry was found; a caller retry
  after a timeout or partial failure can double-credit/debit. No behavior was
  changed to address this; review separately before production.

## Existing unsafe log sites (locations refer to the base revision)

- `controllers/customer_accounts.go:54` logged serialized customer details;
  `:122,136-139,220,235-238` logged amounts, balances and account objects;
  `:157,256` logged history objects; `:311-313` logged a request body;
  `:467,474,568` logged query maps or customer-account data. These request logs
  have been removed or replaced with safe business-ID events.
- `models/customer_accounts.go:72,118` logged a query map/query builder;
  `models/customers.go:142,146,180` logged query details. Beego adapter discards
  messages and arguments; active account-query calls were removed outright.
- `main.go:24` enabled ORM SQL debug and potentially SQL parameters. Disabled.
  Beego's former default panic recovery could log request URLs and panic values,
  and render stack data in dev. Replaced.

Remaining non-migrated Beego log calls: `models/customers.go:95,97,106,108,139,146,150,177,184,242,244,253,262,264,273` in inactive
lookup/list functions, and `utils/logger.go:13,15,17`; Beego framework internals also log.
They go through the adapter with only level and source file/line, and empty IDs
when no request context is available. Generated model row-count `fmt.Println`
statements were removed. No raw message/arguments are passed to the adapter's
slog record. Framework initialization before application configuration remains
controlled by Beego; launch from the configured working directory.

## Verification

Go 1.22 is already required in `go.mod`; there was no Go-version bump or separate
commit. CI still declares Go 1.20, although its deployment step invokes Go on a
remote host; update CI/server versions as part of the planned deployment upgrade.
No `go.sum` was changed. New imports are standard-library context, JSON, slog,
HTTP, runtime, hashing and related helpers; existing Beego packages; and the
pinned `github.com/msys/go-common/trace` (which itself imports `github.com/google/uuid`).
The pinned module needs `go mod tidy` to add UUID checksums.

Validation in this environment used Go 1.24.11 installed outside the checkout
and a temporary copy of the repository with temporary `replace` directives for
Go module hosts blocked by the sandbox. The source and the pinned files were
unchanged in that copy. Commands and outcomes:

- `go test -mod=mod -vet=off -race ./...`: passed on the temporary copy.
- `go build -mod=mod .`: passed on the temporary copy.
- `go test -mod=mod ./...`: failed at an existing vet error in
  `models/customers.go` (`fmt.Sprintf` with a string argument and `%d`).
- `go build -mod=mod ./...`: failed because existing
  `database/migrations` files declare `package main` without a main function.
- `(cd go-common && go test -mod=mod ./...)`: the pinned gateway module's
  existing `TestStripInternalHeaders_DirectFacing` fails because the pinned
  implementation sets `X-Forwarded-Host`; the identical source was not edited.
  This service does not call `StripInternalHeaders`.

The temporary copy's module replacements are not part of the deliverable. To
validate in a normally networked checkout after upgrading Go, run:

```sh
go mod tidy
go build .
go test -race -vet=off ./...
go test ./...                      # currently reports the existing vet error
(cd go-common && go mod tidy && go test ./...)  # pinned upstream failure above
```

`customer_account_anomalies` currently also has update/delete endpoints; if the
proposed creation metadata is eventually added, those operations must not
rewrite it. The history model likewise contains update/delete helpers.
