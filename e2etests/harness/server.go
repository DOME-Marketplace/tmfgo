package harness

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/DOME-Marketplace/tmfgo/config"
	"github.com/DOME-Marketplace/tmfgo/pdp"
	handler "github.com/DOME-Marketplace/tmfgo/tmfserver/handler/fiber"
	"github.com/DOME-Marketplace/tmfgo/tmfserver/repository"
	"github.com/DOME-Marketplace/tmfgo/tmfserver/service"
	"github.com/DOME-Marketplace/tmfgo/types"
	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	_ "github.com/mattn/go-sqlite3"
)

// Mode selects how the E2E environment talks to TM Forum storage.
type Mode string

const (
	// ModeLocal runs an in-process server without upstream proxy (offline).
	ModeLocal Mode = "local"
	// ModeProxy runs an in-process server in proxy mode against remoteTMFServer from tmf.yaml.
	ModeProxy Mode = "proxy"
)

var (
	proxyFlag  = flag.String("proxy", "", "proxy mode: false (default offline), true, or both")
	diskDBFlag = flag.Bool("db", false, "use a temporary per-test disk SQLite database file instead of :memory:")
	configFlag = flag.String("config", "", "path to base tmf.yaml config file (defaults to <repoRoot>/tmf.yaml)")
)

func isTruthy(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes":
		return true
	default:
		return false
	}
}

// ModesToRun determines which test modes to execute from -proxy / E2E_PROXY.
// By default tests run offline (ModeLocal) unless proxy is explicitly set to "true" or "both".
func ModesToRun() ([]Mode, error) {
	raw := strings.TrimSpace(*proxyFlag)
	if raw == "" {
		raw = strings.TrimSpace(os.Getenv("E2E_PROXY"))
	}
	switch strings.ToLower(raw) {
	case "", "false":
		return []Mode{ModeLocal}, nil
	case "true":
		return []Mode{ModeProxy}, nil
	case "both":
		return []Mode{ModeLocal, ModeProxy}, nil
	default:
		return nil, fmt.Errorf("invalid -proxy / E2E_PROXY value %q: expected false, true, or both", raw)
	}
}

func useDiskDB() bool {
	return *diskDBFlag || isTruthy(os.Getenv("E2E_DISK_DB"))
}

func resolveConfigPath(t *testing.T) string {
	t.Helper()
	if p := strings.TrimSpace(*configFlag); p != "" {
		return p
	}
	if p := strings.TrimSpace(os.Getenv("E2E_CONFIG")); p != "" {
		return p
	}
	return filepath.Join(findRepoRoot(t), "tmf.yaml")
}

// RunForModes executes fn in a subtest for each active E2E mode.
func RunForModes(t *testing.T, fn func(t *testing.T, env *Env)) {
	t.Helper()
	modes, err := ModesToRun()
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range modes {
		t.Run(string(mode), func(t *testing.T) {
			env := NewEnv(t, mode)
			fn(t, env)
		})
	}
}

// Env holds a running E2E test environment, config, actors, client, token minter, and unique run ID.
type Env struct {
	Mode                Mode
	RunID               string
	Target              types.BaseURL
	OIDC                *MockOIDCServer
	Client              *Client
	Config              *config.Config
	Actors              ActorSet
	ServerOperatorOrgID string
	ServerOperatorDID   string
	DBPath              string
	isExternalTarget    bool
	actorOrgs           map[string]string
}

var (
	slogMu          sync.Mutex
	slogSilenceRefs int
	slogPrev        *slog.Logger
)

func silenceSlog(t *testing.T) {
	t.Helper()
	if IsVerbose() {
		return
	}
	slogMu.Lock()
	if slogSilenceRefs == 0 {
		slogPrev = slog.Default()
		slog.SetDefault(slog.New(slog.DiscardHandler))
	}
	slogSilenceRefs++
	slogMu.Unlock()

	t.Cleanup(func() {
		slogMu.Lock()
		slogSilenceRefs--
		if slogSilenceRefs == 0 && slogPrev != nil {
			slog.SetDefault(slogPrev)
			slogPrev = nil
		}
		slogMu.Unlock()
	})
}

