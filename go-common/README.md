# Pinned gateway trace module

`go.mod`, `trace/trace.go`, and `trace/trace_test.go` are byte-identical copies from
`7erminal/msys_mobilization_gateway` commit `a79a370ee178066e3f5a163ce69f0813cb6b249c`.
Do not edit the copies. Replace the local module with a published shared module when available.
`go test ./observability` checks SHA-256 digests of all three files.

The pinned API provides `SanitizeHeader`, `NewID`, `WithIDs`, `FromContext`,
`Logger`, `ApplyToHeader`, `ApplyToRequest` and `StandardError`; it does not
provide `Sanitize`, `Resolve`, `With`, `From`, `SetResponseHeaders`, `Detached`,
`Forwarder` or queue helpers. Service integration is outside this directory.
