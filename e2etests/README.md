# E2E Conformance Test Kit (CTK)

End-to-end HTTP tests covering the exposed TM Forum v4 APIs and DOME hardcoded authorization policies.

By default, tests load the repository root [`tmf.yaml`](../tmf.yaml) as their base configuration and run **offline** against an in-memory SQLite database.

## Running

### Recommended: Consolidated CTK Runner

```bash
# Default: offline (proxy=false), in-memory SQLite, quiet summary-only output
go run ./e2etests/cmd/ctk -race

# Full diagnostic output (server logs + every [STEP N] line live, plus consolidated summary at the end)
go run ./e2etests/cmd/ctk -v

# Use a temporary per-test SQLite file on disk (never touches dbname from tmf.yaml)
go run ./e2etests/cmd/ctk -db -race

# Enable proxy mode (uses remoteTMFServer from tmf.yaml)
go run ./e2etests/cmd/ctk -proxy=true -timeout=180s

# Run both offline and proxy passes, with results reported for each pass
go run ./e2etests/cmd/ctk -proxy=both -timeout=180s

# Override the upstream TMF URL in proxy mode (e.g., domepre)
E2E_REMOTE_TMF_SERVER=https://tmforum.dome-marketplace-dev2.org \
  go run ./e2etests/cmd/ctk -proxy=true -timeout=180s

# Use an alternate base YAML config file
go run ./e2etests/cmd/ctk -config=/path/to/tmf.yaml -race
```

