package harness

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/DOME-Marketplace/tmfgo/types"
)

func TestModesToRun(t *testing.T) {
	cases := []struct {
		name    string
		envVal  string
		want    []Mode
		wantErr bool
	}{
		{"default offline", "", []Mode{ModeLocal}, false},
		{"explicit false", "false", []Mode{ModeLocal}, false},
		{"explicit FALSE", "  FALSE ", []Mode{ModeLocal}, false},
		{"explicit true", "true", []Mode{ModeProxy}, false},
		{"explicit both", "both", []Mode{ModeLocal, ModeProxy}, false},
		{"invalid value", "maybe", nil, true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			origProxy := *proxyFlag
			*proxyFlag = ""
			t.Cleanup(func() { *proxyFlag = origProxy })

			t.Setenv("E2E_PROXY", tc.envVal)
			got, err := ModesToRun()
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error for E2E_PROXY=%q, got nil", tc.envVal)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error for E2E_PROXY=%q: %v", tc.envVal, err)
			}
			if !slices.Equal(got, tc.want) {
				t.Fatalf("ModesToRun() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestNewEnv_UsesBaseYAMLWithOverrides(t *testing.T) {
	origDiskDB := *diskDBFlag
	origConfig := *configFlag
	*diskDBFlag = false
	*configFlag = ""
	t.Cleanup(func() {
		*diskDBFlag = origDiskDB
		*configFlag = origConfig
	})

	t.Setenv("E2E_DISK_DB", "")
	t.Setenv("E2E_CONFIG", "")
	t.Setenv("E2E_TARGET_URL", "")

	env := NewEnv(t, ModeLocal)

	if env.Config.Features.VerifyJWTSignature != true {
		t.Errorf("expected VerifyJWTSignature to be forced true, got false")
	}
	if env.Config.BackgroudSync != false {
		t.Errorf("expected BackgroudSync to be forced false, got true")
	}
	if env.DBPath != ":memory:" {
		t.Errorf("expected default DBPath to be :memory:, got %q", env.DBPath)
	}
	if env.Config.ProxyEnabled != false {
		t.Errorf("expected ProxyEnabled false in ModeLocal, got true")
	}
	if env.Actors.ServerOperatorLEAR.OrgID != env.ServerOperatorOrgID {
		t.Errorf("ServerOperatorLEAR.OrgID = %q, want %q", env.Actors.ServerOperatorLEAR.OrgID, env.ServerOperatorOrgID)
	}
	if len(env.Actors.ServerOperatorLEAR.Powers) != 1 || env.Actors.ServerOperatorLEAR.Powers[0].Domain != env.Config.LEARPower.Domain {
		t.Errorf("ServerOperatorLEAR powers %+v do not match config LEARPower %+v", env.Actors.ServerOperatorLEAR.Powers, env.Config.LEARPower)
	}
}

func TestNewEnv_DiskDBUsesTempFile(t *testing.T) {
	t.Setenv("E2E_DISK_DB", "1")
	t.Setenv("E2E_CONFIG", "")
	t.Setenv("E2E_TARGET_URL", "")

	env := NewEnv(t, ModeLocal)

	if env.DBPath == ":memory:" {
		t.Fatalf("expected temp disk DB path when E2E_DISK_DB=1, got :memory:")
	}
	if strings.Contains(env.DBPath, filepath.Join("data", "tmf.lcl.db")) {
		t.Fatalf("test DBPath %q must never point to tmf.yaml dbname", env.DBPath)
	}
	if _, err := os.Stat(env.DBPath); err != nil {
		t.Fatalf("expected temp SQLite file %q to exist: %v", env.DBPath, err)
	}
}

func TestNewEnv_CustomConfigPropagatesLaunchFlag(t *testing.T) {
	repoRoot := findRepoRoot(t)
	raw, err := os.ReadFile(filepath.Join(repoRoot, "tmf.yaml"))
	if err != nil {
		t.Fatalf("read tmf.yaml: %v", err)
	}
	modified := strings.Replace(string(raw), "offeringLaunchOnlyByAdmin: false", "offeringLaunchOnlyByAdmin: true", 1)
	if modified == string(raw) {
		t.Fatalf("could not find offeringLaunchOnlyByAdmin: false in tmf.yaml")
	}

	tmpDir := t.TempDir()
	cfgPath := filepath.Join(tmpDir, "tmf.yaml")
	policyPath := filepath.Join(tmpDir, "auth_policies.star")
	policyBytes, err := os.ReadFile(filepath.Join(repoRoot, "auth_policies.star"))
	if err != nil {
		t.Fatalf("read auth_policies.star: %v", err)
	}
	if err := os.WriteFile(cfgPath, []byte(modified), 0o644); err != nil {
		t.Fatalf("write temp config: %v", err)
	}
	if err := os.WriteFile(policyPath, policyBytes, 0o644); err != nil {
		t.Fatalf("write temp policy: %v", err)
	}

	t.Setenv("E2E_CONFIG", cfgPath)
	t.Setenv("E2E_DISK_DB", "")
	t.Setenv("E2E_TARGET_URL", "")

	env := NewEnv(t, ModeLocal)
	if !env.Config.Features.OfferingLaunchOnlyByAdmin {
		t.Fatalf("expected OfferingLaunchOnlyByAdmin=true from custom tmf.yaml")
	}
}

func TestActorOrgIDsToSeed(t *testing.T) {
	const opOrg = "VATES-TEST-OP"

	cases := []struct {
		name             string
		mode             Mode
		isExternalTarget bool
		want             []string
	}{
		{
			name:             "local in-process seeds server operator and test actors",
			mode:             ModeLocal,
			isExternalTarget: false,
			want:             []string{opOrg, SellerOrgID, BuyerOrgID, ForeignOrgID},
		},
		{
			name:             "proxy mode skips server operator",
			mode:             ModeProxy,
			isExternalTarget: false,
			want:             []string{SellerOrgID, BuyerOrgID, ForeignOrgID},
		},
		{
			name:             "external target skips server operator",
			mode:             ModeLocal,
			isExternalTarget: true,
			want:             []string{SellerOrgID, BuyerOrgID, ForeignOrgID},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := actorOrgIDsToSeed(tc.mode, tc.isExternalTarget, opOrg)
			if !slices.Equal(got, tc.want) {
				t.Fatalf("actorOrgIDsToSeed(%q, %v, %q) = %v, want %v", tc.mode, tc.isExternalTarget, opOrg, got, tc.want)
			}
		})
	}
}

func TestMatchesELSIOrgID(t *testing.T) {
	org := map[string]any{
		"id": "urn:ngsi-ld:organization:545c3a70-9c5c-44d4-ba6e-ec3e51519ab9",
		"organizationIdentification": []any{
			map[string]any{
				"identificationType": "did:elsi",
				"identificationId":   "did:elsi:VATES-A15456585",
			},
		},
	}

	if !matchesELSIOrgID(org, "VATES-A15456585") {
		t.Error("expected match for bare org ID")
	}
	if !matchesELSIOrgID(org, "did:elsi:VATES-A15456585") {
		t.Error("expected match for did:elsi prefixed org ID")
	}
	if !matchesELSIOrgID(org, "vates-a15456585") {
		t.Error("expected case-insensitive match")
	}
	if matchesELSIOrgID(org, "VATES-99999999") {
		t.Error("expected non-match for different org ID")
	}
}

func TestFixturesPreserveServerAssignedOrgIDs(t *testing.T) {
	const (
		sellerUUID = "urn:ngsi-ld:organization:11111111-1111-1111-1111-111111111111"
		buyerUUID  = "urn:ngsi-ld:organization:22222222-2222-2222-2222-222222222222"
		opUUID     = "urn:ngsi-ld:organization:545c3a70-9c5c-44d4-ba6e-ec3e51519ab9"
	)

	seller := RelatedPartySeller(sellerUUID, "VATES-S1", opUUID, "did:elsi:VATES-OP")
	if seller[0]["id"] != sellerUUID || seller[0]["href"] != sellerUUID || seller[0]["name"] != "did:elsi:VATES-S1" {
		t.Errorf("unexpected seller entry: %+v", seller[0])
	}
	if seller[1]["id"] != opUUID || seller[1]["href"] != opUUID || seller[1]["name"] != "did:elsi:VATES-OP" {
		t.Errorf("unexpected seller operator entry: %+v", seller[1])
	}

	both := RelatedPartySellerAndBuyer(sellerUUID, "VATES-S1", opUUID, "did:elsi:VATES-OP", buyerUUID, "VATES-B1", opUUID, "did:elsi:VATES-OP")
	if both[2]["id"] != buyerUUID || both[2]["href"] != buyerUUID || both[2]["name"] != "did:elsi:VATES-B1" {
		t.Errorf("unexpected buyer entry: %+v", both[2])
	}

	engaged := []map[string]any{
		relatedPartyEntry(sellerUUID, "VATES-S1", "Seller"),
		relatedPartyEntry(buyerUUID, "VATES-B1", "Buyer"),
	}
	agr := AgreementPayload("Test Agr", "urn:ngsi-ld:product-offering:abc", engaged, both)
	gotEngaged := agr["engagedParty"].([]map[string]any)
	if gotEngaged[0]["id"] != sellerUUID || gotEngaged[1]["id"] != buyerUUID {
		t.Errorf("unexpected engagedParty: %+v", gotEngaged)
	}
}

func TestFindOrganizationIDByELSI(t *testing.T) {
	const wantID = "urn:ngsi-ld:organization:545c3a70-9c5c-44d4-ba6e-ec3e51519ab9"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("organizationIdentification.identificationId") == "did:elsi:VATES-A15456585" {
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{
					"id": wantID,
					"organizationIdentification": []map[string]any{
						{
							"identificationType": "did:elsi",
							"identificationId":   "did:elsi:VATES-A15456585",
						},
					},
				},
			})
			return
		}
		_ = json.NewEncoder(w).Encode([]map[string]any{})
	}))
	defer srv.Close()

	oidc := NewMockOIDCServer(t)
	defer oidc.Close()

	env := &Env{
		Mode:   ModeProxy,
		Client: NewClient(t, types.MustParseBaseURL(srv.URL), oidc, ModeProxy, Actor{Anonymous: true}),
		Actors: ActorSet{Anonymous: Actor{Anonymous: true}},
	}

	gotID, err := env.findOrganizationIDByELSI(context.Background(), "VATES-A15456585")
	if err != nil {
		t.Fatalf("findOrganizationIDByELSI failed: %v", err)
	}
	if gotID != wantID {
		t.Fatalf("findOrganizationIDByELSI = %q, want %q", gotID, wantID)
	}

	if _, err := env.findOrganizationIDByELSI(context.Background(), "VATES-MISSING"); err == nil {
		t.Fatal("expected error for missing organization, got nil")
	}
}