// NewEnv loads the base tmf.yaml configuration, applies controlled E2E overrides,
// starts an isolated in-process server, and registers LIFO cleanup handlers so
// any remaining tracked resources are deleted before the server shuts down.
func NewEnv(t *testing.T, mode Mode) *Env {
	t.Helper()
	silenceSlog(t)

	cfgPath := resolveConfigPath(t)
	cfg, err := config.ReadConfigFile(cfgPath)
	if err != nil {
		t.Fatalf("failed to load base config %q: %v", cfgPath, err)
	}

	opOrgID := strings.TrimPrefix(strings.TrimSpace(cfg.ServerOperatorOrganizationIdentifier), "did:elsi:")
	if opOrgID == "" {
		t.Fatalf("base config %q must define serverOperatorOrganizationIdentifier", cfgPath)
	}
	opDID := strings.TrimSpace(cfg.ServerOperatorDid)
	if opDID == "" {
		opDID = "did:elsi:" + opOrgID
	}
	cfg.ServerOperatorOrganizationIdentifier = opOrgID
	cfg.ServerOperatorDid = opDID

	actors := NewActorSet(cfg)
	runID := uuid.NewString()[:8]
	oidc := NewMockOIDCServer(t)

	// External target mode (run against an already-running server).
	if rawTarget := strings.TrimSpace(os.Getenv("E2E_TARGET_URL")); rawTarget != "" {
		target, err := types.ParseBaseURL(rawTarget)
		if err != nil {
			oidc.Close()
			t.Fatalf("invalid E2E_TARGET_URL %q: %v", rawTarget, err)
		}
		client := NewClient(t, target, oidc, mode, actors.ServerOperatorLEAR)
		env := &Env{
			Mode:                mode,
			RunID:               runID,
			Target:              target,
			OIDC:                oidc,
			Client:              client,
			Config:              cfg,
			Actors:              actors,
			ServerOperatorOrgID: opOrgID,
			ServerOperatorDID:   opDID,
			isExternalTarget:    true,
		}
		t.Cleanup(oidc.Close)
		t.Cleanup(func() { env.CleanupTrackedResources(t) })
		return env
	}

	// Controlled E2E overrides on top of tmf.yaml.
	cfg.VerifierServer = types.MustParseBaseURL(oidc.URL)
	cfg.Features.VerifyJWTSignature = true // Always verify JWT signatures in E2E tests.
	cfg.BackgroudSync = false              // Never run background upstream cloning during tests.

	policyFile := strings.TrimSpace(cfg.PolicyFileName)
	if policyFile == "" {
		policyFile = "auth_policies.star"
	}
	if !filepath.IsAbs(policyFile) {
		policyFile = filepath.Join(filepath.Dir(cfgPath), policyFile)
	}
	cfg.PolicyFileName = policyFile

	if strings.TrimSpace(cfg.AdminToken) == "" {
		cfg.AdminToken = "e2e-ctk-admin-token"
	}
	if cfg.ClonePeriod == 0 {
		cfg.ClonePeriod = config.DefaultClonePeriod
	}

	switch mode {
	case ModeLocal:
		cfg.ProxyEnabled = false
		cfg.Features.GenerateIDOnCreate = true
	case ModeProxy:
		cfg.ProxyEnabled = true
		if rawRemote := strings.TrimSpace(os.Getenv("E2E_REMOTE_TMF_SERVER")); rawRemote != "" {
			parsedRemote, err := types.ParseBaseURL(rawRemote)
			if err != nil {
				oidc.Close()
				t.Fatalf("invalid E2E_REMOTE_TMF_SERVER %q: %v", rawRemote, err)
			}
			cfg.RemoteTMFServer = parsedRemote
		}
		if !cfg.Features.InsideKubeCluster {
			if cfg.RemoteTMFServer.IsZero() {
				oidc.Close()
				t.Fatalf("proxy mode requires remoteTMFServer to be set in %q (or via E2E_REMOTE_TMF_SERVER)", cfgPath)
			}
			if !cfg.RemoteTMFServer.IsHTTPS() {
				oidc.Close()
				t.Fatalf("remoteTMFServer %q must use https://", cfg.RemoteTMFServer.String())
			}
		}
	default:
		oidc.Close()
		t.Fatalf("unsupported E2E mode: %q", mode)
	}

	// Never use cfg.Dbname from tmf.yaml to avoid overwriting developer data.
	if useDiskDB() {
		cfg.Dbname = filepath.Join(t.TempDir(), "tmf-e2e.db")
	} else {
		cfg.Dbname = ":memory:"
	}

	db, err := repository.NewDBService(cfg.Dbname, cfg.ServerOperatorOrganizationIdentifier)
	if err != nil {
		oidc.Close()
		t.Fatalf("failed to create test database %q: %v", cfg.Dbname, err)
	}

	rulesEngine, err := pdp.NewPDPService(&pdp.Config{
		PolicyFileName: cfg.PolicyFileName,
		Debug:          false,
	})
	if err != nil {
		_ = db.Close()
		oidc.Close()
		t.Fatalf("failed to initialize rules engine: %v", err)
	}

	svc, err := service.NewTMFService(cfg, db, rulesEngine)
	if err != nil {
		_ = db.Close()
		oidc.Close()
		t.Fatalf("failed to create TMF service: %v", err)
	}

	app := fiber.New(fiber.Config{
		DisableStartupMessage: true,
		ReadBufferSize:        64 * 1024,
	})
	handler.NewHandler(app, svc)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		_ = db.Close()
		oidc.Close()
		t.Fatalf("failed to bind ephemeral port: %v", err)
	}

	go func() {
		_ = app.Listener(ln)
	}()

	target := types.MustParseBaseURL("http://" + ln.Addr().String())
	client := NewClient(t, target, oidc, mode, actors.ServerOperatorLEAR)

	env := &Env{
		Mode:                mode,
		RunID:               runID,
		Target:              target,
		OIDC:                oidc,
		Client:              client,
		Config:              cfg,
		Actors:              actors,
		ServerOperatorOrgID: opOrgID,
		ServerOperatorDID:   opDID,
		DBPath:              cfg.Dbname,
	}

	// Register cleanups in LIFO order:
	// 1. Registered first -> runs LAST: shut down server, DB, and OIDC mock.
	t.Cleanup(func() {
		_ = app.ShutdownWithTimeout(3 * time.Second)
		_ = db.Close()
		oidc.Close()
	})
	// 2. Registered second -> runs FIRST while the server is still accepting DELETEs.
	t.Cleanup(func() {
		env.CleanupTrackedResources(t)
	})

	return env
}