Runner flags:
- `-proxy` — proxy mode: `false` (default, offline), `true` (proxy using `remoteTMFServer` from `tmf.yaml`), or `both` (runs offline first, then proxy).
- `-db` — use a temporary per-test disk SQLite database file instead of `:memory:` (never uses `dbname` from `tmf.yaml`).
- `-config` — path to base `tmf.yaml` file (defaults to `<repoRoot>/tmf.yaml`).
- `-v` — verbose diagnostic mode (sets `E2E_VERBOSE=1` and passes `-v` to `go test`).
- `-target` — run against an already-running external server URL (sets `E2E_TARGET_URL`).
- `-race` — pass `-race` to `go test`.
- `-run` — pass `-run <pattern>` to `go test`.
- `-count` — pass `-count=<count>` to `go test` (defaults to `1` so cached results don't skip reporting).
- `-timeout` — pass `-timeout=<timeout>` to `go test` (defaults to `120s`).
- `-report` — optional path to persist the JSONL report file (otherwise a temporary file is used and removed on exit).

### Direct `go test` Invocation

The `-proxy`, `-db`, and `-config` flags are also available directly on `go test`:

```bash
# Default: offline, in-memory SQLite
go test -race ./e2etests/...

# Offline with temporary per-test disk SQLite database
go test -race ./e2etests/... -proxy=false -db=true

# Proxy mode (or both)
go test ./e2etests/... -proxy=true
go test ./e2etests/... -proxy=both

# Verbose diagnostic output
E2E_VERBOSE=1 go test -v -race ./e2etests/...

# Alternate base config file
go test -race ./e2etests/... -config=/path/to/tmf.yaml

# Run against an already-running external server (future CTK mode)
E2E_TARGET_URL=https://your-server.example.org go test ./e2etests/...
```

Optional environment variables:
- `E2E_PROXY` — same as `-proxy` (`false`, `true`, or `both`).
- `E2E_DISK_DB` — set to `1`, `true`, or `yes` (same as `-db=true`).
- `E2E_CONFIG` — same as `-config`.
- `E2E_VERBOSE` — set to `1`, `true`, or `yes` to enable server `slog` output and passing `[STEP N]` logs.
- `E2E_REPORT_FILE` — path to a JSONL file where scenario summaries are appended for cross-package aggregation.
- `E2E_REMOTE_TMF_SERVER` — override `remoteTMFServer` from `tmf.yaml` when running with `-proxy=true` or `-proxy=both`.

## Cleanup Policy (Proxy Mode)

Every resource created with `201 Created` is automatically registered with the harness client and tagged with `e2e-ctk-<runID>`. On test exit (even if a step fails early), `t.Cleanup` deletes any still-tracked resource in reverse creation order (LIFO) using `ServerOperatorLEAR` before shutting down the in-process server.

In proxy mode (or when using `E2E_TARGET_URL`), the **server operator organization** is assumed to already exist on the backend server and is **never** created or deleted by the tests; only derived test organizations (`Seller`, `Buyer`, `Foreign`) are created and cleaned up.

---

## For Test Developers

### Base Configuration (`tmf.yaml`) & Overrides

`harness.NewEnv` loads `<repoRoot>/tmf.yaml` (or `-config` / `E2E_CONFIG`) via `config.ReadConfigFile` and derives:
- **Server operator identity & powers** (`serverOperatorOrganizationIdentifier`, `serverOperatorDid`, `serverOperatorName`, `serverOperatorCountry`, `learPower`, `productCreatePower`, `productUpdatePower`, `productDeletePower`) — used by `harness.NewActorSet(cfg)` to build `env.Actors`.
- **`features.offeringLaunchOnlyByAdmin`** — respected as configured in `tmf.yaml`. When `true`, tests expect `SellerLEAR` launches to return `403 Forbidden` and use `ServerOperatorLEAR` to launch offerings.
- **`remoteTMFServer`** — used in `proxy` mode (required to be non-empty and `https://` unless `insideKubeCluster: true` or overridden with `E2E_REMOTE_TMF_SERVER`).

For isolation and safety, the harness always overrides:
- **`proxyEnabled`** — forced to `false` in `ModeLocal` (default) and `true` in `ModeProxy` (with `generateIDOnCreate: true` in `ModeLocal`).
- **`dbname`** — **never** uses the path from `tmf.yaml`. Defaults to `:memory:`; with `-db=true` / `E2E_DISK_DB=1`, uses a per-test temp file (`filepath.Join(t.TempDir(), "tmf-e2e.db")`).
- **`verifierServer`** — overridden to the in-process mock OIDC/JWKS server.
- **`features.verifyJWTSignature`** — always forced to `true`.
- **`backgroundSync`** — always forced to `false`.
- **`policyFileName`** — resolved relative to the config file's directory (defaulting to `auth_policies.star`).
- **`adminToken` / `clonePeriod`** — defaulted if empty/zero.

### Architecture & Package Layout

The test suite is split into separate Go packages so scenarios can grow cleanly without mixing domains:

- `cmd/ctk/main.go` — CLI wrapper around `go test`. Creates a temporary JSONL report file, sets `E2E_REPORT_FILE`, forwards `-proxy` / `-db` / `-config` as env vars, runs `./e2etests/...`, prints one consolidated summary table (even on failures), removes the temp file, and preserves `go test`'s exit code.
- `harness/` — shared CTK infrastructure:
  - `actors.go` — `NewActorSet(cfg)` builds the 9 DOME test personas (`Anonymous`, `ServerOperatorLEAR`, `ServerOperatorNoPowers`, `SellerLEAR`, `SellerCreateOnly`, `SellerNoPowers`, `BuyerLEAR`, `ForeignLEAR`, `TamperedSeller`) dynamically from `tmf.yaml`.
  - `oidc.go` — in-process mock OIDC/JWKS server (`/.well-known/openid-configuration`, `/jwks`) with an ephemeral ES256 keypair so tests exercise real JWT signature verification with zero external dependencies.
  - `server.go` — flag/mode selection (`ModesToRun`, `RunForModes`), `tmf.yaml` loading and overrides (`NewEnv` on `127.0.0.1:0`, real `auth_policies.star`), quiet-mode `slog` silencing, `EnsureActorOrganizations(t)`, and LIFO cleanup registration.
  - `client.go` — HTTP client built on `htc` + `types.BaseURL`/`types.RequestURL` with `Create`, `Get`, `List`, `Patch`, `Delete` helpers and automatic create/delete resource tracking (cleaning up with `ServerOperatorLEAR`).
  - `fixtures.go` — valid TMF v4 payload builders (`RelatedPartySeller`, `RelatedPartySellerAndBuyer`, `ProductOfferingPayload`, `ProductSpecificationPayload`, `ProductOrderPayload`, `AgreementPayload`, `CategoryPayload`, `OrganizationPayload`, `IndividualPayload`).
  - `report.go` — `Scenario` (`Step` / `RequireStep`), `Step` assertion helpers (`NoError`, `Status`, `StatusIn`, `Equal`, `NonEmpty`, `True`, `Fail`), JSONL export (`E2E_REPORT_FILE`), and consolidated table formatting.
  - `report_test.go`, `server_test.go` — unit tests for reporting, mode parsing, `tmf.yaml` overrides, temp disk DB isolation, and custom config propagation.
- `public/public_test.go` — `productOffering`, `productSpecification`, negotiated private `productOffering`, and nested `href` reference validation (`TestHrefReferenceValidation_CTK`).
- `private/private_test.go` — `productOrder` and `agreement`.
- `special/special_test.go` — `category`, `organization`, and `individual`.

### Test Execution Lifecycle

Each test wraps its logic in `harness.RunForModes(t, func(t *testing.T, env *harness.Env) { ... })`:

1. **Environment setup (`NewEnv`)** — silences `slog` unless `E2E_VERBOSE` is set (restored last in cleanup), loads `tmf.yaml` with overrides, starts the mock OIDC/JWKS server, and starts an isolated in-process `tmfgo` server bound to `127.0.0.1:0` in `local` or `proxy` mode.
2. **Actor organizations (`env.EnsureActorOrganizations(t)`)** — creates the standard actor `organization` records once per `Env` as `env.Actors.ServerOperatorLEAR` (tolerating `409 Conflict` in `proxy` mode). In `proxy` or external target mode, the server operator organization is assumed to already exist and is neither created nor deleted. This satisfies `tmfgo`'s recursive nested `href` existence check on `relatedParty[].href`.
3. **Scenario & steps (`harness.NewScenario`)** — runs steps via:
   - `s.Step(name, fn)` — records failures and continues executing subsequent steps.
   - `s.RequireStep(name, fn)` — aborts the scenario immediately (`t.FailNow()`) if a prerequisite fails.
4. **Cross-package reporting** — when `Scenario.PrintSummary()` runs in `t.Cleanup`, it logs the per-scenario box and, if `E2E_REPORT_FILE` is set, appends one JSON line (`O_APPEND`) so parallel test packages aggregate cleanly in `cmd/ctk`.
5. **LIFO cleanup** — `CleanupTrackedResources` runs *first* (deleting dependent resources before prerequisite offerings and actor organizations while the server is still up), then the Fiber server, SQLite DB, and mock OIDC server shut down (and `t.TempDir()` removes any temp disk DB), and finally `slog` is restored.

### Extending & Modifying the Tests

- **Add a new CTK scenario:** add a `TestX_CTK` function in `public/`, `private/`, `special/`, or a new subfolder under `e2etests/`. Use `env.Actors.*` and `env.ServerOperatorDID` (not hardcoded constants). Because `cmd/ctk` runs `./e2etests/...`, new packages are discovered automatically.
- **Respect `offeringLaunchOnlyByAdmin`:** when creating or patching a `productOffering` to `"Launched"`, check `env.Config.Features.OfferingLaunchOnlyByAdmin` and expect `403` for `SellerLEAR` (launching as `env.Actors.ServerOperatorLEAR` instead) when `true`.
- **Add or update payload builders:** edit `harness/fixtures.go`. Remember that `tmfgo` strictly validates:
  - `RelatedParty` entries (`relatedParty` and `engagedParty`) must contain non-empty `id`, `name`, `role`, and `@referredType` (use `relatedPartyEntry` / `RelatedPartySeller` / `RelatedPartySellerAndBuyer`).
  - Nested `href` fields must be either existing `urn:ngsi-ld:...` URNs or reachable `http(s)://` URLs — create prerequisite objects first (and call `env.EnsureActorOrganizations(t)`).
- **Add a new test persona:** add a field to `ActorSet` and initialize it inside `NewActorSet(cfg)` in `harness/actors.go`.
- **Debug a single scenario with full logs:**
  ```bash
  go run ./e2etests/cmd/ctk -v -run TestProductOrder_CTK
  ```
