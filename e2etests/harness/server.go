package harness

import (
	"context"
	"log/slog"
	"net"
	"net/http"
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
	// ModeStandalone runs an in-process server backed solely by an in-memory SQLite database.
	ModeStandalone Mode = "standalone"
	// ModeDOMEDev runs an in-process server in proxy mode against the DOME SBX environment.
	ModeDOMEDev Mode = "dome_dev"
)

const defaultDOMESBXURL = "https://tmf.dome-marketplace-sbx.org"

// ModesToRun determines which test modes to execute from E2E_MODE / E2E_DOME_SBX.
func ModesToRun() []Mode {
	if os.Getenv("E2E_DOME_SBX") == "1" {
		return []Mode{ModeStandalone, ModeDOMEDev}
	}
	switch strings.ToLower(strings.TrimSpace(os.Getenv("E2E_MODE"))) {
	case "", "standalone":
		return []Mode{ModeStandalone}
	case "dome_dev", "domedev", "sbx":
		return []Mode{ModeDOMEDev}
	case "both", "all":
		return []Mode{ModeStandalone, ModeDOMEDev}
	default:
		return []Mode{ModeStandalone}
	}
}

// RunForModes executes fn in a subtest for each active E2E mode.
func RunForModes(t *testing.T, fn func(t *testing.T, env *Env)) {
	t.Helper()
	for _, mode := range ModesToRun() {
		t.Run(string(mode), func(t *testing.T) {
			env := NewEnv(t, mode)
			fn(t, env)
		})
	}
}

// Env holds a running E2E test environment, client, token minter, and unique run ID.
type Env struct {
	Mode      Mode
	RunID     string
	Target    types.BaseURL
	OIDC      *MockOIDCServer
	Client    *Client
	actorOrgs map[string]string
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

// NewEnv starts an isolated E2E test environment and registers LIFO cleanup handlers
// so any remaining tracked resources are deleted before the server shuts down.
func NewEnv(t *testing.T, mode Mode) *Env {
	t.Helper()
	silenceSlog(t)

	runID := uuid.NewString()[:8]
	oidc := NewMockOIDCServer(t)

	// External target mode (future CTK runner against an already-running server).
	if rawTarget := strings.TrimSpace(os.Getenv("E2E_TARGET_URL")); rawTarget != "" {
		target, err := types.ParseBaseURL(rawTarget)
		if err != nil {
			oidc.Close()
			t.Fatalf("invalid E2E_TARGET_URL %q: %v", rawTarget, err)
		}
		client := NewClient(t, target, oidc, mode)
		env := &Env{
			Mode:   mode,
			RunID:  runID,
			Target: target,
			OIDC:   oidc,
			Client: client,
		}
		t.Cleanup(oidc.Close)
		t.Cleanup(func() { env.CleanupTrackedResources(t) })
		return env
	}

	repoRoot := findRepoRoot(t)
	cfg := &config.Config{
		Environment:                          config.DOME_DEV,
		ServerOperatorOrganizationIdentifier: ServerOperatorOrgID,
		ServerOperatorDid:                    ServerOperatorDID,
		ServerOperatorName:                   "ALTIA CONSULTORES SA",
		ServerOperatorCountry:                "ES",
		LEARPower:                            PowerLEAR,
		ProductCreatePower:                   PowerCreate,
		ProductUpdatePower:                   PowerUpdate,
		ProductDeletePower:                   PowerDelete,
		PolicyFileName:                       filepath.Join(repoRoot, "auth_policies.star"),
		VerifierServer:                       types.MustParseBaseURL(oidc.URL),
		Dbname:                               ":memory:",
		AdminToken:                           "e2e-ctk-admin-token",
		ClonePeriod:                          config.DefaultClonePeriod,
		Features: config.Features{
			VerifyJWTSignature: true,
		},
	}

	switch mode {
	case ModeStandalone:
		cfg.ProxyEnabled = false
		cfg.Features.GenerateIDOnCreate = true
	case ModeDOMEDev:
		remoteURL := strings.TrimSpace(os.Getenv("E2E_REMOTE_TMF_SERVER"))
		if remoteURL == "" {
			remoteURL = defaultDOMESBXURL
		}
		parsedRemote, err := types.ParseBaseURL(remoteURL)
		if err != nil {
			oidc.Close()
			t.Fatalf("invalid remote TMF server URL %q: %v", remoteURL, err)
		}
		cfg.ProxyEnabled = true
		cfg.RemoteTMFServer = parsedRemote
		cfg.Features.RetrieveLocalFirst = true
	default:
		oidc.Close()
		t.Fatalf("unsupported E2E mode: %q", mode)
	}

	db, err := repository.NewDBService(":memory:", cfg.ServerOperatorOrganizationIdentifier)
	if err != nil {
		oidc.Close()
		t.Fatalf("failed to create in-memory database: %v", err)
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
	client := NewClient(t, target, oidc, mode)

	env := &Env{
		Mode:   mode,
		RunID:  runID,
		Target: target,
		OIDC:   oidc,
		Client: client,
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

// EnsureActorOrganizations creates (once per Env) the standard E2E actor organizations
// as ServerOperatorLEAR so nested relatedParty[].href references exist before dependent writes.
// Created organizations are tracked by Client and deleted automatically last in LIFO cleanup.
func (e *Env) EnsureActorOrganizations(t *testing.T) map[string]string {
	t.Helper()
	if e.actorOrgs != nil {
		return e.actorOrgs
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	orgIDs := []string{
		ServerOperatorOrgID,
		SellerOrgID,
		BuyerOrgID,
		ForeignOrgID,
	}
	created := make(map[string]string, len(orgIDs))
	for _, orgID := range orgIDs {
		payload := OrganizationPayload("E2E CTK Org "+orgID, orgID)
		resp, obj, err := e.Client.Create(ctx, Actors.ServerOperatorLEAR, "party", "organization", payload)
		if err != nil {
			t.Fatalf("failed to seed actor organization %s: %v", orgID, err)
		}
		if resp.StatusCode == http.StatusCreated {
			id, _ := obj["id"].(string)
			created[orgID] = id
			continue
		}
		// In proxy mode an actor org may already exist upstream; treat 409 as already present.
		if e.Mode == ModeDOMEDev && resp.StatusCode == http.StatusConflict {
			created[orgID] = "urn:ngsi-ld:organization:did:elsi:" + orgID
			continue
		}
		t.Fatalf("failed to seed actor organization %s: status %d, body: %s", orgID, resp.StatusCode, resp.String())
	}

	e.actorOrgs = created
	return created
}

// CleanupTrackedResources deletes any resources still tracked by the client
// using ServerOperatorLEAR so DOME SBX is left clean even after failed steps.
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
