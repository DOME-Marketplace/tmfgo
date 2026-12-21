package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/DOME-Marketplace/tmfgo/tmfserver/repository"
	"github.com/DOME-Marketplace/tmfgo/types"
)

func seedProductSpec(t *testing.T, s *Service, id string) {
	t.Helper()
	content, err := json.Marshal(map[string]any{
		"@type":      "productSpecification",
		"id":         id,
		"href":       id,
		"name":       "Seeded Spec",
		"version":    "1.0",
		"lastUpdate": "2026-12-20T00:00:00Z",
	})
	if err != nil {
		t.Fatalf("marshal spec: %v", err)
	}
	rec := repository.NewTMFRecord(id, "productSpecification", "1.0", "v4", "2026-12-20T00:00:00Z", content)
	req := &Request{
		Method:       http.MethodPost,
		Action:       ActionCREATE,
		APIfamily:    "productCatalogManagement",
		APIVersion:   "v4",
		ResourceName: "productSpecification",
		ID:           id,
	}
	if err := s.storage.CreateObject(req, rec); err != nil {
		t.Fatalf("seed productSpecification %s: %v", id, err)
	}
}

func makeSellerAuth() types.AuthUser {
	return types.AuthUser{
		IsAuthenticated:        true,
		OrganizationIdentifier: testSeller,
		IsLEAR:                 true,
		ProductCreatePower:     true,
		ProductUpdatePower:     true,
		ProductDeletePower:     true,
	}
}