func actorOrgIDsToSeed(mode Mode, isExternalTarget bool, serverOpOrgID string) []string {
	if mode == ModeLocal && !isExternalTarget {
		return []string{
			serverOpOrgID,
			SellerOrgID,
			BuyerOrgID,
			ForeignOrgID,
		}
	}
	// When proxying or targeting an existing server, assume the server operator
	// organization already exists and never create or delete it.
	return []string{
		SellerOrgID,
		BuyerOrgID,
		ForeignOrgID,
	}
}

func matchesELSIOrgID(org map[string]any, targetOrgID string) bool {
	want := strings.TrimPrefix(strings.TrimSpace(targetOrgID), "did:elsi:")
	if want == "" {
		return false
	}
	if extRefs, ok := org["externalReference"].([]any); ok {
		for _, raw := range extRefs {
			ref, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			nameVal, _ := ref["name"].(string)
			got := strings.TrimPrefix(strings.TrimSpace(nameVal), "did:elsi:")
			if got != "" && strings.EqualFold(got, want) {
				return true
			}
		}
	}
	identList, ok := org["organizationIdentification"].([]any)
	if !ok {
		return false
	}
	for _, raw := range identList {
		ident, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		idVal, _ := ident["identificationId"].(string)
		got := strings.TrimPrefix(strings.TrimSpace(idVal), "did:elsi:")
		if got != "" && strings.EqualFold(got, want) {
			return true
		}
	}
	return false
}

func (e *Env) findOrganizationIDByELSI(ctx context.Context, orgID string) (string, error) {
	bare := strings.TrimPrefix(strings.TrimSpace(orgID), "did:elsi:")
	did := "did:elsi:" + bare

	queries := []url.Values{
		{
			"externalReference.name": {bare},
			"limit":                  {"100"},
		},
		{
			"organizationIdentification.identificationId": {did},
			"limit": {"100"},
		},
		{
			"organizationIdentification.identificationId": {bare},
			"limit": {"100"},
		},
		{
			"limit": {"1000"},
		},
	}

	var lastErr error
	for _, q := range queries {
		resp, list, err := e.Client.List(ctx, e.Actors.Anonymous, "party", "organization", q)
		if err != nil {
			lastErr = err
			continue
		}
		if resp.StatusCode != http.StatusOK {
			lastErr = fmt.Errorf("LIST organization (%s) returned status %d: %s", q.Encode(), resp.StatusCode, resp.String())
			continue
		}
		for _, org := range list {
			if !matchesELSIOrgID(org, bare) {
				continue
			}
			if id, _ := org["id"].(string); strings.TrimSpace(id) != "" {
				return id, nil
			}
		}
	}

	if lastErr != nil {
		return "", fmt.Errorf("could not find organization %s on server: %w", orgID, lastErr)
	}
	return "", fmt.Errorf("organization with ELSI identifier %s not found on server", orgID)
}

