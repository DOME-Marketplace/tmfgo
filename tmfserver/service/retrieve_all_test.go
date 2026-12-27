package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/DOME-Marketplace/tmfgo/config"
	"github.com/DOME-Marketplace/tmfgo/types"
)

func TestRetrieveAll_FixOrganizations(t *testing.T) {
	const (
		orgMissingID   = "urn:ngsi-ld:organization:11111111-1111-1111-1111-111111111111"
		orgNonELSIID   = "urn:ngsi-ld:organization:22222222-2222-2222-2222-222222222222"
		orgOverwriteID = "urn:ngsi-ld:organization:33333333-3333-3333-3333-333333333333"
		orgNoExtRefID  = "urn:ngsi-ld:organization:44444444-4444-4444-4444-444444444444"
		orgNoIdentID   = "urn:ngsi-ld:organization:55555555-5555-5555-5555-555555555555"
		orgFailPatchID = "urn:ngsi-ld:organization:66666666-6666-6666-6666-666666666666"
		orgAfterFailID = "urn:ngsi-ld:organization:77777777-7777-7777-7777-777777777777"
	)

	cloneMap := func(src map[string]any) map[string]any {
		raw, err := json.Marshal(src)
		if err != nil {
			t.Fatalf("marshal clone: %v", err)
		}
		var dst map[string]any
		if err := json.Unmarshal(raw, &dst); err != nil {
			t.Fatalf("unmarshal clone: %v", err)
		}
		return dst
	}

	orgs := map[string]map[string]any{
		orgMissingID: {
			"@type":       "organization",
			"id":          orgMissingID,
			"href":        orgMissingID,
			"tradingName": "Missing Ident Org",
			"lastUpdate":  "2026-12-20T00:00:00Z",
			"externalReference": []any{
				map[string]any{
					"externalReferenceType": "idm_id",
					"name":                  "VATES-11111111A",
				},
			},
		},
		orgNonELSIID: {
			"@type":       "organization",
			"id":          orgNonELSIID,
			"href":        orgNonELSIID,
			"tradingName": "Non-ELSI Ident Org",
			"lastUpdate":  "2026-12-20T00:00:00Z",
			"organizationIdentification": []any{
				map[string]any{
					"identificationType": "taxId",
					"identificationId":   "TAX-999",
				},
			},
			"externalReference": []any{
				map[string]any{
					"externalReferenceType": "idm_id",
					"name":                  "VATES-22222222B",
				},
			},
		},
		orgOverwriteID: {
			"@type":       "organization",
			"id":          orgOverwriteID,
			"href":        orgOverwriteID,
			"tradingName": "Existing Stale ELSI Org",
			"lastUpdate":  "2026-12-20T00:00:00Z",
			"organizationIdentification": []any{
				map[string]any{
					"@type":              "organizationIdentification",
					"identificationType": "did:elsi",
					"identificationId":   "did:elsi:OLD-VALUE",
					"issuingAuthority":   "eIDAS",
				},
			},
			"externalReference": []any{
				map[string]any{
					"externalReferenceType": "idm_id",
					"name":                  "VATES-33333333C",
				},
			},
		},
		orgNoExtRefID: {
			"@type":       "organization",
			"id":          orgNoExtRefID,
			"href":        orgNoExtRefID,
			"tradingName": "ELSI Without ExternalRef Org",
			"lastUpdate":  "2026-12-20T00:00:00Z",
			"organizationIdentification": []any{
				map[string]any{
					"@type":              "organizationIdentification",
					"identificationType": "did:elsi",
					"identificationId":   "did:elsi:VATES-44444444D",
					"issuingAuthority":   "eIDAS",
				},
			},
		},
		orgNoIdentID: {
			"@type":       "organization",
			"id":          orgNoIdentID,
			"href":        orgNoIdentID,
			"tradingName": "No Identifier Org",
			"lastUpdate":  "2026-12-20T00:00:00Z",
		},
		orgFailPatchID: {
			"@type":       "organization",
			"id":          orgFailPatchID,
			"href":        orgFailPatchID,
			"tradingName": "Patch Error Org",
			"lastUpdate":  "2026-12-20T00:00:00Z",
			"externalReference": []any{
				map[string]any{
					"externalReferenceType": "idm_id",
					"name":                  "VATES-66666666F",
				},
			},
		},
		orgAfterFailID: {
			"@type":       "organization",
			"id":          orgAfterFailID,
			"href":        orgAfterFailID,
			"tradingName": "After Fail Org",
			"lastUpdate":  "2026-12-20T00:00:00Z",
			"externalReference": []any{
				map[string]any{
					"externalReferenceType": "idm_id",
					"name":                  "VATES-77777777G",
				},
			},
		},
	}

	orgOrder := []string{
		orgMissingID,
		orgNonELSIID,
		orgOverwriteID,
		orgNoExtRefID,
		orgNoIdentID,
		orgFailPatchID,
		orgAfterFailID,
	}

	var (
		mu          sync.Mutex
		patchBodies = make(map[string]map[string]any)
		patchOrder  []string
		patchPaths  = make(map[string]string)
	)

	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")

		if r.Method == http.MethodGet {
			if strings.HasSuffix(r.URL.Path, "/party/v4/organization") {
				if r.URL.Query().Get("sort") != "id" {
					t.Errorf("expected sort=id query param on %s, got %q", r.URL.Path, r.URL.Query().Get("sort"))
				}
				if r.URL.Query().Get("offset") != "0" && r.URL.Query().Get("offset") != "" {
					w.Header().Set("X-Total-Count", "7")
					_ = json.NewEncoder(w).Encode([]any{})
					return
				}
				list := make([]any, 0, len(orgOrder))
				for _, id := range orgOrder {
					list = append(list, cloneMap(orgs[id]))
				}
				w.Header().Set("X-Total-Count", "7")
				_ = json.NewEncoder(w).Encode(list)
				return
			}
			w.Header().Set("X-Total-Count", "0")
			_ = json.NewEncoder(w).Encode([]any{})
			return
		}

		if r.Method == http.MethodPatch {
			const prefix = "/tmf-api/party/v4/organization/"
			if !strings.HasPrefix(r.URL.Path, prefix) {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			id := strings.TrimPrefix(r.URL.Path, prefix)

			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}

			mu.Lock()
			patchBodies[id] = body
			patchPaths[id] = r.URL.Path
			patchOrder = append(patchOrder, id)
			mu.Unlock()

			if id == orgFailPatchID {
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte(`{"code":"500","reason":"Internal Server Error","message":"boom"}`))
				return
			}

			existing, ok := orgs[id]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			updated := cloneMap(existing)
			for k, v := range body {
				updated[k] = v
			}
			updated["lastUpdate"] = "2026-12-23T21:00:00Z"
			_ = json.NewEncoder(w).Encode(updated)
			return
		}

		w.WriteHeader(http.StatusMethodNotAllowed)
	}))
	defer remote.Close()

	svc := newLocalTestService(t)
	svc.proxyEnabled = true
	svc.fressness = 10 * time.Minute
	svc.RemoteTMFServer = types.MustParseBaseURL(remote.URL)
	client, err := NewClient(&TMFClientConfig{
		BaseURL: svc.RemoteTMFServer,
		Timeout: 5,
	})
	if err != nil {
		t.Fatalf("create TMFClient: %v", err)
	}
	svc.tmfClient = client

	if err := svc.RetrieveAll(context.Background(), false); err != nil {
		t.Fatalf("RetrieveAll returned unexpected error: %v", err)
	}

	mu.Lock()
	defer mu.Unlock()

	wantOrder := []string{orgMissingID, orgNonELSIID, orgOverwriteID, orgFailPatchID, orgAfterFailID}
	if !reflect.DeepEqual(patchOrder, wantOrder) {
		t.Fatalf("PATCH order = %v, want %v", patchOrder, wantOrder)
	}

	// Orgs without an idm_id externalReference must never be PATCHed.
	for _, skippedID := range []string{orgNoExtRefID, orgNoIdentID} {
		if _, called := patchBodies[skippedID]; called {
			t.Errorf("expected no PATCH for %s, got %#v", skippedID, patchBodies[skippedID])
		}
	}

	wantELSIEntry := func(did string) map[string]any {
		return map[string]any{
			"@type":              "organizationIdentification",
			"identificationId":   did,
			"identificationType": "did:elsi",
			"issuingAuthority":   "eIDAS",
		}
	}

	// 1. Missing organizationIdentification -> PATCH contains only organizationIdentification.
	gotMissing := patchBodies[orgMissingID]
	if patchPaths[orgMissingID] != "/tmf-api/party/v4/organization/"+orgMissingID {
		t.Errorf("unexpected PATCH path for %s: %q", orgMissingID, patchPaths[orgMissingID])
	}
	if len(gotMissing) != 1 {
		t.Errorf("expected minimal PATCH with 1 key for %s, got %#v", orgMissingID, gotMissing)
	}
	wantMissing := []any{wantELSIEntry("did:elsi:VATES-11111111A")}
	if !reflect.DeepEqual(gotMissing["organizationIdentification"], wantMissing) {
		t.Errorf("missing-ident PATCH = %#v, want %#v", gotMissing["organizationIdentification"], wantMissing)
	}

	// Verify local SQLite record was updated with the patched response.
	rec, err := svc.storage.GetObject(nil, orgMissingID, config.Organization)
	if err != nil || rec == nil {
		t.Fatalf("expected %s in local SQLite, rec=%v err=%v", orgMissingID, rec, err)
	}
	objMap, err := rec.ToTMFObjectMap()
	if err != nil {
		t.Fatalf("ToTMFObjectMap(%s): %v", orgMissingID, err)
	}
	elsiID, err := objMap.ELSIOrganizationIdentification()
	if err != nil || elsiID != "did:elsi:VATES-11111111A" {
		t.Errorf("local SQLite ELSI id for %s = %q (err=%v), want did:elsi:VATES-11111111A", orgMissingID, elsiID, err)
	}
	if rec.LastUpdate() != "2026-12-23T21:00:00Z" {
		t.Errorf("local SQLite lastUpdate = %q, want patched timestamp", rec.LastUpdate())
	}

	// 2. Non-ELSI entry preserved and did:elsi entry appended.
	gotNonELSI := patchBodies[orgNonELSIID]
	if len(gotNonELSI) != 1 {
		t.Errorf("expected minimal PATCH with 1 key for %s, got %#v", orgNonELSIID, gotNonELSI)
	}
	wantNonELSI := []any{
		map[string]any{
			"identificationType": "taxId",
			"identificationId":   "TAX-999",
		},
		wantELSIEntry("did:elsi:VATES-22222222B"),
	}
	if !reflect.DeepEqual(gotNonELSI["organizationIdentification"], wantNonELSI) {
		t.Errorf("non-ELSI PATCH = %#v, want %#v", gotNonELSI["organizationIdentification"], wantNonELSI)
	}

	// 3. Existing/stale did:elsi entry overwritten from externalReference.name.
	gotOverwrite := patchBodies[orgOverwriteID]
	if len(gotOverwrite) != 1 {
		t.Errorf("expected minimal PATCH with 1 key for %s, got %#v", orgOverwriteID, gotOverwrite)
	}
	wantOverwrite := []any{wantELSIEntry("did:elsi:VATES-33333333C")}
	if !reflect.DeepEqual(gotOverwrite["organizationIdentification"], wantOverwrite) {
		t.Errorf("overwrite PATCH = %#v, want %#v", gotOverwrite["organizationIdentification"], wantOverwrite)
	}

	// 6. Org after failed 500 PATCH was still processed and persisted locally.
	recAfter, err := svc.storage.GetObject(nil, orgAfterFailID, config.Organization)
	if err != nil || recAfter == nil {
		t.Fatalf("expected %s in local SQLite, rec=%v err=%v", orgAfterFailID, recAfter, err)
	}
	objAfter, err := recAfter.ToTMFObjectMap()
	if err != nil {
		t.Fatalf("ToTMFObjectMap(%s): %v", orgAfterFailID, err)
	}
	if gotID, err := objAfter.ELSIOrganizationIdentification(); err != nil || gotID != "did:elsi:VATES-77777777G" {
		t.Errorf("local SQLite ELSI id for %s = %q (err=%v), want did:elsi:VATES-77777777G", orgAfterFailID, gotID, err)
	}
}
