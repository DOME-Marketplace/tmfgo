# E2E Conformance Test Kit (CTK)

End-to-end HTTP tests covering the exposed TM Forum v4 APIs and DOME hardcoded authorization policies.

## Layout

- `cmd/ctk/` — consolidated CTK runner that executes `go test`, aggregates summaries across all subpackages via a temp JSONL report file, and prints one unified summary table at the end.
- `harness/` — shared CTK infrastructure:
  - `actors.go` — standard DOME test personas (`Anonymous`, `ServerOperatorLEAR`, `ServerOperatorNoPowers`, `SellerLEAR`, `SellerCreateOnly`, `SellerNoPowers`, `BuyerLEAR`, `ForeignLEAR`, `TamperedSeller`).
  - `oidc.go` — in-process mock OIDC/JWKS server (`/.well-known/openid-configuration`, `/jwks`) with an ephemeral ES256 keypair so tests exercise real JWT signature verification with zero external dependencies.
  - `server.go` — boots an isolated Fiber server (`127.0.0.1:0`), `:memory:` SQLite DB, and real `auth_policies.star`. Silences `slog` in quiet mode and registers LIFO cleanup so tracked objects are deleted before shutdown.
  - `client.go` — HTTP client built on `htc` + `types.BaseURL`/`types.RequestURL` with automatic create/delete resource tracking.
  - `report.go` — CTK step logger (`[STEP N] [OP] -> PASS/FAIL`), per-scenario summary reporter, JSONL export (`E2E_REPORT_FILE`), and consolidated table formatter.
  - `fixtures.go` — valid TMF v4 payload builders tagged with `e2e-ctk-<runID>`.
- `public/` — `productOffering`, `productSpecification`, and negotiated private `productOffering`.
- `private/` — `productOrder` and `agreement`.
- `special/` — `category`, `organization`, and `individual`.

## Running

### Recommended: Consolidated CTK Runner

```bash
# Clean summary-only output (default: quiet server logs, consolidated table at the end)
go run ./e2etests/cmd/ctk -race

# Full diagnostic output (server logs + every [STEP N] line live, plus consolidated summary at the end)
go run ./e2etests/cmd/ctk -v

# Proxy mode against DOME SBX (RemoteTMFServer: https://tmf.dome-marketplace-sbx.org)
go run ./e2etests/cmd/ctk -mode=dome_dev

# Run both Standalone and DOME SBX proxy modes
go run ./e2etests/cmd/ctk -mode=both
```

Runner flags:
- `-v` — verbose diagnostic mode (sets `E2E_VERBOSE=1` and passes `-v` to `go test`).
- `-mode` — E2E mode (`standalone`, `dome_dev`, or `both`).
- `-target` — run against an already-running external server URL (sets `E2E_TARGET_URL`).
- `-race` — pass `-race` to `go test`.
- `-run` — pass `-run <pattern>` to `go test`.
- `-count` — pass `-count=<count>` to `go test` (defaults to `1` so cached results don't skip reporting).
- `-timeout` — pass `-timeout=<timeout>` to `go test` (defaults to `120s`).
- `-report` — optional path to persist the JSONL report file (otherwise a temporary file is used and removed on exit).

### Direct `go test` Invocation

```bash
# Default: quiet offline Standalone mode (in-memory SQLite)
go test -race ./e2etests/...

# Verbose diagnostic output
E2E_VERBOSE=1 go test -v -race ./e2etests/...

# Proxy mode against DOME SBX
E2E_MODE=dome_dev go test ./e2etests/...

# Run both Standalone and DOME SBX proxy modes
E2E_MODE=both go test ./e2etests/...
# (or shorthand: E2E_DOME_SBX=1 go test ./e2etests/...)

# Run against an already-running external server (future CTK mode)
E2E_TARGET_URL=https://your-server.example.org go test ./e2etests/...
```

Optional overrides:
- `E2E_VERBOSE` — set to `1`, `true`, or `yes` to enable server `slog` output and passing `[STEP N]` logs.
- `E2E_REPORT_FILE` — path to a JSONL file where scenario summaries are appended for cross-package aggregation.
- `E2E_REMOTE_TMF_SERVER` — override the upstream TMF URL in `dome_dev` mode (defaults to `https://tmf.dome-marketplace-sbx.org`).

## Cleanup Policy (DOME SBX)

Every resource created with `201 Created` is automatically registered with the harness client and tagged with `e2e-ctk-<runID>`. On test exit (even if a step fails early), `t.Cleanup` deletes any still-tracked resource using `ServerOperatorLEAR` before shutting down the in-process server.