func TestVerifyReferencedHrefs_LocalCreateAndUpdate(t *testing.T) {
	s := newLocalTestService(t)
	seedOrganization(t, s, testSeller)
	seedOrganization(t, s, s.ServerOperatorDid)

	const specID = "urn:ngsi-ld:product-specification:11111111-1111-1111-1111-111111111111"
	const missingSpecID = "urn:ngsi-ld:product-specification:99999999-9999-9999-9999-999999999999"
	seedProductSpec(t, s, specID)

	user := makeSellerAuth()

	// CREATE with top-level non-existent href (ignored) + valid deeply nested URN href -> 201.
	createPayload := map[string]any{
		"@type": "productOffering",
		"href":  "urn:ngsi-ld:product-offering:ignored-root-href",
		"name":  "Offering With Valid Spec",
		"productSpecification": map[string]any{
			"id":   specID,
			"href": specID,
			"name": "Seeded Spec",
		},
	}
	body, _ := json.Marshal(createPayload)
	resp := s.CreateTMFObject(context.Background(), &Request{
		Method:       http.MethodPost,
		Action:       ActionCREATE,
		APIfamily:    "productCatalogManagement",
		APIVersion:   "v4",
		ResourceName: "productOffering",
		Body:         body,
		AuthUser:     user,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("CREATE with valid nested URN href expected 201, got %d (%v)", resp.StatusCode, resp.Body)
	}
	created := resp.Body.(repository.TMFObjectMap)
	createdID := created.ID()

	// CREATE with missing nested URN href -> 400.
	badCreatePayload := map[string]any{
		"@type": "productOffering",
		"name":  "Offering With Missing Spec",
		"nested": map[string]any{
			"items": []map[string]any{
				{"href": missingSpecID},
			},
		},
	}
	body, _ = json.Marshal(badCreatePayload)
	resp = s.CreateTMFObject(context.Background(), &Request{
		Method:       http.MethodPost,
		Action:       ActionCREATE,
		APIfamily:    "productCatalogManagement",
		APIVersion:   "v4",
		ResourceName: "productOffering",
		Body:         body,
		AuthUser:     user,
	})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("CREATE with missing nested URN href expected 400, got %d (%v)", resp.StatusCode, resp.Body)
	}

	// UPDATE with existing nested URN href -> 200.
	goodPatch, _ := json.Marshal(map[string]any{
		"productSpecification": map[string]any{"id": specID, "href": specID},
	})
	resp = s.UpdateTMFObject(context.Background(), &Request{
		Method:       http.MethodPatch,
		Action:       ActionUPDATE,
		APIfamily:    "productCatalogManagement",
		APIVersion:   "v4",
		ResourceName: "productOffering",
		ID:           createdID,
		Body:         goodPatch,
		AuthUser:     user,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("UPDATE with valid nested URN href expected 200, got %d (%v)", resp.StatusCode, resp.Body)
	}

	// UPDATE with missing nested URN href -> 400.
	badPatch, _ := json.Marshal(map[string]any{
		"productSpecification": map[string]any{"id": missingSpecID, "href": missingSpecID},
	})
	resp = s.UpdateTMFObject(context.Background(), &Request{
		Method:       http.MethodPatch,
		Action:       ActionUPDATE,
		APIfamily:    "productCatalogManagement",
		APIVersion:   "v4",
		ResourceName: "productOffering",
		ID:           createdID,
		Body:         badPatch,
		AuthUser:     user,
	})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("UPDATE with missing nested URN href expected 400, got %d (%v)", resp.StatusCode, resp.Body)
	}

	// CREATE with auto-populated Seller/SellerOperator where org is missing -> 400.
	sNoOrg := newLocalTestService(t)
	body, _ = json.Marshal(map[string]any{
		"@type": "productOffering",
		"name":  "Offering Without Seeded Orgs",
	})
	respNoOrg := sNoOrg.CreateTMFObject(context.Background(), &Request{
		Method:       http.MethodPost,
		Action:       ActionCREATE,
		APIfamily:    "productCatalogManagement",
		APIVersion:   "v4",
		ResourceName: "productOffering",
		Body:         body,
		AuthUser:     user,
	})
	if respNoOrg.StatusCode != http.StatusBadRequest {
		t.Fatalf("CREATE without seeded Seller/SellerOperator orgs expected 400, got %d (%v)", respNoOrg.StatusCode, respNoOrg.Body)
	}

	// ReplaceTMFObject (admin-only verifyObjectOnReplace) must NOT reject missing nested hrefs.
	adminUser := types.AuthUser{
		IsAuthenticated:        true,
		OrganizationIdentifier: s.ServerOperatorDid,
		IsLEAR:                 true,
		ProductCreatePower:     true,
		ProductUpdatePower:     true,
		ProductDeletePower:     true,
	}
	replaceBody, _ := json.Marshal(map[string]any{
		"@type": "productOffering",
		"name":  "Admin Replace With Missing Ref",
		"productSpecification": map[string]any{
			"id":   missingSpecID,
			"href": missingSpecID,
		},
	})
	replaceResp := s.ReplaceTMFObject(context.Background(), &Request{
		Method:       http.MethodPut,
		Action:       ActionCREATE,
		APIfamily:    "productCatalogManagement",
		APIVersion:   "v4",
		ResourceName: "productOffering",
		ID:           "urn:ngsi-ld:product-offering:admin-replace-1",
		Body:         replaceBody,
		AuthUser:     adminUser,
	})
	if replaceResp.StatusCode != http.StatusCreated {
		t.Fatalf("ReplaceTMFObject with missing nested href expected 201, got %d (%v)", replaceResp.StatusCode, replaceResp.Body)
	}
}

