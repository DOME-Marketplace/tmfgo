package fiber

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/DOME-Marketplace/tmfgo/config"
	svc "github.com/DOME-Marketplace/tmfgo/tmfserver/service"
	"github.com/DOME-Marketplace/tmfgo/types"
	"github.com/go-jose/go-jose/v4"
	"github.com/gofiber/fiber/v2"
	"github.com/golang-jwt/jwt/v5"
)

// ServiceInterface defines the methods used by the handler
type ServiceInterface interface {
	CreateGenericObject(req *svc.Request) *svc.Response
	GetGenericObject(req *svc.Request) *svc.Response
	UpdateGenericObject(req *svc.Request) *svc.Response
	DeleteGenericObject(req *svc.Request) *svc.Response
	ListGenericObjects(req *svc.Request) *svc.Response
}

// testHandler wraps the original handler to use an interface
type testHandler struct {
	service ServiceInterface
}

func (h *testHandler) ListGenericObjects(c *fiber.Ctx) error {
	jwtToken := ExtractJWTToken(c.Get("Authorization"))

	queryParams, _ := url.ParseQuery(string(c.Request().URI().QueryString()))
	req := &svc.Request{
		Method:       c.Method(),
		Action:       svc.ActionLIST,
		ResourceName: c.Params("resourceName"),
		QueryParams:  queryParams,
		AuthUser: types.AuthUser{
			IsAuthenticated:        true,
			IsLEAR:                 true,
			ProductCreatePower:     true,
			ProductUpdatePower:     true,
			ProductDeletePower:     true,
			OrganizationIdentifier: "1234567890",
			Organization:           "Test Organization",
			CommonName:             "Test User",
			Country:                "US",
			EmailAddress:           "[EMAIL_ADDRESS]",
			SerialNumber:           "1234567890",
			AccessToken:            jwtToken,
		},
	}

	resp := h.service.ListGenericObjects(req)
	return SendResponse(c, resp)
}

// mockService is a mock service for testing
type mockService struct{}

func (m *mockService) CreateGenericObject(req *svc.Request) *svc.Response {
	return &svc.Response{StatusCode: http.StatusNotImplemented}
}

func (m *mockService) GetGenericObject(req *svc.Request) *svc.Response {
	return &svc.Response{StatusCode: http.StatusNotImplemented}
}

func (m *mockService) UpdateGenericObject(req *svc.Request) *svc.Response {
	return &svc.Response{StatusCode: http.StatusNotImplemented}
}

func (m *mockService) DeleteGenericObject(req *svc.Request) *svc.Response {
	return &svc.Response{StatusCode: http.StatusNotImplemented}
}

func (m *mockService) ListGenericObjects(req *svc.Request) *svc.Response {
	// Return an empty list response
	headers := make(map[string]string)
	headers["X-Total-Count"] = "0"

	return &svc.Response{
		StatusCode: http.StatusOK,
		Headers:    headers,
		Body:       []map[string]any{}, // Empty array
	}
}

// TestListGenericObjectsEmptyList tests that the handler returns an empty JSON array and proper X-Total-Count header
func TestListGenericObjectsEmptyList(t *testing.T) {
	// Create handler with mock service
	mockSvc := &mockService{}
	handler := &testHandler{service: mockSvc}

	// Create fiber app
	app := fiber.New()

	// Setup route
	app.Get("/:resourceName", handler.ListGenericObjects)

	// Create request
	req := httptest.NewRequest("GET", "/NonExistentResource", nil)

	// Execute request
	resp, err := app.Test(req)
	if err != nil {
		t.Fatalf("fiber app test failed: %v", err)
	}
	defer func() {
		_ = resp.Body.Close()
	}()

	// Check status code
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected status 200, got %d", resp.StatusCode)
	}

	// Check X-Total-Count header
	totalCount := resp.Header.Get("X-Total-Count")
	if totalCount != "0" {
		t.Fatalf("expected X-Total-Count=0, got %s", totalCount)
	}

	// Check content type
	contentType := resp.Header.Get("Content-Type")
	if contentType != "application/json" {
		t.Fatalf("expected application/json content type, got %s", contentType)
	}

	// Check body is an empty JSON array
	var body []map[string]any
	err = json.NewDecoder(resp.Body).Decode(&body)
	if err != nil {
		t.Fatalf("failed to decode response body: %v", err)
	}

	if len(body) != 0 {
		t.Fatalf("expected empty array, got %d items", len(body))
	}
}