// EnsureActorOrganizations creates (once per Env) the standard E2E actor organizations
// as ServerOperatorLEAR so nested relatedParty[].href references exist before dependent writes.
// It always records the real server-assigned organization ID returned by POST (or looked up
// via GET for pre-existing organizations in proxy/external mode).
// In proxy or external target mode, the server operator organization is assumed to already exist
// and is neither created nor deleted. Other created organizations are tracked by Client and
// deleted automatically last in LIFO cleanup.
func (e *Env) EnsureActorOrganizations(t *testing.T) map[string]string {
	t.Helper()
	if e.actorOrgs != nil {
		return e.actorOrgs
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	orgIDs := actorOrgIDsToSeed(e.Mode, e.isExternalTarget, e.ServerOperatorOrgID)
	created := make(map[string]string, len(orgIDs)+1)
	if e.Mode == ModeProxy || e.isExternalTarget {
		opResID, err := e.findOrganizationIDByELSI(ctx, e.ServerOperatorOrgID)
		if err != nil {
			t.Fatalf("failed to look up existing server operator organization %s: %v", e.ServerOperatorOrgID, err)
		}
		created[e.ServerOperatorOrgID] = opResID
	}
	for _, orgID := range orgIDs {
		payload := OrganizationPayload("E2E CTK Org "+orgID, orgID)
		resp, obj, err := e.Client.Create(ctx, e.Actors.ServerOperatorLEAR, "party", "organization", payload)
		if err != nil {
			t.Fatalf("failed to seed actor organization %s: %v", orgID, err)
		}
		if resp.StatusCode == http.StatusCreated {
			id, _ := obj["id"].(string)
			if strings.TrimSpace(id) == "" {
				t.Fatalf("seeded actor organization %s returned empty id in 201 response: %s", orgID, resp.String())
			}
			// ServerOperator organization cannot be deleted; untrack it so LIFO cleanup skips it.
			if orgID == e.ServerOperatorOrgID {
				e.Client.Untrack("party", "organization", id)
			}
			created[orgID] = id
			continue
		}
		// In proxy mode an actor org may already exist upstream; look up its real ID.
		if e.Mode == ModeProxy && resp.StatusCode == http.StatusConflict {
			existingID, lookupErr := e.findOrganizationIDByELSI(ctx, orgID)
			if lookupErr != nil {
				t.Fatalf("actor organization %s returned 409 Conflict and lookup failed: %v", orgID, lookupErr)
			}
			created[orgID] = existingID
			continue
		}
		t.Fatalf("failed to seed actor organization %s: status %d, body: %s", orgID, resp.StatusCode, resp.String())
	}

	e.actorOrgs = created
	return created
}

// OrgResourceID returns the real server-assigned organization resource ID for orgID.
func (e *Env) OrgResourceID(t *testing.T, orgID string) string {
	t.Helper()
	orgs := e.EnsureActorOrganizations(t)
	bare := strings.TrimPrefix(strings.TrimSpace(orgID), "did:elsi:")
	if id, ok := orgs[bare]; ok && id != "" {
		return id
	}
	if id, ok := orgs[orgID]; ok && id != "" {
		return id
	}
	t.Fatalf("organization resource ID not found for %q (known: %v)", orgID, orgs)
	return ""
}

// RelatedPartySeller returns Seller + SellerOperator entries using real server-assigned org IDs.
func (e *Env) RelatedPartySeller(t *testing.T) []map[string]any {
	t.Helper()
	return RelatedPartySeller(
		e.OrgResourceID(t, SellerOrgID), SellerOrgID,
		e.OrgResourceID(t, e.ServerOperatorOrgID), e.ServerOperatorDID,
	)
}

// RelatedPartySellerAndBuyer returns Seller, SellerOperator, Buyer, and BuyerOperator entries
// using real server-assigned org IDs.
func (e *Env) RelatedPartySellerAndBuyer(t *testing.T) []map[string]any {
	t.Helper()
	return RelatedPartySellerAndBuyer(
		e.OrgResourceID(t, SellerOrgID), SellerOrgID,
		e.OrgResourceID(t, e.ServerOperatorOrgID), e.ServerOperatorDID,
		e.OrgResourceID(t, BuyerOrgID), BuyerOrgID,
		e.OrgResourceID(t, e.ServerOperatorOrgID), e.ServerOperatorDID,
	)
}

// EngagedPartySellerAndBuyer returns engagedParty entries for TMF651 agreements using real org IDs.
func (e *Env) EngagedPartySellerAndBuyer(t *testing.T) []map[string]any {
	t.Helper()
	return []map[string]any{
		relatedPartyEntry(e.OrgResourceID(t, SellerOrgID), SellerOrgID, "Seller"),
		relatedPartyEntry(e.OrgResourceID(t, BuyerOrgID), BuyerOrgID, "Buyer"),
	}
}

// CleanupTrackedResources deletes any resources still tracked by the client
// using ServerOperatorLEAR so remote environments are left clean even after failed steps.
func (e *Env) CleanupTrackedResources(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	e.Client.CleanupAll(ctx, t)
}

func findRepoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("failed to get working directory: %v", err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatalf("could not locate repository root (go.mod) from %s", dir)
		}
		dir = parent
	}
}
