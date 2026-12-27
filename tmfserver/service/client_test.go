package service

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"github.com/DOME-Marketplace/tmfgo/config"
	"github.com/DOME-Marketplace/tmfgo/tmfserver/notifications"
	"github.com/DOME-Marketplace/tmfgo/tmfserver/repository"
	"github.com/DOME-Marketplace/tmfgo/types"
	"github.com/hesusruiz/utils/htc"
)

func TestURLProcessing(t *testing.T) {

	u, _ := url.Parse("https://tmf.mycredential.eu/?pepe=juan,luis")
	newURL := u.JoinPath("/path/to/resource")
	if newURL.String() != "https://tmf.mycredential.eu/path/to/resource?pepe=juan,luis" {
		t.Errorf("Expected %s, got %s", "https://tmf.mycredential.eu/path/to/resource", newURL.String())
	}

	q := newURL.Query()
	q.Set("pepe", "juan")
	newURL.RawQuery = q.Encode()
	if newURL.String() != "https://tmf.mycredential.eu/path/to/resource?pepe=juan" {
		t.Errorf("Expected %s, got %s", "https://tmf.mycredential.eu/path/to/resource", newURL.String())
	}

	ou, _ := url.Parse("https://tmf.mycredential.eu:9191/path/to/resource")
	if ou.Host != "tmf.mycredential.eu:9191" {
		t.Errorf("Expected %s, got %s", "tmf.mycredential.eu:9191", ou.Host)
	}

	uu := url.URL{
		Scheme:   "https",
		Host:     "tmf.mycredential.eu:9191",
		Path:     "/path/to/resource",
		RawQuery: "pepe=juan,luis",
	}

	if uu.String() != "https://tmf.mycredential.eu:9191/path/to/resource?pepe=juan,luis" {
		t.Errorf("Expected %s, got %s", "https://tmf.mycredential.eu:9191/path/to/resource?pepe=juan,luis", uu.String())
	}

}

const validOfferingResponse = `{"id":"urn:ngsi-ld:product-offering:1","href":"urn:ngsi-ld:product-offering:1","name":"offer","relatedParty":[{"role":"Seller","name":"did:elsi:seller"},{"role":"SellerOperator","name":"did:elsi:op"}]}`

func TestTMFClient_URLConstruction(t *testing.T) {
	var (
		gotMethod     string
		gotEscPath    string
		gotQuery      url.Values
		gotAuthHeader string
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotEscPath = r.URL.EscapedPath()
		gotQuery = r.URL.Query()
		gotAuthHeader = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		switch r.Method {
		case http.MethodPost:
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(validOfferingResponse))
		case http.MethodPut:
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(validOfferingResponse))
		case http.MethodPatch:
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(validOfferingResponse))
		case http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		case http.MethodGet:
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`[]`))
		}
	}))
	defer srv.Close()

	client, err := NewClient(&TMFClientConfig{
		BaseURL: types.MustParseBaseURL(srv.URL),
		Timeout: 5,
	})
	if err != nil {
		t.Fatalf("NewClient unexpected error: %v", err)
	}
	ctx := context.Background()

	t.Run("TMFPost targets collection URL and omits empty Authorization", func(t *testing.T) {
		req := &Request{ResourceName: "productOffering", APIfamily: "productCatalogManagement"}
		obj := repository.TMFObjectMap{"name": "offer"}
		if _, err := client.TMFPost(ctx, req, obj); err != nil {
			t.Fatalf("TMFPost unexpected error: %v", err)
		}
		if gotMethod != http.MethodPost || gotEscPath != "/tmf-api/productCatalogManagement/v4/productOffering" {
			t.Errorf("got %s %s", gotMethod, gotEscPath)
		}
		if gotAuthHeader != "" {
			t.Errorf("expected empty Authorization header, got %q", gotAuthHeader)
		}
	})

	t.Run("TMFPut escapes ID segment and sets Bearer token", func(t *testing.T) {
		req := &Request{
			ResourceName: "productOffering",
			APIfamily:    "productCatalogManagement",
			ID:           "put/id:1",
		}
		req.AuthUser.AccessToken = "tok-123"
		obj := repository.TMFObjectMap{"name": "offer"}
		if _, err := client.TMFPut(ctx, req, obj); err != nil {
			t.Fatalf("TMFPut unexpected error: %v", err)
		}
		const wantPath = "/tmf-api/productCatalogManagement/v4/productOffering/put%2Fid:1"
		if gotMethod != http.MethodPut || gotEscPath != wantPath {
			t.Errorf("got %s %s, want PUT %s", gotMethod, gotEscPath, wantPath)
		}
		if gotAuthHeader != "Bearer tok-123" {
			t.Errorf("Authorization = %q, want %q", gotAuthHeader, "Bearer tok-123")
		}
	})

	t.Run("TMFPatch escapes ID segment", func(t *testing.T) {
		req := &Request{ResourceName: "productOffering", APIfamily: "productCatalogManagement", ID: "a/b?c=1"}
		patch := repository.TMFObjectMap{"name": "updated"}
		if _, err := client.TMFPatch(ctx, req, patch); err != nil {
			t.Fatalf("TMFPatch unexpected error: %v", err)
		}
		const wantPath = "/tmf-api/productCatalogManagement/v4/productOffering/a%2Fb%3Fc=1"
		if gotMethod != http.MethodPatch || gotEscPath != wantPath {
			t.Errorf("got %s %s, want PATCH %s", gotMethod, gotEscPath, wantPath)
		}
		if len(gotQuery) != 0 {
			t.Errorf("expected no injected query params, got %v", gotQuery)
		}
	})

	t.Run("TMFDelete escapes ID segment", func(t *testing.T) {
		req := &Request{ResourceName: "productOffering", APIfamily: "productCatalogManagement", ID: "id/1#frag"}
		if err := client.TMFDelete(ctx, req); err != nil {
			t.Fatalf("TMFDelete unexpected error: %v", err)
		}
		const wantPath = "/tmf-api/productCatalogManagement/v4/productOffering/id%2F1%23frag"
		if gotMethod != http.MethodDelete || gotEscPath != wantPath {
			t.Errorf("got %s %s, want DELETE %s", gotMethod, gotEscPath, wantPath)
		}
	})

	t.Run("TMFGetList encodes query without mutating caller map", func(t *testing.T) {
		callerParams := url.Values{"fields": {"name,status"}}
		if _, _, err := client.TMFGetList(ctx, "productOffering", callerParams, 25, 50, nil, nil, true); err != nil {
			t.Fatalf("TMFGetList unexpected error: %v", err)
		}
		if gotMethod != http.MethodGet || gotEscPath != "/tmf-api/productCatalogManagement/v4/productOffering" {
			t.Errorf("got %s %s", gotMethod, gotEscPath)
		}
		wantSent := url.Values{"fields": {"name,status"}, "limit": {"25"}, "offset": {"50"}}
		if !reflect.DeepEqual(gotQuery, wantSent) {
			t.Errorf("sent query = %v, want %v", gotQuery, wantSent)
		}
		wantCaller := url.Values{"fields": {"name,status"}}
		if !reflect.DeepEqual(callerParams, wantCaller) {
			t.Errorf("callerParams was mutated: got %v, want %v", callerParams, wantCaller)
		}
	})

	t.Run("TMFGetList handles nil queryParams", func(t *testing.T) {
		if _, _, err := client.TMFGetList(ctx, "productOffering", nil, 10, 0, nil, nil, true); err != nil {
			t.Fatalf("TMFGetList(nil) unexpected error: %v", err)
		}
		wantSent := url.Values{"limit": {"10"}, "offset": {"0"}}
		if !reflect.DeepEqual(gotQuery, wantSent) {
			t.Errorf("sent query = %v, want %v", gotQuery, wantSent)
		}
	})

	t.Run("Get rejects zero RequestURL", func(t *testing.T) {
		if _, err := client.Get(ctx, types.RequestURL{}, nil); err == nil {
			t.Fatalf("expected error for zero RequestURL")
		}
	})
}