func newMockOIDCServer(t *testing.T) (string, *ecdsa.PrivateKey, string) {
	t.Helper()

	privKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("failed to generate ECDSA key: %v", err)
	}

	const kid = "test-kid"
	jwks := jose.JSONWebKeySet{
		Keys: []jose.JSONWebKey{
			{
				Key:       privKey.Public(),
				KeyID:     kid,
				Algorithm: string(jose.ES256),
				Use:       "sig",
			},
		},
	}

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"issuer":   srv.URL,
				"jwks_uri": srv.URL + "/jwks",
			})
		case "/jwks":
			_ = json.NewEncoder(w).Encode(jwks)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	return srv.URL, privKey, kid
}

func newTestParseHandler(t *testing.T, env config.Environment, verifySig bool, adminToken string) (*Handler, *ecdsa.PrivateKey, string) {
	t.Helper()

	serverURL, privKey, kid := newMockOIDCServer(t)
	cnf := &config.Config{
		Environment:                          env,
		AdminToken:                           adminToken,
		VerifierServer:                       types.MustParseBaseURL(serverURL),
		ServerOperatorName:                   "Test Operator",
		ServerOperatorCountry:                "ES",
		ServerEmailAddress:                   "operator@example.com",
		ServerOperatorOrganizationIdentifier: "VATES-00000000",
		LEARPower: types.OnePower{
			Type:     "domain",
			Domain:   "DOME",
			Function: "Onboarding",
			Action:   []string{"execute"},
		},
		ProductCreatePower: types.OnePower{
			Type:     "domain",
			Domain:   "DOME",
			Function: "ProductOffering",
			Action:   []string{"Create"},
		},
		ProductUpdatePower: types.OnePower{
			Type:     "domain",
			Domain:   "DOME",
			Function: "ProductOffering",
			Action:   []string{"Update"},
		},
		ProductDeletePower: types.OnePower{
			Type:     "domain",
			Domain:   "DOME",
			Function: "ProductOffering",
			Action:   []string{"Delete"},
		},
		Features: config.Features{
			VerifyJWTSignature: verifySig,
		},
	}

	s, err := svc.NewTMFService(cnf, nil, nil)
	if err != nil {
		t.Fatalf("failed to initialize TMF service: %v", err)
	}

	return &Handler{service: s}, privKey, kid
}

func signTestJWT(t *testing.T, privKey *ecdsa.PrivateKey, kid string, claims jwt.MapClaims) string {
	t.Helper()

	tok := jwt.NewWithClaims(jwt.SigningMethodES256, claims)
	if kid != "" {
		tok.Header["kid"] = kid
	}
	signed, err := tok.SignedString(privKey)
	if err != nil {
		t.Fatalf("failed to sign test JWT: %v", err)
	}
	return signed
}

func runParseRequest(t *testing.T, h *Handler, routePattern string, httpReq *http.Request) (*svc.Request, error) {
	t.Helper()

	app := fiber.New()
	var (
		parsedReq *svc.Request
		parseErr  error
	)
	app.All(routePattern, func(c *fiber.Ctx) error {
		parsedReq, parseErr = h.parseRequest(c)
		return c.SendStatus(fiber.StatusOK)
	})

	resp, err := app.Test(httpReq)
	if err != nil {
		t.Fatalf("fiber app.Test failed: %v", err)
	}
	defer func() {
		_ = resp.Body.Close()
	}()
	if resp.StatusCode != fiber.StatusOK {
		t.Fatalf("expected status 200 from test route, got %d", resp.StatusCode)
	}

	return parsedReq, parseErr
}

func TestParseRequest_RequiredPathParams(t *testing.T) {
	h, _, _ := newTestParseHandler(t, config.DOME_DEV, false, "test-admin-token")

	tests := []struct {
		name         string
		routePattern string
		targetURL    string
		wantErr      string
	}{
		{
			name:         "missing apiFamily",
			routePattern: "/tmf-api/:apiVersion/:resourceName",
			targetURL:    "/tmf-api/v4/productOffering",
			wantErr:      "apiFamily is compulsory",
		},
		{
			name:         "missing resourceName",
			routePattern: "/tmf-api/:apiFamily/:apiVersion",
			targetURL:    "/tmf-api/productCatalogManagement/v4",
			wantErr:      "resourceName is compulsory",
		},
		{
			name:         "missing apiVersion",
			routePattern: "/tmf-api/:apiFamily/:resourceName",
			targetURL:    "/tmf-api/productCatalogManagement/productOffering",
			wantErr:      "apiVersion is compulsory",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			httpReq := httptest.NewRequest(http.MethodGet, tc.targetURL, nil)
			parsed, err := runParseRequest(t, h, tc.routePattern, httpReq)
			if err == nil {
				t.Fatalf("expected error containing %q, got nil (req=%+v)", tc.wantErr, parsed)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("expected error containing %q, got %q", tc.wantErr, err.Error())
			}
			if parsed != nil {
				t.Fatalf("expected nil request on error, got %+v", parsed)
			}
		})
	}
}