func TestVerifyReferencedHrefs_HTTPURLs(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok.pdf":
			w.WriteHeader(http.StatusOK)
		case "/get-only.pdf":
			if r.Method == http.MethodHead {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			w.WriteHeader(http.StatusPartialContent)
		case "/missing.pdf":
			w.WriteHeader(http.StatusNotFound)
		case "/boom.pdf":
			w.WriteHeader(http.StatusInternalServerError)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	s := newLocalTestService(t)
	s.httpClient = srv.Client()
	seedOrganization(t, s, testSeller)
	seedOrganization(t, s, s.ServerOperatorDid)
	user := makeSellerAuth()

	// Helper to run CREATE.
	createWithAttachment := func(href string) *Response {
		b, _ := json.Marshal(map[string]any{
			"@type": "productOffering",
			"name":  "Offering With Attachment",
			"attachment": []map[string]any{
				{"name": "doc", "href": href},
			},
		})
		return s.CreateTMFObject(context.Background(), &Request{
			Method:       http.MethodPost,
			Action:       ActionCREATE,
			APIfamily:    "productCatalogManagement",
			APIVersion:   "v4",
			ResourceName: "productOffering",
			Body:         b,
			AuthUser:     user,
		})
	}

	if resp := createWithAttachment(srv.URL + "/ok.pdf"); resp.StatusCode != http.StatusCreated {
		t.Fatalf("HEAD 200 expected 201, got %d (%v)", resp.StatusCode, resp.Body)
	}
	if resp := createWithAttachment(srv.URL + "/get-only.pdf"); resp.StatusCode != http.StatusCreated {
		t.Fatalf("HEAD 405 -> GET 206 expected 201, got %d (%v)", resp.StatusCode, resp.Body)
	}
	if resp := createWithAttachment(srv.URL + "/missing.pdf"); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("URL 404 expected 400, got %d (%v)", resp.StatusCode, resp.Body)
	}
	if resp := createWithAttachment(srv.URL + "/boom.pdf"); resp.StatusCode != http.StatusBadGateway {
		t.Fatalf("URL 500 expected 502, got %d (%v)", resp.StatusCode, resp.Body)
	}

	// Unreachable port -> 502.
	closedSrv := httptest.NewServer(http.NewServeMux())
	closedURL := closedSrv.URL + "/unreachable.pdf"
	closedSrv.Close()
	if resp := createWithAttachment(closedURL); resp.StatusCode != http.StatusBadGateway {
		t.Fatalf("unreachable URL expected 502, got %d (%v)", resp.StatusCode, resp.Body)
	}
}

func TestVerifyReferencedHrefs_InvalidFormats(t *testing.T) {
	s := newLocalTestService(t)
	seedOrganization(t, s, testSeller)
	seedOrganization(t, s, s.ServerOperatorDid)
	user := makeSellerAuth()

	cases := []struct {
		name string
		href any
	}{
		{"relative path", "/tmf-api/productCatalogManagement/v4/productOffering/1"},
		{"ftp scheme", "ftp://example.com/file.pdf"},
		{"urn uuid", "urn:uuid:12345678-1234-1234-1234-123456789012"},
		{"incomplete ngsi-ld urn", "urn:ngsi-ld:bad"},
		{"unknown resource type", "urn:ngsi-ld:unknown-thing:123"},
		{"empty string", ""},
		{"whitespace around url", " https://example.com/a.pdf "},
		{"number", 42},
		{"nil", nil},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			b, _ := json.Marshal(map[string]any{
				"@type": "productOffering",
				"name":  "Invalid Href",
				"attachment": []map[string]any{
					{"href": tc.href},
				},
			})
			resp := s.CreateTMFObject(context.Background(), &Request{
				Method:       http.MethodPost,
				Action:       ActionCREATE,
				APIfamily:    "productCatalogManagement",
				APIVersion:   "v4",
				ResourceName: "productOffering",
				Body:         b,
				AuthUser:     user,
			})
			if resp.StatusCode != http.StatusBadRequest {
				t.Fatalf("case %q expected 400, got %d (%v)", tc.name, resp.StatusCode, resp.Body)
			}
		})
	}
}