func TestTMFClient_HTCRetriesAndConfig(t *testing.T) {
	t.Run("NewClient nil uses defaults", func(t *testing.T) {
		c, err := NewClient(nil)
		if err != nil {
			t.Fatalf("NewClient(nil) unexpected error: %v", err)
		}
		if c.PageSize() != 100 {
			t.Errorf("PageSize() = %d, want 100", c.PageSize())
		}
	})

	t.Run("NewClient rejects invalid htc config", func(t *testing.T) {
		_, err := NewClient(&TMFClientConfig{
			HTC: &htc.Config{
				RateLimitMode: htc.RateLimitNone,
				MinInterval:   10 * time.Millisecond,
			},
		})
		if err == nil {
			t.Fatalf("expected error for invalid htc.Config")
		}
	})

	t.Run("GET retries transient 429 and 503 then succeeds", func(t *testing.T) {
		var attempts atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			n := attempts.Add(1)
			w.Header().Set("Content-Type", "application/json")
			switch n {
			case 1:
				w.WriteHeader(http.StatusServiceUnavailable)
				_, _ = w.Write([]byte(`{"message":"temp down"}`))
			case 2:
				w.WriteHeader(http.StatusTooManyRequests)
				_, _ = w.Write([]byte(`{"message":"slow down"}`))
			default:
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`[]`))
			}
		}))
		defer srv.Close()

		c, err := NewClient(&TMFClientConfig{
			BaseURL: types.MustParseBaseURL(srv.URL),
			HTC: &htc.Config{
				MaxRetries:  2,
				InitialWait: 5 * time.Millisecond,
				MaxWait:     20 * time.Millisecond,
			},
		})
		if err != nil {
			t.Fatalf("NewClient unexpected error: %v", err)
		}

		resp, err := c.Get(context.Background(), types.MustParseRequestURL(srv.URL+"/test"), nil)
		if err != nil {
			t.Fatalf("Get unexpected error: %v", err)
		}
		if resp.StatusCode != http.StatusOK || resp.Attempts != 3 {
			t.Errorf("got status=%d attempts=%d, want status=200 attempts=3", resp.StatusCode, resp.Attempts)
		}
	})

	t.Run("TMFPost does not retry 503 by default and returns ApiError", func(t *testing.T) {
		var attempts atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			attempts.Add(1)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"code":"503","reason":"unavailable","message":"try later"}`))
		}))
		defer srv.Close()

		c, err := NewClient(&TMFClientConfig{
			BaseURL: types.MustParseBaseURL(srv.URL),
			HTC: &htc.Config{
				MaxRetries:  2,
				InitialWait: 5 * time.Millisecond,
				MaxWait:     20 * time.Millisecond,
			},
		})
		if err != nil {
			t.Fatalf("NewClient unexpected error: %v", err)
		}

		req := &Request{ResourceName: "productOffering", APIfamily: "productCatalogManagement"}
		_, err = c.TMFPost(context.Background(), req, repository.TMFObjectMap{"name": "offer"})
		if err == nil {
			t.Fatalf("expected ApiError from TMFPost on 503")
		}
		var apiErr *ApiError
		if !errors.As(err, &apiErr) {
			t.Fatalf("expected *ApiError, got %T: %v", err, err)
		}
		if apiErr.statusCode != http.StatusServiceUnavailable {
			t.Errorf("apiErr.statusCode = %d, want 503", apiErr.statusCode)
		}
		if got := attempts.Load(); got != 1 {
			t.Errorf("POST attempts = %d, want 1 (no retries by default)", got)
		}
	})

	t.Run("context cancellation aborts retry backoff", func(t *testing.T) {
		var attempts atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			attempts.Add(1)
			w.WriteHeader(http.StatusServiceUnavailable)
		}))
		defer srv.Close()

		c, err := NewClient(&TMFClientConfig{
			BaseURL: types.MustParseBaseURL(srv.URL),
			HTC: &htc.Config{
				MaxRetries:  5,
				InitialWait: 2 * time.Second,
				MaxWait:     5 * time.Second,
			},
		})
		if err != nil {
			t.Fatalf("NewClient unexpected error: %v", err)
		}

		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		defer cancel()

		_, err = c.Get(ctx, types.MustParseRequestURL(srv.URL+"/test"), nil)
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("expected DeadlineExceeded, got %v", err)
		}
		if got := attempts.Load(); got != 1 {
			t.Errorf("attempts = %d, want 1", got)
		}
	})
}

func TestTMFClient_TMFGet(t *testing.T) {
	var (
		hits        atomic.Int32
		gotEscPath  string
		gotQuery    url.Values
		gotAccept   string
		gotCT       string
		gotAuth     string
		respStatus  int
		respPayload string
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		gotEscPath = r.URL.EscapedPath()
		gotQuery = r.URL.Query()
		gotAccept = r.Header.Get("Accept")
		gotCT = r.Header.Get("Content-Type")
		gotAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(respStatus)
		if respPayload != "" {
			_, _ = w.Write([]byte(respPayload))
		}
	}))
	defer srv.Close()

	c, err := NewClient(&TMFClientConfig{
		BaseURL: types.MustParseBaseURL(srv.URL),
		HTC: &htc.Config{
			DisableRetries: true,
		},
	})
	if err != nil {
		t.Fatalf("NewClient unexpected error: %v", err)
	}
	ctx := context.Background()

	t.Run("success without token and without lastUpdate or relatedParty", func(t *testing.T) {
		respStatus = http.StatusOK
		respPayload = `{"id":"urn:ngsi-ld:product-offering:id/1?x=2","name":"minimal"}`
		req := &Request{
			ResourceName: "productOffering",
			APIfamily:    "productCatalogManagement",
			ID:           "urn:ngsi-ld:product-offering:id/1?x=2",
		}

		obj, err := c.TMFGet(ctx, req)
		if err != nil {
			t.Fatalf("TMFGet unexpected error: %v", err)
		}
		if obj == nil || obj.ID() != "urn:ngsi-ld:product-offering:id/1?x=2" {
			t.Fatalf("unexpected object: %+v", obj)
		}
		if obj.Type() != "productOffering" {
			t.Errorf("obj.Type() = %q, want %q", obj.Type(), "productOffering")
		}
		const wantPath = "/tmf-api/productCatalogManagement/v4/productOffering/urn:ngsi-ld:product-offering:id%2F1%3Fx=2"
		if gotEscPath != wantPath {
			t.Errorf("EscapedPath = %q, want %q", gotEscPath, wantPath)
		}
		if len(gotQuery) != 0 {
			t.Errorf("unexpected query params: %v", gotQuery)
		}
		if gotAccept != "application/json" {
			t.Errorf("Accept = %q, want application/json", gotAccept)
		}
		if gotCT != "" {
			t.Errorf("expected no Content-Type on GET, got %q", gotCT)
		}
		if gotAuth != "" {
			t.Errorf("expected empty Authorization header, got %q", gotAuth)
		}
	})

	t.Run("sets Bearer token when provided", func(t *testing.T) {
		respStatus = http.StatusOK
		respPayload = `{"id":"urn:ngsi-ld:product-offering:1","name":"with-auth"}`
		req := &Request{
			ResourceName: "productOffering",
			APIfamily:    "productCatalogManagement",
			ID:           "urn:ngsi-ld:product-offering:1",
		}
		req.AuthUser.AccessToken = "secret-token"

		obj, err := c.TMFGet(ctx, req)
		if err != nil {
			t.Fatalf("TMFGet unexpected error: %v", err)
		}
		if obj.Type() != "productOffering" {
			t.Errorf("obj.Type() = %q, want %q", obj.Type(), "productOffering")
		}
		if gotAuth != "Bearer secret-token" {
			t.Errorf("Authorization = %q, want %q", gotAuth, "Bearer secret-token")
		}
	})

	t.Run("rejects non-URN id or mismatched @type", func(t *testing.T) {
		req := &Request{
			ResourceName: "productOffering",
			APIfamily:    "productCatalogManagement",
			ID:           "urn:ngsi-ld:product-offering:bad",
		}

		respStatus = http.StatusOK
		respPayload = `{"id":"bad-id","name":"no urn"}`
		if _, err := c.TMFGet(ctx, req); err == nil {
			t.Fatalf("expected error for non-URN id")
		}

		respPayload = `{"id":"urn:ngsi-ld:product-offering:bad","@type":"category","name":"wrong type"}`
		if _, err := c.TMFGet(ctx, req); err == nil {
			t.Fatalf("expected error for mismatched @type")
		}
	})

	t.Run("404 returns nil nil", func(t *testing.T) {
		respStatus = http.StatusNotFound
		respPayload = `{"message":"not found"}`
		req := &Request{
			ResourceName: "productOffering",
			APIfamily:    "productCatalogManagement",
			ID:           "missing",
		}

		obj, err := c.TMFGet(ctx, req)
		if err != nil || obj != nil {
			t.Fatalf("expected (nil, nil), got (%+v, %v)", obj, err)
		}
	})

	t.Run("500 returns ApiError", func(t *testing.T) {
		respStatus = http.StatusInternalServerError
		respPayload = `{"code":"500","reason":"internal","message":"boom"}`
		req := &Request{
			ResourceName: "productOffering",
			APIfamily:    "productCatalogManagement",
			ID:           "err-id",
		}

		_, err := c.TMFGet(ctx, req)
		if err == nil {
			t.Fatalf("expected error on 500")
		}
		var apiErr *ApiError
		if !errors.As(err, &apiErr) {
			t.Fatalf("expected *ApiError, got %T: %v", err, err)
		}
		if apiErr.statusCode != http.StatusInternalServerError {
			t.Errorf("statusCode = %d, want 500", apiErr.statusCode)
		}
	})

	t.Run("empty ID returns error without calling server", func(t *testing.T) {
		before := hits.Load()
		req := &Request{
			ResourceName: "productOffering",
			APIfamily:    "productCatalogManagement",
		}
		if _, err := c.TMFGet(ctx, req); err == nil {
			t.Fatalf("expected error for empty ID")
		}
		if _, err := c.TMFGet(ctx, nil); err == nil {
			t.Fatalf("expected error for nil request")
		}
		if got := hits.Load(); got != before {
			t.Errorf("expected no HTTP calls for empty/nil request, got %d new hits", got-before)
		}
	})
}

func TestTMFClient_TMFDelete(t *testing.T) {
	var (
		hits        atomic.Int32
		gotEscPath  string
		gotQuery    url.Values
		gotAccept   string
		gotCT       string
		gotAuth     string
		respStatus  int
		respPayload string
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		gotEscPath = r.URL.EscapedPath()
		gotQuery = r.URL.Query()
		gotAccept = r.Header.Get("Accept")
		gotCT = r.Header.Get("Content-Type")
		gotAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(respStatus)
		if respPayload != "" {
			_, _ = w.Write([]byte(respPayload))
		}
	}))
	defer srv.Close()

	c, err := NewClient(&TMFClientConfig{
		BaseURL: types.MustParseBaseURL(srv.URL),
		HTC: &htc.Config{
			DisableRetries: true,
		},
	})
	if err != nil {
		t.Fatalf("NewClient unexpected error: %v", err)
	}
	ctx := context.Background()

	for _, status := range []int{http.StatusNoContent, http.StatusOK} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			respStatus = status
			respPayload = ""
			req := &Request{
				ResourceName: "productOffering",
				APIfamily:    "productCatalogManagement",
				ID:           "id/1?x=2",
			}
			if err := c.TMFDelete(ctx, req); err != nil {
				t.Fatalf("TMFDelete unexpected error: %v", err)
			}
			const wantPath = "/tmf-api/productCatalogManagement/v4/productOffering/id%2F1%3Fx=2"
			if gotEscPath != wantPath {
				t.Errorf("EscapedPath = %q, want %q", gotEscPath, wantPath)
			}
			if len(gotQuery) != 0 {
				t.Errorf("expected no query params (no ?id=), got %v", gotQuery)
			}
			if gotAccept != "application/json" {
				t.Errorf("Accept = %q, want application/json", gotAccept)
			}
			if gotCT != "" {
				t.Errorf("expected no Content-Type on DELETE, got %q", gotCT)
			}
			if gotAuth != "" {
				t.Errorf("expected empty Authorization header, got %q", gotAuth)
			}
		})
	}

	t.Run("sets Bearer token when provided", func(t *testing.T) {
		respStatus = http.StatusNoContent
		respPayload = ""
		req := &Request{
			ResourceName: "productOffering",
			APIfamily:    "productCatalogManagement",
			ID:           "1",
		}
		req.AuthUser.AccessToken = "del-token"
		if err := c.TMFDelete(ctx, req); err != nil {
			t.Fatalf("TMFDelete unexpected error: %v", err)
		}
		if gotAuth != "Bearer del-token" {
			t.Errorf("Authorization = %q, want %q", gotAuth, "Bearer del-token")
		}
	})

	for _, status := range []int{http.StatusNotFound, http.StatusInternalServerError} {
		t.Run("error "+http.StatusText(status), func(t *testing.T) {
			respStatus = status
			respPayload = `{"code":"err","reason":"failed","message":"boom"}`
			req := &Request{
				ResourceName: "productOffering",
				APIfamily:    "productCatalogManagement",
				ID:           "err-id",
			}
			err := c.TMFDelete(ctx, req)
			if err == nil {
				t.Fatalf("expected error on status %d", status)
			}
			var apiErr *ApiError
			if !errors.As(err, &apiErr) {
				t.Fatalf("expected *ApiError, got %T: %v", err, err)
			}
			if apiErr.StatusCode() != status {
				t.Errorf("StatusCode() = %d, want %d", apiErr.StatusCode(), status)
			}
		})
	}

	t.Run("empty ID or nil request returns error without calling server", func(t *testing.T) {
		before := hits.Load()
		req := &Request{ResourceName: "productOffering", APIfamily: "productCatalogManagement"}
		if err := c.TMFDelete(ctx, req); err == nil {
			t.Fatalf("expected error for empty ID")
		}
		if err := c.TMFDelete(ctx, nil); err == nil {
			t.Fatalf("expected error for nil request")
		}
		if got := hits.Load(); got != before {
			t.Errorf("expected no HTTP calls for empty/nil request, got %d new hits", got-before)
		}
	})
}

type stubDeleteStorer struct {
	TMFStorer
	record      *repository.TMFRecord
	deleteCalls int
	deletedID   string
}

func (s *stubDeleteStorer) GetObject(_ *types.Request, _, _ string) (*repository.TMFRecord, error) {
	return s.record, nil
}

func (s *stubDeleteStorer) DeleteObject(_ *types.Request, id, _ string) error {
	s.deleteCalls++
	s.deletedID = id
	return nil
}

func TestDeleteTMFObject_RemoteErrors(t *testing.T) {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	const deleteID = "urn:ngsi-ld:product-offering:obj-1"
	cachedRecord := repository.NewTMFRecord(
		deleteID,
		"productOffering",
		"1.0",
		"v4",
		now,
		[]byte(`{"@type":"productOffering","id":"`+deleteID+`","href":"`+deleteID+`","name":"offer","relatedParty":[{"role":"Seller","name":"did:elsi:seller"},{"role":"SellerOperator","name":"did:elsi:op"}]}`),
	)

	makeSvc := func(t *testing.T, serverURL string, storer *stubDeleteStorer) *Service {
		t.Helper()
		client, err := NewClient(&TMFClientConfig{
			BaseURL: types.MustParseBaseURL(serverURL),
			HTC:     &htc.Config{DisableRetries: true},
		})
		if err != nil {
			t.Fatalf("NewClient failed: %v", err)
		}
		return &Service{
			proxyEnabled:                         true,
			RemoteTMFServer:                      types.MustParseBaseURL(serverURL),
			ServerOperatorOrganizationIdentifier: "op",
			ServerOperatorDid:                    "did:elsi:op",
			tmfClient:                            client,
			storage:                              storer,
			ruleEngine:                           &mockRuleEngine{},
			notif:                                notifications.NewManager(notifications.NewMemoryStore(), notifications.NewHTTPDelivery(time.Second)),
			fressness:                            time.Hour,
			Features:                             config.Features{RetrieveLocalFirst: true},
		}
	}

	makeReq := func() *Request {
		r := &Request{
			Method:       http.MethodDelete,
			Action:       ActionDELETE,
			APIfamily:    "productCatalogManagement",
			APIVersion:   "v4",
			ResourceName: "productOffering",
			ID:           deleteID,
		}
		r.AuthUser.IsAuthenticated = true
		r.AuthUser.ProductDeletePower = true
		r.AuthUser.AccessToken = "tok-1"
		r.AuthUser.OrganizationIdentifier = "seller"
		return r
	}

	t.Run("remote 404 evicts stale local copy and returns ApiError", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"code":"404","reason":"not found","message":"gone"}`))
		}))
		defer srv.Close()

		storer := &stubDeleteStorer{record: cachedRecord}
		svc := makeSvc(t, srv.URL, storer)

		resp := svc.DeleteTMFObject(context.Background(), makeReq())
		if resp.StatusCode != http.StatusNotFound {
			t.Errorf("StatusCode = %d, want 404", resp.StatusCode)
		}
		if _, ok := resp.Body.(*ApiError); !ok {
			t.Errorf("expected *ApiError body (not []byte), got %T", resp.Body)
		}
		if storer.deleteCalls != 1 || storer.deletedID != deleteID {
			t.Errorf("expected local stale record eviction, got deleteCalls=%d deletedID=%q", storer.deleteCalls, storer.deletedID)
		}
	})

	t.Run("remote 500 keeps local copy and returns ApiError", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"code":"500","reason":"server error","message":"boom"}`))
		}))
		defer srv.Close()

		storer := &stubDeleteStorer{record: cachedRecord}
		svc := makeSvc(t, srv.URL, storer)

		resp := svc.DeleteTMFObject(context.Background(), makeReq())
		if resp.StatusCode != http.StatusInternalServerError {
			t.Errorf("StatusCode = %d, want 500", resp.StatusCode)
		}
		if _, ok := resp.Body.(*ApiError); !ok {
			t.Errorf("expected *ApiError body (not []byte), got %T", resp.Body)
		}
		if storer.deleteCalls != 0 {
			t.Errorf("expected local record NOT deleted on 500, got deleteCalls=%d", storer.deleteCalls)
		}
	})

	t.Run("remote 204 deletes local copy without sending ?id=", func(t *testing.T) {
		var gotQuery url.Values
		var gotPath string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotPath = r.URL.Path
			gotQuery = r.URL.Query()
			w.WriteHeader(http.StatusNoContent)
		}))
		defer srv.Close()

		storer := &stubDeleteStorer{record: cachedRecord}
		svc := makeSvc(t, srv.URL, storer)

		resp := svc.DeleteTMFObject(context.Background(), makeReq())
		if resp.StatusCode != http.StatusNoContent || resp.Body != nil {
			t.Errorf("expected (204, nil), got (%d, %#v)", resp.StatusCode, resp.Body)
		}
		if gotPath != "/tmf-api/productCatalogManagement/v4/productOffering/"+deleteID {
			t.Errorf("unexpected DELETE path: %q", gotPath)
		}
		if len(gotQuery) != 0 {
			t.Errorf("expected no query params on DELETE, got %v", gotQuery)
		}
		if storer.deleteCalls != 1 || storer.deletedID != deleteID {
			t.Errorf("expected local delete of obj-1, got deleteCalls=%d deletedID=%q", storer.deleteCalls, storer.deletedID)
		}
	})
}

func TestRetrieveAll_ProxyDisabledDoesNotPanic(t *testing.T) {
	svc := &Service{proxyEnabled: false}

	// Must return cleanly without spawning a panicking goroutine
	svc.ScheduleRetrieveAll(false)

	if err := svc.RetrieveAll(context.Background(), false); err == nil {
		t.Fatalf("expected error from RetrieveAll when proxy is disabled")
	}
}

func TestListRemoteObjects_Unified(t *testing.T) {
	var gotAuthHeader string
	var gotQuery url.Values

	const offeringJSON = `[{"id":"urn:ngsi-ld:product-offering:1","href":"urn:ngsi-ld:product-offering:1","@type":"productOffering","name":"Private Offer","lifecycleStatus":"In Study","lastUpdate":"2026-12-20T00:00:00Z","relatedParty":[{"id":"urn:ngsi-ld:organization:did:elsi:VATES-SELLER1","name":"did:elsi:VATES-SELLER1","role":"Seller","@referredType":"Organization"},{"id":"urn:ngsi-ld:organization:did:elsi:VATES-OP","name":"did:elsi:VATES-OP","role":"SellerOperator","@referredType":"Organization"}]}]`

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuthHeader = r.Header.Get("Authorization")
		gotQuery = r.URL.Query()
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Total-Count", "1")
		w.WriteHeader(http.StatusOK)
		if gotQuery.Get("offset") != "0" {
			_, _ = w.Write([]byte("[]"))
			return
		}
		_, _ = w.Write([]byte(offeringJSON))
	}))
	defer srv.Close()

	client, err := NewClient(&TMFClientConfig{
		BaseURL:  types.MustParseBaseURL(srv.URL),
		Timeout:  5,
		PageSize: 10,
	})
	if err != nil {
		t.Fatalf("NewClient failed: %v", err)
	}

	svc := newLocalTestService(t)
	svc.proxyEnabled = true
	svc.tmfClient = client
	svc.ServerOperatorDid = "did:elsi:VATES-OP"

	// 1. checkAuth=false with empty AccessToken: no Authorization header, returns object, no QueryParams mutation.
	qp := url.Values{
		"fields": {"name"},
		"offset": {"0"},
		"limit":  {"10"},
	}
	reqNoToken := &Request{
		Method:       http.MethodGet,
		Action:       ActionLIST,
		APIfamily:    "productCatalogManagement",
		APIVersion:   "v4",
		ResourceName: "productOffering",
		QueryParams:  qp,
	}

	objs, headers, _, err := svc.listRemoteObjects(context.Background(), reqNoToken, false)
	if err != nil {
		t.Fatalf("listRemoteObjects(checkAuth=false) failed: %v", err)
	}
	if len(objs) != 1 || headers["X-Result-Count"] != "1" {
		t.Fatalf("expected 1 object with checkAuth=false, got len=%d headers=%v", len(objs), headers)
	}
	if gotAuthHeader != "" {
		t.Errorf("expected empty Authorization header when AccessToken is empty, got %q", gotAuthHeader)
	}
	if gotQuery.Has("fields") {
		t.Errorf("expected fields stripped upstream, got query=%v", gotQuery)
	}
	if gotQuery.Get("sort") != "id" {
		t.Errorf("expected default sort=id upstream, got %q", gotQuery.Get("sort"))
	}
	if !qp.Has("fields") || !qp.Has("offset") || !qp.Has("limit") || qp.Has("sort") {
		t.Errorf("req.QueryParams was mutated: %v", qp)
	}

	// Verify explicit caller-provided sort is preserved upstream.
	reqExplicitSort := &Request{
		Method:       http.MethodGet,
		Action:       ActionLIST,
		APIfamily:    "productCatalogManagement",
		APIVersion:   "v4",
		ResourceName: "productOffering",
		QueryParams:  url.Values{"sort": {"-name"}, "limit": {"10"}},
	}
	if _, _, _, err := svc.listRemoteObjects(context.Background(), reqExplicitSort, false); err != nil {
		t.Fatalf("listRemoteObjects(explicit sort) failed: %v", err)
	}
	if gotQuery.Get("sort") != "-name" {
		t.Errorf("expected explicit sort=-name preserved upstream, got %q", gotQuery.Get("sort"))
	}

	// 2. checkAuth=true with AccessToken: sends Bearer token and filters unauthorized object.
	reqWithToken := &Request{
		Method:       http.MethodGet,
		Action:       ActionLIST,
		APIfamily:    "productCatalogManagement",
		APIVersion:   "v4",
		ResourceName: "productOffering",
		QueryParams:  url.Values{},
		AuthUser: types.AuthUser{
			IsAuthenticated:        true,
			OrganizationIdentifier: "VATES-FOREIGN",
			IsLEAR:                 true,
			AccessToken:            "tok-123",
		},
	}

	objs, headers, _, err = svc.listRemoteObjects(context.Background(), reqWithToken, true)
	if err != nil {
		t.Fatalf("listRemoteObjects(checkAuth=true) failed: %v", err)
	}
	if gotAuthHeader != "Bearer tok-123" {
		t.Errorf("expected Authorization %q, got %q", "Bearer tok-123", gotAuthHeader)
	}
	if len(objs) != 0 || headers["X-Result-Count"] != "0" {
		t.Fatalf("expected 0 authorized objects for foreign user, got len=%d headers=%v", len(objs), headers)
	}
}

func TestListTMFObjects_ProxyRetrieveLocalFirst(t *testing.T) {
	var remoteCalls atomic.Int32

	const (
		offeringJSON = `[{"id":"urn:ngsi-ld:product-offering:pub-1","href":"urn:ngsi-ld:product-offering:pub-1","@type":"productOffering","name":"Public Offer","lifecycleStatus":"Launched","lastUpdate":"2026-12-20T00:00:00Z","relatedParty":[{"id":"urn:ngsi-ld:organization:did:elsi:VATES-SELLER1","name":"did:elsi:VATES-SELLER1","role":"Seller","@referredType":"Organization"},{"id":"urn:ngsi-ld:organization:did:elsi:VATES-OP","name":"did:elsi:VATES-OP","role":"SellerOperator","@referredType":"Organization"}]}]`
		orderJSON    = `[{"id":"urn:ngsi-ld:product-order:priv-1","href":"urn:ngsi-ld:product-order:priv-1","@type":"productOrder","description":"Private Order","productOrderItem":[{"id":"1","action":"add"}],"lastUpdate":"2026-12-20T00:00:00Z","relatedParty":[{"id":"urn:ngsi-ld:organization:did:elsi:VATES-SELLER1","name":"did:elsi:VATES-SELLER1","role":"Seller","@referredType":"Organization"},{"id":"urn:ngsi-ld:organization:did:elsi:VATES-OP","name":"did:elsi:VATES-OP","role":"SellerOperator","@referredType":"Organization"},{"id":"urn:ngsi-ld:organization:did:elsi:VATES-BUYER1","name":"did:elsi:VATES-BUYER1","role":"Buyer","@referredType":"Organization"},{"id":"urn:ngsi-ld:organization:did:elsi:VATES-OP","name":"did:elsi:VATES-OP","role":"BuyerOperator","@referredType":"Organization"}]}]`
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		remoteCalls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Total-Count", "1")
		w.WriteHeader(http.StatusOK)
		if r.URL.Query().Get("offset") != "0" {
			_, _ = w.Write([]byte("[]"))
			return
		}
		if r.URL.Path == "/tmf-api/productOrderingManagement/v4/productOrder" {
			_, _ = w.Write([]byte(orderJSON))
			return
		}
		_, _ = w.Write([]byte(offeringJSON))
	}))
	defer srv.Close()

	client, err := NewClient(&TMFClientConfig{
		BaseURL:  types.MustParseBaseURL(srv.URL),
		Timeout:  5,
		PageSize: 10,
	})
	if err != nil {
		t.Fatalf("NewClient failed: %v", err)
	}

	svc := newLocalTestService(t)
	svc.proxyEnabled = true
	svc.Features.RetrieveLocalFirst = true
	svc.tmfClient = client
	svc.ServerOperatorDid = "did:elsi:VATES-OP"

	// 1. Public resource BEFORE sync -> falls back to remote and caches locally.
	resp := svc.ListTMFObjects(context.Background(), &Request{
		Method:       http.MethodGet,
		Action:       ActionLIST,
		APIfamily:    "productCatalogManagement",
		APIVersion:   "v4",
		ResourceName: "productOffering",
		QueryParams:  url.Values{},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("unsynced public LIST expected 200, got %d (%v)", resp.StatusCode, resp.Body)
	}
	if got := remoteCalls.Load(); got == 0 {
		t.Fatalf("expected remote call for unsynced public resource, got 0")
	}
	list := resp.Body.([]repository.TMFObjectMap)
	if len(list) != 1 || list[0].ID() != "urn:ngsi-ld:product-offering:pub-1" {
		t.Fatalf("unexpected unsynced public LIST body: %+v", list)
	}

	// 2. Public resource AFTER sync -> served from local SQLite without calling remote.
	svc.markResourceSynced("productOffering")
	callsBefore := remoteCalls.Load()
	resp = svc.ListTMFObjects(context.Background(), &Request{
		Method:       http.MethodGet,
		Action:       ActionLIST,
		APIfamily:    "productCatalogManagement",
		APIVersion:   "v4",
		ResourceName: "productOffering",
		QueryParams:  url.Values{},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("synced public LIST expected 200, got %d (%v)", resp.StatusCode, resp.Body)
	}
	if remoteCalls.Load() != callsBefore {
		t.Fatalf("expected 0 remote calls for synced public resource, got %d", remoteCalls.Load()-callsBefore)
	}
	list = resp.Body.([]repository.TMFObjectMap)
	if len(list) != 1 || list[0].ID() != "urn:ngsi-ld:product-offering:pub-1" {
		t.Fatalf("unexpected synced public LIST body: %+v", list)
	}

	// 3. Non-public resource -> always calls remote even with RetrieveLocalFirst=true and synced flag.
	svc.markResourceSynced("productOrder")
	callsBefore = remoteCalls.Load()
	resp = svc.ListTMFObjects(context.Background(), &Request{
		Method:       http.MethodGet,
		Action:       ActionLIST,
		APIfamily:    "productOrderingManagement",
		APIVersion:   "v4",
		ResourceName: "productOrder",
		QueryParams:  url.Values{},
		AuthUser: types.AuthUser{
			IsAuthenticated:        true,
			OrganizationIdentifier: "VATES-SELLER1",
			IsLEAR:                 true,
		},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("non-public LIST expected 200, got %d (%v)", resp.StatusCode, resp.Body)
	}
	if remoteCalls.Load() <= callsBefore {
		t.Fatalf("expected remote call for non-public resource even with RetrieveLocalFirst=true")
	}
	list = resp.Body.([]repository.TMFObjectMap)
	if len(list) != 1 || list[0].ID() != "urn:ngsi-ld:product-order:priv-1" {
		t.Fatalf("unexpected non-public LIST body: %+v", list)
	}
}

func TestListRemoteObjects_NoLimitFetchesAllPages(t *testing.T) {
	page1 := `[
		{"id":"urn:ngsi-ld:product-offering:1","href":"urn:ngsi-ld:product-offering:1","@type":"productOffering","name":"O1","lifecycleStatus":"Launched","lastUpdate":"2026-12-20T00:00:00Z","relatedParty":[{"id":"urn:ngsi-ld:organization:did:elsi:S1","name":"did:elsi:S1","role":"Seller","@referredType":"Organization"},{"id":"urn:ngsi-ld:organization:did:elsi:OP","name":"did:elsi:OP","role":"SellerOperator","@referredType":"Organization"}]},
		{"id":"urn:ngsi-ld:product-offering:2","href":"urn:ngsi-ld:product-offering:2","@type":"productOffering","name":"O2","lifecycleStatus":"Launched","lastUpdate":"2026-12-20T00:00:00Z","relatedParty":[{"id":"urn:ngsi-ld:organization:did:elsi:S1","name":"did:elsi:S1","role":"Seller","@referredType":"Organization"},{"id":"urn:ngsi-ld:organization:did:elsi:OP","name":"did:elsi:OP","role":"SellerOperator","@referredType":"Organization"}]}
	]`
	page2 := `[
		{"id":"urn:ngsi-ld:product-offering:3","href":"urn:ngsi-ld:product-offering:3","@type":"productOffering","name":"O3","lifecycleStatus":"Launched","lastUpdate":"2026-12-20T00:00:00Z","relatedParty":[{"id":"urn:ngsi-ld:organization:did:elsi:S1","name":"did:elsi:S1","role":"Seller","@referredType":"Organization"},{"id":"urn:ngsi-ld:organization:did:elsi:OP","name":"did:elsi:OP","role":"SellerOperator","@referredType":"Organization"}]}
	]`

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Total-Count", "3")
		w.WriteHeader(http.StatusOK)
		switch r.URL.Query().Get("offset") {
		case "0":
			_, _ = w.Write([]byte(page1))
		case "2":
			_, _ = w.Write([]byte(page2))
		default:
			_, _ = w.Write([]byte("[]"))
		}
	}))
	defer srv.Close()

	client, err := NewClient(&TMFClientConfig{
		BaseURL:  types.MustParseBaseURL(srv.URL),
		Timeout:  5,
		PageSize: 2,
	})
	if err != nil {
		t.Fatalf("NewClient failed: %v", err)
	}

	svc := newLocalTestService(t)
	svc.proxyEnabled = true
	svc.tmfClient = client

	objs, headers, _, err := svc.listRemoteObjects(context.Background(), &Request{
		Method:       http.MethodGet,
		Action:       ActionLIST,
		APIfamily:    "productCatalogManagement",
		APIVersion:   "v4",
		ResourceName: "productOffering",
		QueryParams:  url.Values{"limit": {"-1"}},
	}, false)
	if err != nil {
		t.Fatalf("listRemoteObjects(limit=-1) failed: %v", err)
	}
	if len(objs) != 3 || headers["X-Result-Count"] != "3" || headers["X-Total-Count"] != "3" {
		t.Fatalf("expected all 3 objects across pages, got len=%d headers=%v", len(objs), headers)
	}
}

func TestListTMFObjects_RejectsNegativePagination(t *testing.T) {
	for _, proxyEnabled := range []bool{false, true} {
		modeName := "local"
		if proxyEnabled {
			modeName = "proxy"
		}
		t.Run(modeName, func(t *testing.T) {
			svc := newLocalTestService(t)
			svc.proxyEnabled = proxyEnabled

			for _, qp := range []url.Values{
				{"limit": {"-1"}},
				{"limit": {"-5"}},
				{"offset": {"-1"}},
			} {
				resp := svc.ListTMFObjects(context.Background(), &Request{
					Method:       http.MethodGet,
					Action:       ActionLIST,
					APIfamily:    "productCatalogManagement",
					APIVersion:   "v4",
					ResourceName: "productOffering",
					QueryParams:  qp,
				})
				if resp.StatusCode != http.StatusBadRequest {
					t.Fatalf("mode=%s query=%v expected 400, got %d (%v)", modeName, qp, resp.StatusCode, resp.Body)
				}
			}
		})
	}
}

func TestListTMFObjects_LimitZeroReturnsTotalCount(t *testing.T) {
	svc := newLocalTestService(t)
	for _, id := range []string{"urn:ngsi-ld:product-offering:lz-1", "urn:ngsi-ld:product-offering:lz-2"} {
		rec := repository.NewTMFRecord(
			id,
			"productOffering",
			"1.0",
			"v4",
			"2026-12-20T00:00:00Z",
			[]byte(`{"id":"`+id+`","href":"`+id+`","@type":"productOffering","lifecycleStatus":"Launched"}`),
		)
		if err := svc.storage.CreateObject(&Request{ResourceName: "productOffering"}, rec); err != nil {
			t.Fatalf("seed object %s: %v", id, err)
		}
	}

	resp := svc.ListTMFObjects(context.Background(), &Request{
		Method:       http.MethodGet,
		Action:       ActionLIST,
		APIfamily:    "productCatalogManagement",
		APIVersion:   "v4",
		ResourceName: "productOffering",
		QueryParams:  url.Values{"limit": {"0"}},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d (%v)", resp.StatusCode, resp.Body)
	}
	list := resp.Body.([]repository.TMFObjectMap)
	if len(list) != 0 {
		t.Fatalf("expected 0 objects, got %d", len(list))
	}
	if resp.Headers["X-Result-Count"] != "0" {
		t.Errorf("expected X-Result-Count=0, got %q", resp.Headers["X-Result-Count"])
	}
	if resp.Headers["X-Total-Count"] != "2" {
		t.Errorf("expected X-Total-Count=2, got %q", resp.Headers["X-Total-Count"])
	}
}