func TestParseRequest_ResourceAndVersionValidation(t *testing.T) {
	h, _, _ := newTestParseHandler(t, config.DOME_DEV, false, "test-admin-token")
	const routePattern = "/tmf-api/:apiFamily/:apiVersion/:resourceName"

	t.Run("unknown resource", func(t *testing.T) {
		httpReq := httptest.NewRequest(http.MethodGet, "/tmf-api/productCatalogManagement/v4/nonExistentResource", nil)
		parsed, err := runParseRequest(t, h, routePattern, httpReq)
		if err == nil {
			t.Fatalf("expected error, got nil (req=%+v)", parsed)
		}
		if !strings.Contains(err.Error(), "unknown resource type: nonExistentResource") {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("mismatched apiFamily", func(t *testing.T) {
		httpReq := httptest.NewRequest(http.MethodGet, "/tmf-api/agreementManagement/v4/productOffering", nil)
		parsed, err := runParseRequest(t, h, routePattern, httpReq)
		if err == nil {
			t.Fatalf("expected error, got nil (req=%+v)", parsed)
		}
		want := "resource productOffering does not belong to apiFamily agreementManagement"
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("expected error containing %q, got %q", want, err.Error())
		}
	})

	validCases := []struct {
		name             string
		targetURL        string
		wantFamily       string
		wantVersion      string
		wantResourceName string
	}{
		{
			name:             "productCatalogManagement productOffering v4",
			targetURL:        "/tmf-api/productCatalogManagement/v4/productOffering",
			wantFamily:       "productCatalogManagement",
			wantVersion:      "v4",
			wantResourceName: "productOffering",
		},
		{
			name:             "agreementManagement agreement V5 normalized",
			targetURL:        "/tmf-api/agreementManagement/V5/agreement",
			wantFamily:       "agreementManagement",
			wantVersion:      "v5",
			wantResourceName: "agreement",
		},
		{
			name:             "party organization V4 normalized",
			targetURL:        "/tmf-api/party/V4/organization",
			wantFamily:       "party",
			wantVersion:      "v4",
			wantResourceName: "organization",
		},
		{
			name:             "case-insensitive resource lookup PascalCase",
			targetURL:        "/tmf-api/productCatalogManagement/v4/ProductOffering",
			wantFamily:       "productCatalogManagement",
			wantVersion:      "v4",
			wantResourceName: "productOffering",
		},
		{
			name:             "case-insensitive resource lookup lowercase",
			targetURL:        "/tmf-api/productCatalogManagement/v4/productoffering",
			wantFamily:       "productCatalogManagement",
			wantVersion:      "v4",
			wantResourceName: "productOffering",
		},
	}

	for _, tc := range validCases {
		t.Run(tc.name, func(t *testing.T) {
			httpReq := httptest.NewRequest(http.MethodGet, tc.targetURL, nil)
			parsed, err := runParseRequest(t, h, routePattern, httpReq)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if parsed.APIfamily != tc.wantFamily {
				t.Errorf("APIfamily = %q, want %q", parsed.APIfamily, tc.wantFamily)
			}
			if parsed.APIVersion != tc.wantVersion {
				t.Errorf("APIVersion = %q, want %q", parsed.APIVersion, tc.wantVersion)
			}
			if parsed.ResourceName != tc.wantResourceName {
				t.Errorf("ResourceName = %q, want %q", parsed.ResourceName, tc.wantResourceName)
			}
		})
	}
}

func TestParseRequest_MethodsAndActions(t *testing.T) {
	h, _, _ := newTestParseHandler(t, config.DOME_DEV, false, "test-admin-token")

	tests := []struct {
		name         string
		method       string
		routePattern string
		targetURL    string
		body         string
		wantAction   svc.HttpAction
		wantID       string
		wantNilBody  bool
	}{
		{
			name:         "GET collection is LIST",
			method:       http.MethodGet,
			routePattern: "/tmf-api/:apiFamily/:apiVersion/:resourceName",
			targetURL:    "/tmf-api/productCatalogManagement/v4/productOffering",
			wantAction:   svc.ActionLIST,
			wantID:       "",
			wantNilBody:  true,
		},
		{
			name:         "GET individual is READ",
			method:       http.MethodGet,
			routePattern: "/tmf-api/:apiFamily/:apiVersion/:resourceName/:id",
			targetURL:    "/tmf-api/productCatalogManagement/v4/productOffering/obj-1",
			wantAction:   svc.ActionREAD,
			wantID:       "obj-1",
			wantNilBody:  true,
		},
		{
			name:         "POST collection is CREATE",
			method:       http.MethodPost,
			routePattern: "/tmf-api/:apiFamily/:apiVersion/:resourceName",
			targetURL:    "/tmf-api/productCatalogManagement/v4/productOffering",
			body:         `{"name":"offer"}`,
			wantAction:   svc.ActionCREATE,
			wantID:       "",
		},
		{
			name:         "POST with id is CREATE",
			method:       http.MethodPost,
			routePattern: "/tmf-api/:apiFamily/:apiVersion/:resourceName/:id",
			targetURL:    "/tmf-api/productCatalogManagement/v4/productOffering/obj-1",
			body:         `{"name":"offer"}`,
			wantAction:   svc.ActionCREATE,
			wantID:       "obj-1",
		},
		{
			name:         "PUT collection is REPLACE",
			method:       http.MethodPut,
			routePattern: "/tmf-api/:apiFamily/:apiVersion/:resourceName",
			targetURL:    "/tmf-api/productCatalogManagement/v4/productOffering",
			body:         `{"id":"obj-1"}`,
			wantAction:   svc.ActionREPLACE,
			wantID:       "",
		},
		{
			name:         "PUT with id is REPLACE",
			method:       http.MethodPut,
			routePattern: "/tmf-api/:apiFamily/:apiVersion/:resourceName/:id",
			targetURL:    "/tmf-api/productCatalogManagement/v4/productOffering/obj-1",
			body:         `{"id":"obj-1"}`,
			wantAction:   svc.ActionREPLACE,
			wantID:       "obj-1",
		},
		{
			name:         "PATCH with id is UPDATE",
			method:       http.MethodPatch,
			routePattern: "/tmf-api/:apiFamily/:apiVersion/:resourceName/:id",
			targetURL:    "/tmf-api/productCatalogManagement/v4/productOffering/obj-1",
			body:         `{"name":"updated"}`,
			wantAction:   svc.ActionUPDATE,
			wantID:       "obj-1",
		},
		{
			name:         "DELETE with id is DELETE",
			method:       http.MethodDelete,
			routePattern: "/tmf-api/:apiFamily/:apiVersion/:resourceName/:id",
			targetURL:    "/tmf-api/productCatalogManagement/v4/productOffering/obj-1",
			wantAction:   svc.ActionDELETE,
			wantID:       "obj-1",
			wantNilBody:  true,
		},
		{
			name:         "HEAD has empty action",
			method:       http.MethodHead,
			routePattern: "/tmf-api/:apiFamily/:apiVersion/:resourceName",
			targetURL:    "/tmf-api/productCatalogManagement/v4/productOffering",
			wantAction:   "",
			wantID:       "",
			wantNilBody:  true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var bodyReader io.Reader
			if tc.body != "" {
				bodyReader = strings.NewReader(tc.body)
			}
			httpReq := httptest.NewRequest(tc.method, tc.targetURL, bodyReader)
			parsed, err := runParseRequest(t, h, tc.routePattern, httpReq)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if parsed.HealthRequest {
				t.Errorf("HealthRequest = true, want false")
			}
			if parsed.Method != tc.method {
				t.Errorf("Method = %q, want %q", parsed.Method, tc.method)
			}
			if parsed.Action != tc.wantAction {
				t.Errorf("Action = %q, want %q", parsed.Action, tc.wantAction)
			}
			if parsed.ID != tc.wantID {
				t.Errorf("ID = %q, want %q", parsed.ID, tc.wantID)
			}
			if tc.wantNilBody {
				if parsed.Body != nil {
					t.Errorf("Body = %q, want nil", string(parsed.Body))
				}
			} else if string(parsed.Body) != tc.body {
				t.Errorf("Body = %q, want %q", string(parsed.Body), tc.body)
			}
		})
	}
}

func TestParseRequest_IDParameter(t *testing.T) {
	h, _, _ := newTestParseHandler(t, config.DOME_DEV, false, "test-admin-token")
	const routePattern = "/tmf-api/:apiFamily/:apiVersion/:resourceName/:id"

	validCases := []struct {
		name   string
		rawID  string
		wantID string
	}{
		{
			name:   "plain URN ID",
			rawID:  "urn:ngsi-ld:product-offering:1234",
			wantID: "urn:ngsi-ld:product-offering:1234",
		},
		{
			name:   "percent-encoded URN ID",
			rawID:  "urn%3Angsi-ld%3Aproduct-offering%3A1234",
			wantID: "urn:ngsi-ld:product-offering:1234",
		},
		{
			name:   "percent-encoded space",
			rawID:  "foo%20bar",
			wantID: "foo bar",
		},
		{
			name:   "percent-encoded slash",
			rawID:  "id%2Fsub",
			wantID: "id/sub",
		},
		{
			name:   "plus sign unescaped as space by QueryUnescape",
			rawID:  "a+b",
			wantID: "a b",
		},
	}

	for _, tc := range validCases {
		t.Run(tc.name, func(t *testing.T) {
			httpReq := httptest.NewRequest(http.MethodGet, "/tmf-api/productCatalogManagement/v4/productOffering/"+tc.rawID, nil)
			parsed, err := runParseRequest(t, h, routePattern, httpReq)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if parsed.ID != tc.wantID {
				t.Errorf("ID = %q, want %q", parsed.ID, tc.wantID)
			}
		})
	}

	t.Run("invalid percent-encoding in id", func(t *testing.T) {
		httpReq := httptest.NewRequest(http.MethodGet, "/placeholder", nil)
		httpReq.RequestURI = "/tmf-api/productCatalogManagement/v4/productOffering/bad%ZZid"
		parsed, err := runParseRequest(t, h, routePattern, httpReq)
		if err == nil {
			t.Fatalf("expected error, got nil (req=%+v)", parsed)
		}
		if !strings.Contains(err.Error(), "error parsing the id parameter") {
			t.Fatalf("expected error containing %q, got %q", "error parsing the id parameter", err.Error())
		}
	})
}

func TestParseRequest_QueryParams(t *testing.T) {
	h, _, _ := newTestParseHandler(t, config.DOME_DEV, false, "test-admin-token")
	const routePattern = "/tmf-api/:apiFamily/:apiVersion/:resourceName"

	t.Run("no query string", func(t *testing.T) {
		httpReq := httptest.NewRequest(http.MethodGet, "/tmf-api/productCatalogManagement/v4/productOffering", nil)
		parsed, err := runParseRequest(t, h, routePattern, httpReq)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(parsed.QueryParams) != 0 {
			t.Errorf("expected empty QueryParams, got %v", parsed.QueryParams)
		}
	})

	t.Run("standard limit and offset", func(t *testing.T) {
		httpReq := httptest.NewRequest(http.MethodGet, "/tmf-api/productCatalogManagement/v4/productOffering?limit=10&offset=20", nil)
		parsed, err := runParseRequest(t, h, routePattern, httpReq)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := url.Values{
			"limit":  {"10"},
			"offset": {"20"},
		}
		if !reflect.DeepEqual(parsed.QueryParams, want) {
			t.Errorf("QueryParams = %v, want %v", parsed.QueryParams, want)
		}
	})

	t.Run("comma-separated fields", func(t *testing.T) {
		httpReq := httptest.NewRequest(http.MethodGet, "/tmf-api/productCatalogManagement/v4/productOffering?fields=description,status,version", nil)
		parsed, err := runParseRequest(t, h, routePattern, httpReq)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := url.Values{
			"fields": {"description", "status", "version"},
		}
		if !reflect.DeepEqual(parsed.QueryParams, want) {
			t.Errorf("QueryParams = %v, want %v", parsed.QueryParams, want)
		}
	})

	t.Run("repeated keys with commas whitespace and empty segments", func(t *testing.T) {
		httpReq := httptest.NewRequest(http.MethodGet, "/tmf-api/productCatalogManagement/v4/productOffering?fields=description,%20status,&pepe=1&fields=version,", nil)
		parsed, err := runParseRequest(t, h, routePattern, httpReq)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := url.Values{
			"fields": {"description", "status", "version"},
			"pepe":   {"1"},
		}
		if !reflect.DeepEqual(parsed.QueryParams, want) {
			t.Errorf("QueryParams = %v, want %v", parsed.QueryParams, want)
		}
	})

	t.Run("key with only empty and whitespace comma segments", func(t *testing.T) {
		httpReq := httptest.NewRequest(http.MethodGet, "/tmf-api/productCatalogManagement/v4/productOffering?fields=,%20,", nil)
		parsed, err := runParseRequest(t, h, routePattern, httpReq)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(parsed.QueryParams["fields"]) != 0 {
			t.Errorf("expected empty slice for fields, got %v", parsed.QueryParams["fields"])
		}
	})

	t.Run("invalid percent-encoding in query", func(t *testing.T) {
		httpReq := httptest.NewRequest(http.MethodGet, "/placeholder", nil)
		httpReq.RequestURI = "/tmf-api/productCatalogManagement/v4/productOffering?fields=%ZZ"
		parsed, err := runParseRequest(t, h, routePattern, httpReq)
		if err == nil {
			t.Fatalf("expected error, got nil (req=%+v)", parsed)
		}
		if !strings.Contains(err.Error(), "error parsing the request query") {
			t.Fatalf("expected error containing %q, got %q", "error parsing the request query", err.Error())
		}
	})

	t.Run("semicolon in query", func(t *testing.T) {
		httpReq := httptest.NewRequest(http.MethodGet, "/placeholder", nil)
		httpReq.RequestURI = "/tmf-api/productCatalogManagement/v4/productOffering?a=1;b=2"
		parsed, err := runParseRequest(t, h, routePattern, httpReq)
		if err == nil {
			t.Fatalf("expected error, got nil (req=%+v)", parsed)
		}
		if !strings.Contains(err.Error(), "error parsing the request query") {
			t.Fatalf("expected error containing %q, got %q", "error parsing the request query", err.Error())
		}
	})
}

func TestParseRequest_Authorization(t *testing.T) {
	const (
		routePattern = "/tmf-api/:apiFamily/:apiVersion/:resourceName"
		targetURL    = "/tmf-api/productCatalogManagement/v4/productOffering"
		adminToken   = "super-secret-admin-token"
	)

	domeClaims := func() jwt.MapClaims {
		return jwt.MapClaims{
			"sub": "did:elsi:VATES-12345678",
			"vc": map[string]any{
				"credentialSubject": map[string]any{
					"mandate": map[string]any{
						"mandator": map[string]any{
							"organization":           "DOME Org",
							"organizationIdentifier": "VATES-12345678",
							"country":                "ES",
							"commonName":             "Jane Doe",
							"emailAddress":           "jane@example.com",
							"serialNumber":           "SN-123",
						},
						"power": []map[string]any{
							{
								"type":     "domain",
								"domain":   "DOME",
								"function": "ProductOffering",
								"action":   []string{"Create"},
							},
						},
					},
				},
			},
		}
	}

	isbeClaims := func() jwt.MapClaims {
		return jwt.MapClaims{
			"organization":            "ISBE Org",
			"organization_identifier": "VATES-87654321",
			"name":                    "John ISBE",
			"user_identifier":         "USER-999",
			"email":                   "john@isbe.example",
			"country":                 "ES",
			"power": []map[string]any{
				{
					"type":     "domain",
					"domain":   "DOME",
					"function": "Onboarding",
					"action":   []string{"execute"},
				},
			},
		}
	}

	t.Run("no Authorization header yields guest user", func(t *testing.T) {
		h, _, _ := newTestParseHandler(t, config.DOME_DEV, true, adminToken)
		httpReq := httptest.NewRequest(http.MethodGet, targetURL, nil)
		parsed, err := runParseRequest(t, h, routePattern, httpReq)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !reflect.DeepEqual(parsed.AuthUser, types.AuthUser{}) {
			t.Errorf("expected zero AuthUser, got %+v", parsed.AuthUser)
		}
	})

	t.Run("empty Authorization header yields guest user", func(t *testing.T) {
		h, _, _ := newTestParseHandler(t, config.DOME_DEV, true, adminToken)
		httpReq := httptest.NewRequest(http.MethodGet, targetURL, nil)
		httpReq.Header.Set("Authorization", "")
		parsed, err := runParseRequest(t, h, routePattern, httpReq)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !reflect.DeepEqual(parsed.AuthUser, types.AuthUser{}) {
			t.Errorf("expected zero AuthUser, got %+v", parsed.AuthUser)
		}
	})

	t.Run("Bearer without token fails as invalid access token", func(t *testing.T) {
		h, _, _ := newTestParseHandler(t, config.DOME_DEV, true, adminToken)
		httpReq := httptest.NewRequest(http.MethodGet, targetURL, nil)
		httpReq.Header.Set("Authorization", "Bearer ")
		parsed, err := runParseRequest(t, h, routePattern, httpReq)
		if err == nil {
			t.Fatalf("expected error, got nil (req=%+v)", parsed)
		}
		if !strings.Contains(err.Error(), "invalid access token") {
			t.Fatalf("expected error containing %q, got %q", "invalid access token", err.Error())
		}
	})

	for _, headerVal := range []string{"Bearer " + adminToken, adminToken} {
		t.Run("admin token "+headerVal, func(t *testing.T) {
			h, _, _ := newTestParseHandler(t, config.DOME_DEV, true, adminToken)
			httpReq := httptest.NewRequest(http.MethodGet, targetURL, nil)
			httpReq.Header.Set("Authorization", headerVal)
			parsed, err := runParseRequest(t, h, routePattern, httpReq)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			u := parsed.AuthUser
			if !u.IsAuthenticated || !u.IsLEAR || !u.IsOwner || !u.ProductCreatePower || !u.ProductUpdatePower || !u.ProductDeletePower {
				t.Errorf("expected all admin flags true, got %+v", u)
			}
			if u.Organization != "Test Operator" || u.OrganizationIdentifier != "VATES-00000000" || u.Country != "ES" || u.EmailAddress != "operator@example.com" || u.CommonName != "Test Operator" || u.SerialNumber != "VATES-00000000" {
				t.Errorf("unexpected operator metadata in AuthUser: %+v", u)
			}
			if u.TokenMap == nil || u.TokenMap["organization_identifier"] != "VATES-00000000" {
				t.Errorf("unexpected TokenMap: %v", u.TokenMap)
			}
		})
	}

	t.Run("valid verified DOME JWT", func(t *testing.T) {
		h, privKey, kid := newTestParseHandler(t, config.DOME_DEV, true, adminToken)
		tok := signTestJWT(t, privKey, kid, domeClaims())
		httpReq := httptest.NewRequest(http.MethodGet, targetURL, nil)
		httpReq.Header.Set("Authorization", "Bearer "+tok)

		parsed, err := runParseRequest(t, h, routePattern, httpReq)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		u := parsed.AuthUser
		if !u.IsAuthenticated {
			t.Errorf("expected IsAuthenticated true")
		}
		if u.Organization != "DOME Org" || u.OrganizationIdentifier != "VATES-12345678" || u.Country != "ES" || u.CommonName != "Jane Doe" || u.EmailAddress != "jane@example.com" || u.SerialNumber != "SN-123" {
			t.Errorf("unexpected DOME AuthUser fields: %+v", u)
		}
		if u.AccessToken != tok {
			t.Errorf("AccessToken mismatch")
		}
		if u.TokenMap == nil || u.TokenMap["tokenType"] != svc.DOMEAccessToken {
			t.Errorf("unexpected TokenMap: %v", u.TokenMap)
		}
		if !u.ProductCreatePower || u.IsLEAR || u.ProductUpdatePower || u.ProductDeletePower {
			t.Errorf("unexpected power flags: %+v", u)
		}
	})

	t.Run("valid verified ISBE JWT", func(t *testing.T) {
		h, privKey, kid := newTestParseHandler(t, config.ISBE_DEV, true, adminToken)
		tok := signTestJWT(t, privKey, kid, isbeClaims())
		httpReq := httptest.NewRequest(http.MethodGet, targetURL, nil)
		httpReq.Header.Set("Authorization", "Bearer "+tok)

		parsed, err := runParseRequest(t, h, routePattern, httpReq)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		u := parsed.AuthUser
		if !u.IsAuthenticated || !u.IsLEAR || !u.ProductCreatePower || !u.ProductUpdatePower || !u.ProductDeletePower {
			t.Errorf("expected authenticated LEAR with all product powers, got %+v", u)
		}
		if u.Organization != "ISBE Org" || u.OrganizationIdentifier != "VATES-87654321" || u.CommonName != "John ISBE" || u.SerialNumber != "USER-999" || u.EmailAddress != "john@isbe.example" || u.Country != "ES" {
			t.Errorf("unexpected ISBE AuthUser fields: %+v", u)
		}
		if u.AccessToken != tok {
			t.Errorf("AccessToken mismatch")
		}
		if u.TokenMap == nil || u.TokenMap["tokenType"] != svc.ISBEAccessToken {
			t.Errorf("unexpected TokenMap: %v", u.TokenMap)
		}
	})

	t.Run("VerifyJWTSignature false accepts untrusted signature", func(t *testing.T) {
		h, _, _ := newTestParseHandler(t, config.DOME_DEV, false, adminToken)
		otherKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			t.Fatalf("failed to generate key: %v", err)
		}
		tok := signTestJWT(t, otherKey, "untrusted-kid", domeClaims())
		httpReq := httptest.NewRequest(http.MethodGet, targetURL, nil)
		httpReq.Header.Set("Authorization", "Bearer "+tok)

		parsed, err := runParseRequest(t, h, routePattern, httpReq)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !parsed.AuthUser.IsAuthenticated || parsed.AuthUser.OrganizationIdentifier != "VATES-12345678" {
			t.Errorf("unexpected AuthUser: %+v", parsed.AuthUser)
		}
	})

	t.Run("invalid JWT errors", func(t *testing.T) {
		h, privKey, _ := newTestParseHandler(t, config.DOME_DEV, true, adminToken)
		otherKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			t.Fatalf("failed to generate key: %v", err)
		}

		badTokens := []struct {
			name  string
			token string
		}{
			{
				name:  "malformed JWT",
				token: "not-a-jwt",
			},
			{
				name:  "wrong signing key",
				token: signTestJWT(t, otherKey, "test-kid", domeClaims()),
			},
			{
				name:  "missing kid header",
				token: signTestJWT(t, privKey, "", domeClaims()),
			},
			{
				name:  "unknown kid header",
				token: signTestJWT(t, privKey, "unknown-kid", domeClaims()),
			},
			{
				name:  "validly signed DOME JWT missing vc claim",
				token: signTestJWT(t, privKey, "test-kid", jwt.MapClaims{"sub": "no-vc"}),
			},
		}

		for _, tc := range badTokens {
			t.Run(tc.name, func(t *testing.T) {
				httpReq := httptest.NewRequest(http.MethodGet, targetURL, nil)
				httpReq.Header.Set("Authorization", "Bearer "+tc.token)
				parsed, err := runParseRequest(t, h, routePattern, httpReq)
				if err == nil {
					t.Fatalf("expected error, got nil (req=%+v)", parsed)
				}
				if !strings.Contains(err.Error(), "invalid access token") {
					t.Fatalf("expected error containing %q, got %q", "invalid access token", err.Error())
				}
			})
		}
	})
}