func TestVerifyReferencedHrefs_ProxyMode(t *testing.T) {
	const (
		existingSpecID = "urn:ngsi-ld:product-specification:remote-ok-1"
		missingSpecID  = "urn:ngsi-ld:product-specification:remote-404-1"
		errorSpecID    = "urn:ngsi-ld:product-specification:remote-500-1"
	)

	var remoteGetCalls atomic.Int32
	var remotePostCalls atomic.Int32

	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			remotePostCalls.Add(1)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"@type":      "productOffering",
				"id":         "urn:ngsi-ld:product-offering:created-remote-1",
				"href":       "urn:ngsi-ld:product-offering:created-remote-1",
				"name":       "Created Remote",
				"lastUpdate": "2026-12-20T00:00:00Z",
				"relatedParty": []map[string]any{
					{"id": "urn:ngsi-ld:organization:did:elsi:" + testSeller, "name": "did:elsi:" + testSeller, "role": "Seller", "@referredType": "Organization"},
					{"id": "urn:ngsi-ld:organization:did:elsi:" + testServerOperator, "name": "did:elsi:" + testServerOperator, "role": "SellerOperator", "@referredType": "Organization"},
				},
			})
			return
		}

		if r.Method == http.MethodGet {
			remoteGetCalls.Add(1)
			switch {
			case strings.HasSuffix(r.URL.Path, "/"+existingSpecID):
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusOK)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"@type":      "productSpecification",
					"id":         existingSpecID,
					"href":       existingSpecID,
					"name":       "Remote Spec",
					"version":    "1.0",
					"lastUpdate": "2026-12-20T00:00:00Z",
				})
			case strings.HasSuffix(r.URL.Path, "/"+missingSpecID):
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(`{"code":"404","reason":"Not Found","message":"missing"}`))
			case strings.HasSuffix(r.URL.Path, "/"+errorSpecID):
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte(`{"code":"500","reason":"Internal Error","message":"boom"}`))
			default:
				w.WriteHeader(http.StatusNotFound)
			}
			return
		}
		w.WriteHeader(http.StatusMethodNotAllowed)
	}))
	defer remote.Close()

	s := newLocalTestService(t)
	s.proxyEnabled = true
	s.fressness = 10 * 60 * 1e9 // 10m
	s.RemoteTMFServer = types.MustParseBaseURL(remote.URL)
	client, err := NewClient(&TMFClientConfig{
		BaseURL: s.RemoteTMFServer,
		Timeout: 5,
	})
	if err != nil {
		t.Fatalf("create TMFClient: %v", err)
	}
	s.tmfClient = client

	// Seed actor orgs locally -> cache hit must NOT call remote.
	seedOrganization(t, s, testSeller)
	seedOrganization(t, s, s.ServerOperatorDid)
	user := makeSellerAuth()

	doCreateWithSpec := func(specID string) *Response {
		b, _ := json.Marshal(map[string]any{
			"@type": "productOffering",
			"name":  "Proxy Offering",
			"productSpecification": map[string]any{
				"id":   specID,
				"href": specID,
			},
		})
		return s.CreateTMFObject(context.Background(), &Request{
			Method:       http.MethodPost,
			Action:       ActionCREATE,
			APIfamily:    "productCatalogManagement",
			APIVersion:   "v4",
			ResourceName: "productOffering",
			Body:         b,
			AuthUser:     user,
		})
	}

	// 1. Local miss + remote 404 -> 400 without forwarding POST.
	resp := doCreateWithSpec(missingSpecID)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("remote 404 ref expected 400, got %d (%v)", resp.StatusCode, resp.Body)
	}
	if remotePostCalls.Load() != 0 {
		t.Fatalf("expected 0 remote POST calls on 404 ref, got %d", remotePostCalls.Load())
	}

	// 2. Local miss + remote 500 -> 502 without forwarding POST.
	resp = doCreateWithSpec(errorSpecID)
	if resp.StatusCode != http.StatusBadGateway {
		t.Fatalf("remote 500 ref expected 502, got %d (%v)", resp.StatusCode, resp.Body)
	}
	if remotePostCalls.Load() != 0 {
		t.Fatalf("expected 0 remote POST calls on 500 ref, got %d", remotePostCalls.Load())
	}

	// 3. Local miss + remote 200 -> fetches spec, caches locally, forwards POST -> 201.
	beforeGet := remoteGetCalls.Load()
	resp = doCreateWithSpec(existingSpecID)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("remote 200 ref expected 201, got %d (%v)", resp.StatusCode, resp.Body)
	}
	if remoteGetCalls.Load() != beforeGet+1 {
		t.Fatalf("expected exactly 1 remote GET for spec (orgs hit local cache), got %d", remoteGetCalls.Load()-beforeGet)
	}
	if remotePostCalls.Load() != 1 {
		t.Fatalf("expected 1 remote POST call, got %d", remotePostCalls.Load())
	}

	// 4. Second CREATE with same spec -> local cache hit, 0 additional remote GETs.
	beforeGet = remoteGetCalls.Load()
	resp = doCreateWithSpec(existingSpecID)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("cached ref expected 201, got %d (%v)", resp.StatusCode, resp.Body)
	}
	if remoteGetCalls.Load() != beforeGet {
		t.Fatalf("expected 0 additional remote GETs for cached spec, got %d", remoteGetCalls.Load()-beforeGet)
	}
}