func TestParseRequest_BodyHandlingAndImmutability(t *testing.T) {
	h, _, _ := newTestParseHandler(t, config.DOME_DEV, false, "test-admin-token")
	const (
		colPattern = "/tmf-api/:apiFamily/:apiVersion/:resourceName"
		idPattern  = "/tmf-api/:apiFamily/:apiVersion/:resourceName/:id"
	)

	t.Run("body copied for POST PUT PATCH", func(t *testing.T) {
		payload := []byte(`{"name":"offering-1","lifecycleStatus":"Active"}`)
		cases := []struct {
			method       string
			routePattern string
			targetURL    string
		}{
			{http.MethodPost, colPattern, "/tmf-api/productCatalogManagement/v4/productOffering"},
			{http.MethodPut, colPattern, "/tmf-api/productCatalogManagement/v4/productOffering"},
			{http.MethodPatch, idPattern, "/tmf-api/productCatalogManagement/v4/productOffering/id-1"},
		}
		for _, tc := range cases {
			t.Run(tc.method, func(t *testing.T) {
				httpReq := httptest.NewRequest(tc.method, tc.targetURL, bytes.NewReader(payload))
				parsed, err := runParseRequest(t, h, tc.routePattern, httpReq)
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if !bytes.Equal(parsed.Body, payload) {
					t.Errorf("Body = %q, want %q", string(parsed.Body), string(payload))
				}
			})
		}
	})

	t.Run("POST with empty body has non-nil empty slice", func(t *testing.T) {
		httpReq := httptest.NewRequest(http.MethodPost, "/tmf-api/productCatalogManagement/v4/productOffering", nil)
		parsed, err := runParseRequest(t, h, colPattern, httpReq)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if parsed.Body == nil || len(parsed.Body) != 0 {
			t.Errorf("expected non-nil empty Body, got %#v", parsed.Body)
		}
	})

	t.Run("GET and DELETE ignore body", func(t *testing.T) {
		payload := []byte(`{"ignored":true}`)
		cases := []struct {
			method       string
			routePattern string
			targetURL    string
		}{
			{http.MethodGet, colPattern, "/tmf-api/productCatalogManagement/v4/productOffering"},
			{http.MethodDelete, idPattern, "/tmf-api/productCatalogManagement/v4/productOffering/id-1"},
		}
		for _, tc := range cases {
			t.Run(tc.method, func(t *testing.T) {
				httpReq := httptest.NewRequest(tc.method, tc.targetURL, bytes.NewReader(payload))
				parsed, err := runParseRequest(t, h, tc.routePattern, httpReq)
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if parsed.Body != nil {
					t.Errorf("expected nil Body for %s, got %q", tc.method, string(parsed.Body))
				}
			})
		}
	})

	t.Run("Body is an immutable copy", func(t *testing.T) {
		payload := []byte(`{"name":"immutable"}`)
		app := fiber.New()
		var (
			parsedReq *svc.Request
			parseErr  error
		)
		app.Post(colPattern, func(c *fiber.Ctx) error {
			parsedReq, parseErr = h.parseRequest(c)
			if len(c.Body()) > 0 {
				c.Body()[0] = 'X'
			}
			return c.SendStatus(fiber.StatusOK)
		})

		httpReq := httptest.NewRequest(http.MethodPost, "/tmf-api/productCatalogManagement/v4/productOffering", bytes.NewReader(payload))
		resp, err := app.Test(httpReq)
		if err != nil {
			t.Fatalf("fiber app.Test failed: %v", err)
		}
		_ = resp.Body.Close()
		if parseErr != nil {
			t.Fatalf("unexpected parseRequest error: %v", parseErr)
		}
		if !bytes.Equal(parsedReq.Body, payload) {
			t.Errorf("parsedReq.Body was mutated: got %q, want %q", string(parsedReq.Body), string(payload))
		}
	})
}
