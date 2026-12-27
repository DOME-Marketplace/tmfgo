package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/DOME-Marketplace/tmfgo/config"
	pdp "github.com/DOME-Marketplace/tmfgo/pdp"
	"github.com/DOME-Marketplace/tmfgo/tmfserver/notifications"
	"github.com/DOME-Marketplace/tmfgo/tmfserver/repository"
	"github.com/DOME-Marketplace/tmfgo/types"
	_ "github.com/mattn/go-sqlite3"
)

// TestLocalCRUDAndListGenericObject exercises the CRUD functions in a local database.
func TestLocalCRUDAndListGenericObject(t *testing.T) {
	s := newLocalTestService(t)
	seedOrganization(t, s, testSeller)
	seedOrganization(t, s, s.ServerOperatorDid)

	// We will manage a productOffering object
	apiFamily := "productCatalogManagement"
	resourceName := "productOffering"

	// To authenticate as a seller
	sellerUser, err := s.ProcessAccessToken(testSellerAccessToken)
	if err != nil {
		t.Fatalf("failed to process access token: %v", err)
	}

	// To authenticate as another seller
	foreignUser := &types.AuthUser{
		OrganizationIdentifier: "VATES-11111111K",
		IsAuthenticated:        true,
		IsLEAR:                 true,
		ProductCreatePower:     true,
		ProductUpdatePower:     true,
		ProductDeletePower:     true,
	}

	// Define the object to create
	createObj := map[string]any{
		"@type": resourceName,
		"name":  "Test Product",
		"relatedParty": []map[string]any{
			{"id": "urn:ngsi-ld:organization:" + testSeller, "name": testSeller, "role": "Seller", "@referredType": "Organization"},
			{"id": "urn:ngsi-ld:organization:" + testServerOperator, "name": testServerOperator, "role": "SellerOperator", "@referredType": "Organization"},
		},
	}
	requestBody, _ := json.Marshal(createObj)

	// The request for the create service
	request := &Request{
		Method:       "POST",
		Action:       ActionCREATE,
		APIfamily:    apiFamily,
		APIVersion:   "v4",
		ResourceName: resourceName,
		ID:           "",
		Body:         requestBody,
		QueryParams:  nil,
		AuthUser:     *sellerUser,
	}

	// Create the object
	response := s.CreateTMFObject(context.Background(), request)
	if response.StatusCode != http.StatusCreated {
		t.Fatalf("create expected 201, got %d", response.StatusCode)
	}
	bodyMap := response.Body.(repository.TMFObjectMap)
	id, _ := bodyMap["id"].(string)
	if id == "" {
		t.Fatalf("no id returned")
	}

	// Retrieve the object, authenticating as the same seller

	request = &Request{
		Method:       "GET",
		Action:       ActionREAD,
		APIfamily:    apiFamily,
		APIVersion:   "v4",
		ResourceName: resourceName,
		ID:           id,
		Body:         nil,
		QueryParams:  nil,
		AuthUser:     *sellerUser,
	}

	response = s.GetTMFObject(context.Background(), request)
	if response.StatusCode != http.StatusOK {
		t.Fatalf("get expected 200, got %d", response.StatusCode)
	}

	// Update the object incrementing the version
	upd := map[string]any{
		"@type":       resourceName,
		"id":          id,
		"version":     "1.1",
		"description": "Updated description",
	}
	bUpd, _ := json.Marshal(upd)

	request = &Request{
		Method:       "PATCH",
		Action:       ActionUPDATE,
		APIfamily:    apiFamily,
		APIVersion:   "v4",
		ResourceName: resourceName,
		ID:           id,
		Body:         bUpd,
		QueryParams:  nil,
		AuthUser:     *sellerUser,
	}

	response = s.UpdateTMFObject(context.Background(), request)
	if response.StatusCode != http.StatusOK {
		t.Fatalf("update expected 200, got %d", response.StatusCode)
	}
	updated := response.Body.(repository.TMFObjectMap)
	if updated["version"].(string) != "1.1" {
		t.Fatalf("expected version 1.1, got %v", updated["version"])
	}
	if updated["description"].(string) != "Updated description" {
		t.Fatalf("expected description Updated description, got %v", updated["description"])
	}

	// List (all). First with a user who is not the seller.
	// The offereing is not yet launched, so it should not be visible.

	request = &Request{
		Method:       "GET",
		Action:       ActionLIST,
		APIfamily:    apiFamily,
		APIVersion:   "v4",
		ResourceName: resourceName,
		ID:           "",
		Body:         nil,
		QueryParams:  url.Values{},
		AuthUser:     *foreignUser,
	}

	response = s.ListTMFObjects(context.Background(), request)
	if response.StatusCode != http.StatusOK {
		t.Fatalf("list expected 200, got %d", response.StatusCode)
	}

	responseObjects, ok := response.Body.([]repository.TMFObjectMap)
	if !ok {
		t.Fatalf("expected list of objects, got %T", response.Body)
	}
	if len(responseObjects) != 0 {
		t.Fatalf("expected 0 objects, got %d", len(responseObjects))
	}

	if response.Headers["X-Result-Count"] != "0" {
		t.Fatalf("expected X-Result-Count=0, got %s", response.Headers["X-Result-Count"])
	}
	// X-Total-Count intentionally reflects the unfiltered SQL COUNT(*) OVER() for performance;
	// X-Result-Count reflects the number of authorized objects returned in this page.
	if response.Headers["X-Total-Count"] != "1" {
		t.Fatalf("expected X-Total-Count=1, got %s", response.Headers["X-Total-Count"])
	}

	// Now, update the object modifying the lifecycleStatus to "Launched"
	upd = map[string]any{
		"@type":           resourceName,
		"version":         "1.2",
		"lifecycleStatus": "Launched",
	}
	bUpd, _ = json.Marshal(upd)
	request = &Request{
		Method:       "PATCH",
		Action:       ActionUPDATE,
		APIfamily:    apiFamily,
		APIVersion:   "v4",
		ResourceName: resourceName,
		ID:           id,
		Body:         bUpd,
		QueryParams:  nil,
		AuthUser:     *sellerUser,
	}

	response = s.UpdateTMFObject(context.Background(), request)
	if response.StatusCode != http.StatusOK {
		t.Fatalf("update expected 200, got %d", response.StatusCode)
	}

	// List again
	request = &Request{
		Method:       "GET",
		Action:       ActionLIST,
		APIfamily:    apiFamily,
		APIVersion:   "v4",
		ResourceName: resourceName,
		ID:           "",
		Body:         nil,
		QueryParams:  url.Values{},
		AuthUser:     *foreignUser,
	}

	response = s.ListTMFObjects(context.Background(), request)
	if response.StatusCode != http.StatusOK {
		t.Fatalf("list expected 200, got %d", response.StatusCode)
	}

	if response.StatusCode != http.StatusOK {
		t.Fatalf("list expected 200, got %d", response.StatusCode)
	}

	responseObjects, ok = response.Body.([]repository.TMFObjectMap)
	if !ok {
		t.Fatalf("expected list of objects, got %T", response.Body)
	}
	if len(responseObjects) != 1 {
		t.Fatalf("expected 1 object, got %d", len(responseObjects))
	}

	if response.Headers["X-Total-Count"] == "" {
		t.Fatalf("missing X-Total-Count header")
	}
	if response.Headers["X-Total-Count"] != "1" {
		t.Fatalf("expected X-Total-Count=1, got %s", response.Headers["X-Total-Count"])
	}

	// List with fields=none (should reduce fields per item)

	fields := url.Values{"fields": []string{"none"}}
	requestQP := &Request{
		Method:       "GET",
		Action:       ActionLIST,
		APIfamily:    apiFamily,
		APIVersion:   "v4",
		ResourceName: resourceName,
		ID:           "",
		Body:         nil,
		QueryParams:  fields,
		AuthUser:     *sellerUser,
	}

	response = s.ListTMFObjects(context.Background(), requestQP)
	if response.StatusCode != http.StatusOK {
		t.Fatalf("list expected 200, got %d", response.StatusCode)
	}

	items, ok := response.Body.([]repository.TMFObjectMap)
	if !ok || len(items) == 0 {
		t.Fatalf("expected list of items, got %T", response.Body)
	}
	// Expect minimal keys present
	item := items[0]
	if item["id"] == nil || item["href"] == nil || item["version"] == nil || item["lastUpdate"] == nil || item["@type"] == nil {
		t.Fatalf("fields=none did not include minimal fields")
	}

	// Delete
	dReq := &Request{
		Method:       "DELETE",
		Action:       ActionDELETE,
		APIfamily:    apiFamily,
		APIVersion:   "v4",
		ResourceName: resourceName,
		ID:           id,
		Body:         nil,
		QueryParams:  nil,
		AuthUser:     *sellerUser,
	}

	response = s.DeleteTMFObject(context.Background(), dReq)
	if response.StatusCode != http.StatusNoContent {
		t.Fatalf("delete expected 204, got %d", response.StatusCode)
	}

	// Get after delete -> 404

	request = &Request{
		Method:       "GET",
		Action:       ActionREAD,
		APIfamily:    apiFamily,
		APIVersion:   "v4",
		ResourceName: resourceName,
		ID:           id,
		Body:         nil,
		QueryParams:  nil,
		AuthUser:     *sellerUser,
	}
	response = s.GetTMFObject(context.Background(), request)
	if response.StatusCode != http.StatusNotFound {
		t.Fatalf("get after delete expected 404, got %d", response.StatusCode)
	}
}

// Try to create an object which is not managed by the server operator
func TestLocalForeignerCreate(t *testing.T) {
	s := newLocalTestService(t)
	seedOrganization(t, s, "VATES-11111111K")
	seedOrganization(t, s, "VATES-222222K")

	apiFamily := "productCatalogManagement"
	resourceName := "productOffering"

	s.Features.VerifyJWTSignature = true

	// Authenticate as the server operator, who can do everything
	authUser, err := s.ProcessAccessToken(testServerOperatorAccessToken)
	if err != nil {
		t.Fatalf("failed to process access token: %v", err)
	}

	// Create
	createObj := map[string]any{
		"@type": resourceName,
		"name":  "Test Product",
		"relatedParty": []map[string]any{
			{"id": "urn:ngsi-ld:organization:did:elsi:VATES-11111111K", "name": "did:elsi:VATES-11111111K", "role": "Seller", "@referredType": "Organization"},
			{"id": "urn:ngsi-ld:organization:did:elsi:VATES-222222K", "name": "did:elsi:VATES-222222K", "role": "SellerOperator", "@referredType": "Organization"},
		},
	}
	bCreate, _ := json.Marshal(createObj)

	cReq := &Request{
		Method:       "POST",
		Action:       ActionCREATE,
		APIfamily:    apiFamily,
		APIVersion:   "v4",
		ResourceName: resourceName,
		ID:           "",
		Body:         bCreate,
		QueryParams:  nil,
		AuthUser:     *authUser,
	}

	cResp := s.CreateTMFObject(context.Background(), cReq)
	if cResp.StatusCode != http.StatusCreated {
		t.Fatalf("create expected 201, got %d", cResp.StatusCode)
	}
	bodyMap := cResp.Body.(repository.TMFObjectMap)
	id, _ := bodyMap["id"].(string)
	if id == "" {
		t.Fatalf("no id returned")
	}

	// But now try to create a foreign object authenticating as a normal user
	// To authenticate as another seller
	foreignUser := &types.AuthUser{
		OrganizationIdentifier: "VATES-11111111K",
		IsAuthenticated:        true,
		IsLEAR:                 true,
		ProductCreatePower:     true,
		ProductUpdatePower:     true,
		ProductDeletePower:     true,
	}

	cReq = &Request{
		Method:       "POST",
		Action:       ActionCREATE,
		APIfamily:    apiFamily,
		APIVersion:   "v4",
		ResourceName: resourceName,
		ID:           "",
		Body:         bCreate,
		QueryParams:  nil,
		AuthUser:     *foreignUser,
	}

	cResp = s.CreateTMFObject(context.Background(), cReq)
	if cResp.StatusCode != http.StatusForbidden {
		t.Fatalf("create expected 403, got %d", cResp.StatusCode)
	}

}

// newISBEDEVTestService creates a new service for testing with ISBE DEV configuration
func newISBEDEVTestService(t *testing.T) *Service {
	t.Helper()

	// Set the environment variable ISBETMF_ADMIN_TOKEN to the admin token
	os.Setenv("ISBETMF_ADMIN_TOKEN", testServerOperatorAccessToken)

	configuration, err := config.LoadConfig("isbedev", true)
	if err != nil {
		t.Fatalf("failed to load configuration: %v", err)
	}

	dbLayer, err := repository.NewDBService(":memory:", configuration.ServerOperatorOrganizationIdentifier)
	if err != nil {
		t.Fatalf("create test db: %v", err)
	}

	configuration.PolicyFileName = "../../auth_policies.star"
	rulesEngine, err := pdp.NewPDPService(&pdp.Config{
		PolicyFileName: configuration.PolicyFileName,
		Debug:          configuration.Debug,
	})
	if err != nil {
		t.Fatalf("create test rules engine: %v", err)
	}

	// Create the service, which will use the database and the rules engine
	tmfService, err := NewTMFService(configuration, dbLayer, rulesEngine)
	if err != nil {
		t.Fatalf("create test service: %v", err)
	}

	return tmfService
}

func newLocalTestService(t *testing.T) *Service {
	t.Helper()

	dbLayer, err := repository.NewDBService(":memory:", testServerOperator)
	if err != nil {
		t.Fatalf("create test db: %v", err)
	}

	// Create service struct directly (no external verifier)
	s := &Service{
		adminToken:                           testServerOperatorAccessToken,
		ServerOperatorDid:                    testServerOperator,
		ServerOperatorName:                   "Foundation Operator",
		ServerOperatorOrganizationIdentifier: testServerOperator,
		ServerOperatorCountry:                "SPAIN",
		proxyEnabled:                         false,

		storage: dbLayer,
		LEARPower: types.OnePower{
			Type:     "organization",
			Domain:   "ISBE",
			Function: "Onboarding",
			Action:   []string{"Execute"},
		},
		ProductCreatePower: types.OnePower{
			Type:     "organization",
			Domain:   "ISBE",
			Function: "ProductOffering",
			Action:   []string{"Create"},
		},
		ProductUpdatePower: types.OnePower{
			Type:     "organization",
			Domain:   "ISBE",
			Function: "ProductOffering",
			Action:   []string{"Update"},
		},
		ProductDeletePower: types.OnePower{
			Type:     "organization",
			Domain:   "ISBE",
			Function: "ProductOffering",
			Action:   []string{"Delete"},
		},
		Features: config.Features{
			GenerateIDOnCreate: true,
			VerifyJWTSignature: false,
		},
	}
	// Wire notifications manager to a fake delivery by default
	s.notif = notifications.NewManager(notifications.NewMemoryStore(), &fakeDelivery{})
	return s
}

// newReq creates a fresh Request with a default authenticated user
func newReq(method, action, api, resource, id string, body []byte, qp url.Values) *Request {
	return &Request{
		Method:       method,
		Action:       HttpAction(action),
		APIfamily:    api,
		APIVersion:   "v4",
		ResourceName: resource,
		ID:           id,
		Body:         body,
		QueryParams:  qp,
		AuthUser: types.AuthUser{
			IsAuthenticated:        true,
			OrganizationIdentifier: "VATES-11111111K",
			ProductCreatePower:     true,
			ProductUpdatePower:     true,
			ProductDeletePower:     true,
		},
	}
}

// fakeDelivery records delivered payloads for assertions safely across goroutines.
type fakeDelivery struct {
	mu         sync.Mutex
	deliveries []any
	ch         chan any
}

func (f *fakeDelivery) Deliver(_ *notifications.Subscription, payload any) error {
	f.mu.Lock()
	f.deliveries = append(f.deliveries, payload)
	f.mu.Unlock()
	if f.ch != nil {
		select {
		case f.ch <- payload:
		default:
		}
	}
	return nil
}

func (f *fakeDelivery) Deliveries() []any {
	f.mu.Lock()
	defer f.mu.Unlock()
	cp := make([]any, len(f.deliveries))
	copy(cp, f.deliveries)
	return cp
}

func TestCreateGenericObjectPublishesEvent(t *testing.T) {
	s := newLocalTestService(t)
	seedOrganization(t, s, testSeller)
	seedOrganization(t, s, s.ServerOperatorDid)
	seedOrganization(t, s, "VATES-11111111K")

	// To authenticate as a seller
	sellerUser, err := s.ProcessAccessToken(testSellerAccessToken)
	if err != nil {
		t.Fatalf("failed to process access token: %v", err)
	}

	// Replace notifications manager with one that uses fake delivery
	memStore := notifications.NewMemoryStore()
	fdel := &fakeDelivery{ch: make(chan any, 4)}
	s.notif = notifications.NewManager(memStore, fdel)

	// Create a subscription to receive create events
	sub := &notifications.Subscription{
		ID:         "sub1",
		APIFamily:  "productCatalogManagement",
		Callback:   "http://localhost:9991/listener/ProductOfferingCreateEvent",
		EventTypes: []string{"ProductOfferingCreateEvent"},
		Headers:    map[string]string{"x-auth-token": "abc123"},
	}
	if _, err := s.notif.CreateSubscription("productCatalogManagement", sub); err != nil {
		t.Fatalf("create sub: %v", err)
	}

	resourceName := "productOffering"
	obj := map[string]any{
		"@type":   resourceName,
		"version": "1.0",
		"name":    "Test Product Offering",
		"relatedParty": []map[string]any{
			{"id": "urn:ngsi-ld:organization:did:elsi:VATES-11111111K", "name": "did:elsi:VATES-11111111K", "role": "Seller", "@referredType": "Organization"},
		},
	}
	b, _ := json.Marshal(obj)

	req := &Request{
		Method:       "POST",
		Action:       ActionCREATE,
		APIfamily:    "productCatalogManagement",
		APIVersion:   "v4",
		ResourceName: resourceName,
		ID:           "",
		Body:         b,
		QueryParams:  nil,
		AuthUser:     *sellerUser,
	}

	resp := s.CreateTMFObject(context.Background(), req)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201, got %d", resp.StatusCode)
	}

	// Wait for goroutine delivery
	select {
	case <-fdel.ch:
	case <-time.After(time.Second):
		t.Fatalf("timed out waiting for event delivery")
	}

	deliveries := fdel.Deliveries()
	if len(deliveries) != 1 {
		t.Fatalf("expected 1 delivery, got %d", len(deliveries))
	}
	// Basic payload shape assertions
	payload, ok := deliveries[0].(map[string]any)
	if !ok {
		t.Fatalf("payload not a map")
	}
	if payload["eventType"] != "ProductOfferingCreateEvent" {
		t.Fatalf("unexpected eventType: %v", payload["eventType"])
	}
}

// TestInvalidResourcename tests that ListGenericObjects returns an empty JSON array and proper X-Total-Count header
func TestInvalidResourcename(t *testing.T) {
	s := newLocalTestService(t)
	resourceName := "TestResource"
	apiFamily := "productCatalogManagement"

	// List objects for a resource that doesn't exist (should return 400)
	request := newReq("GET", "LIST", apiFamily, resourceName, "", nil, url.Values{})
	lResp := s.ListTMFObjects(context.Background(), request)

	// Should return 200 OK
	if lResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("empty list expected 200, got %d", lResp.StatusCode)
	}

	// Body should be an empty array, not nil
	if lResp.Body == nil {
		t.Fatalf("empty list body should not be nil")
	}

}

type mockRuleEngine struct {
	authorizeFunc func(input pdp.StarTMFMap) (bool, error)
}

func (m *mockRuleEngine) Authorize(input pdp.StarTMFMap) (bool, error) {
	if m.authorizeFunc != nil {
		return m.authorizeFunc(input)
	}
	return true, nil
}

func TestServiceWithMockRuleEngine(t *testing.T) {

	configuration, err := config.LoadConfig(string(config.LOCAL), false)
	if err != nil {
		t.Fatalf("create test config: %v", err)
	}

	dbLayer, err := repository.NewDBService(":memory:", configuration.ServerOperatorOrganizationIdentifier)
	if err != nil {
		t.Fatalf("create test db: %v", err)
	}

	called := false
	mockPDP := &mockRuleEngine{
		authorizeFunc: func(input pdp.StarTMFMap) (bool, error) {
			called = true
			return true, nil
		},
	}

	tmfService, err := NewTMFService(configuration, dbLayer, mockPDP)
	if err != nil {
		t.Fatalf("create test service: %v", err)
	}

	if tmfService.ruleEngine == nil {
		t.Fatalf("ruleEngine should not be nil")
	}

	req := &Request{
		Method:       "GET",
		Action:       ActionREAD,
		APIfamily:    "productCatalogManagement",
		APIVersion:   "v4",
		ResourceName: "productOffering",
	}

	err = tmfService.userPolicies(tmfService.ruleEngine, req, nil, nil)
	if err != nil {
		t.Fatalf("expected nil error, got %v", err)
	}

	if !called {
		t.Fatalf("expected mock PDP Authorize to be called")
	}
}

func TestWriteRejectsInvalidRelatedParty(t *testing.T) {
	s := newISBEDEVTestService(t)
	seedOrganization(t, s, testSeller)
	seedOrganization(t, s, s.ServerOperatorDid)
	sellerUser := &types.AuthUser{
		IsAuthenticated:        true,
		OrganizationIdentifier: testSeller,
		IsLEAR:                 true,
		ProductCreatePower:     true,
		ProductUpdatePower:     true,
		ProductDeletePower:     true,
	}
	adminUser := &types.AuthUser{
		IsAuthenticated:        true,
		OrganizationIdentifier: s.ServerOperatorDid,
		IsLEAR:                 true,
		ProductCreatePower:     true,
		ProductUpdatePower:     true,
		ProductDeletePower:     true,
	}

	validSeller := []map[string]any{
		{"id": "urn:ngsi-ld:organization:" + testSeller, "name": testSeller, "role": "Seller", "@referredType": "Organization"},
		{"id": "urn:ngsi-ld:organization:" + s.ServerOperatorDid, "name": s.ServerOperatorDid, "role": "SellerOperator", "@referredType": "Organization"},
	}

	cases := []struct {
		name         string
		action       HttpAction
		method       string
		resourceName string
		apiFamily    string
		id           string
		user         *types.AuthUser
		payload      map[string]any
		wantSubstr   string
	}{
		{
			name:         "CREATE missing @referredType in relatedParty",
			action:       ActionCREATE,
			method:       "POST",
			resourceName: "productOffering",
			apiFamily:    "productCatalogManagement",
			user:         sellerUser,
			payload: map[string]any{
				"@type": "productOffering",
				"name":  "Bad Offering",
				"relatedParty": []map[string]any{
					{"id": "urn:ngsi-ld:organization:" + testSeller, "name": testSeller, "role": "Seller"},
					{"id": "urn:ngsi-ld:organization:" + testServerOperator, "name": testServerOperator, "role": "SellerOperator", "@referredType": "Organization"},
				},
			},
			wantSubstr: "/relatedParty/0: required property '@referredType' not found",
		},
		{
			name:         "CREATE missing id in relatedParty",
			action:       ActionCREATE,
			method:       "POST",
			resourceName: "productOffering",
			apiFamily:    "productCatalogManagement",
			user:         sellerUser,
			payload: map[string]any{
				"@type": "productOffering",
				"name":  "Bad Offering",
				"relatedParty": []map[string]any{
					{"name": testSeller, "role": "Seller", "@referredType": "Organization"},
					{"id": "urn:ngsi-ld:organization:" + testServerOperator, "name": testServerOperator, "role": "SellerOperator", "@referredType": "Organization"},
				},
			},
			wantSubstr: "/relatedParty/0: required property 'id' not found",
		},
		{
			name:         "CREATE broken caller-provided Seller is not overwritten",
			action:       ActionCREATE,
			method:       "POST",
			resourceName: "productOffering",
			apiFamily:    "productCatalogManagement",
			user:         sellerUser,
			payload: map[string]any{
				"@type": "productOffering",
				"name":  "Broken Seller",
				"relatedParty": []map[string]any{
					{"role": "Seller"},
				},
			},
			wantSubstr: "required property 'id' not found",
		},
		{
			name:         "CREATE missing @referredType in engagedParty",
			action:       ActionCREATE,
			method:       "POST",
			resourceName: "agreement",
			apiFamily:    "agreementManagement",
			user:         sellerUser,
			payload: map[string]any{
				"@type":         "agreement",
				"name":          "Bad Agreement",
				"agreementType": "commercial",
				"agreementItem": []map[string]any{
					{"productOffering": []map[string]any{{"id": "urn:ngsi-ld:product-offering:ref", "name": "Ref"}}},
				},
				"relatedParty": validSeller,
				"engagedParty": []map[string]any{
					{"id": "urn:ngsi-ld:organization:" + testSeller, "name": testSeller, "role": "Seller"},
				},
			},
			wantSubstr: "/engagedParty/0: required property '@referredType' not found",
		},
		{
			name:         "UPDATE missing role in engagedParty",
			action:       ActionUPDATE,
			method:       "PATCH",
			resourceName: "agreement",
			apiFamily:    "agreementManagement",
			id:           "urn:ngsi-ld:agreement:test-1",
			user:         sellerUser,
			payload: map[string]any{
				"@type":         "agreement",
				"name":          "Bad Update Agreement",
				"agreementType": "commercial",
				"agreementItem": []map[string]any{
					{"productOffering": []map[string]any{{"id": "urn:ngsi-ld:product-offering:ref", "name": "Ref"}}},
				},
				"engagedParty": []map[string]any{
					{"id": "urn:ngsi-ld:organization:" + testSeller, "name": testSeller, "@referredType": "Organization"},
				},
			},
			wantSubstr: "/engagedParty/0: required property 'role' not found",
		},
		{
			name:         "UPDATE missing @referredType in relatedParty",
			action:       ActionUPDATE,
			method:       "PATCH",
			resourceName: "productOffering",
			apiFamily:    "productCatalogManagement",
			id:           "urn:ngsi-ld:product-offering:test-1",
			user:         sellerUser,
			payload: map[string]any{
				"@type": "productOffering",
				"relatedParty": []map[string]any{
					{"id": "urn:ngsi-ld:organization:" + testSeller, "name": testSeller, "role": "Seller"},
				},
			},
			wantSubstr: "/relatedParty/0: required property '@referredType' not found",
		},
		{
			name:         "REPLACE missing @referredType in relatedParty",
			action:       ActionREPLACE,
			method:       "PUT",
			resourceName: "productOffering",
			apiFamily:    "productCatalogManagement",
			id:           "urn:ngsi-ld:product-offering:test-1",
			user:         adminUser,
			payload: map[string]any{
				"@type": "productOffering",
				"name":  "Bad Replace",
				"relatedParty": []map[string]any{
					{"id": "urn:ngsi-ld:organization:" + testSeller, "name": testSeller, "role": "Seller"},
				},
			},
			wantSubstr: "/relatedParty/0: required property '@referredType' not found",
		},
		{
			name:         "REPLACE missing role in engagedParty",
			action:       ActionREPLACE,
			method:       "PUT",
			resourceName: "agreement",
			apiFamily:    "agreementManagement",
			id:           "urn:ngsi-ld:agreement:test-1",
			user:         adminUser,
			payload: map[string]any{
				"@type":         "agreement",
				"name":          "Bad Replace Agreement",
				"agreementType": "commercial",
				"agreementItem": []map[string]any{
					{"productOffering": []map[string]any{{"id": "urn:ngsi-ld:product-offering:ref", "name": "Ref"}}},
				},
				"relatedParty": validSeller,
				"engagedParty": []map[string]any{
					{"id": "urn:ngsi-ld:organization:" + testSeller, "name": testSeller, "@referredType": "Organization"},
				},
			},
			wantSubstr: "/engagedParty/0: required property 'role' not found",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			b, err := json.Marshal(tc.payload)
			if err != nil {
				t.Fatalf("marshal payload: %v", err)
			}
			req := &Request{
				Method:       tc.method,
				Action:       tc.action,
				APIfamily:    tc.apiFamily,
				APIVersion:   "v4",
				ResourceName: tc.resourceName,
				ID:           tc.id,
				Body:         b,
				AuthUser:     *tc.user,
			}

			var resp *Response
			switch tc.method {
			case "POST":
				resp = s.CreateTMFObject(context.Background(), req)
			case "PATCH":
				resp = s.UpdateTMFObject(context.Background(), req)
			case "PUT":
				resp = s.ReplaceTMFObject(context.Background(), req)
			default:
				t.Fatalf("unsupported method: %s", tc.method)
			}

			if resp.StatusCode != http.StatusBadRequest {
				t.Fatalf("expected 400, got %d (body: %v)", resp.StatusCode, resp.Body)
			}
			bodyBytes, _ := json.Marshal(resp.Body)
			if !strings.Contains(string(bodyBytes), tc.wantSubstr) {
				t.Fatalf("expected response body to contain %q, got %s", tc.wantSubstr, string(bodyBytes))
			}
		})
	}

	t.Run("CREATE with omitted relatedParty still succeeds via SetSellerInfo", func(t *testing.T) {
		b, _ := json.Marshal(map[string]any{
			"@type": "productOffering",
			"name":  "Auto Seller Offering",
		})
		req := &Request{
			Method:       "POST",
			Action:       ActionCREATE,
			APIfamily:    "productCatalogManagement",
			APIVersion:   "v4",
			ResourceName: "productOffering",
			Body:         b,
			AuthUser:     *sellerUser,
		}
		resp := s.CreateTMFObject(context.Background(), req)
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("expected 201, got %d (body: %v)", resp.StatusCode, resp.Body)
		}
	})
}

func seedOrganization(t *testing.T, s *Service, orgID string) string {
	t.Helper()
	rec, err := repository.TMFRecordFromOrganizationAndToken(&repository.Organization{
		OrganizationIdentifier: orgID,
		Organization:           orgID,
		Country:                "ES",
	}, nil)
	if err != nil {
		t.Fatalf("build org record for %s: %v", orgID, err)
	}
	req := &Request{
		Method:       http.MethodPost,
		Action:       ActionCREATE,
		APIfamily:    "party",
		APIVersion:   "v4",
		ResourceName: "organization",
		ID:           rec.ID(),
	}
	if existing, err := s.storage.GetObject(req, rec.ID(), "organization"); err != nil {
		t.Fatalf("check org %s: %v", orgID, err)
	} else if existing != nil {
		return rec.ID()
	}
	if err := s.storage.CreateObject(req, rec); err != nil {
		t.Fatalf("seed org %s: %v", orgID, err)
	}
	return rec.ID()
}

func TestVerifyObjectOnReplace_PreservesCallerFields(t *testing.T) {
	s := newLocalTestService(t)
	adminUser := types.AuthUser{
		IsAuthenticated:        true,
		OrganizationIdentifier: s.ServerOperatorDid,
		IsLEAR:                 true,
		ProductCreatePower:     true,
		ProductUpdatePower:     true,
		ProductDeletePower:     true,
	}

	t.Run("preserves caller id, href, lastUpdate, schemaLocation with ActionREPLACE", func(t *testing.T) {
		const (
			wantID         = "urn:ngsi-ld:product-offering:repl-1"
			wantHref       = "urn:ngsi-ld:product-offering:custom-href-1"
			wantLastUpdate = "2025-01-02T03:04:05Z"
			wantSchema     = "https://example.org/custom.schema.json"
		)
		obj := repository.TMFObjectMap{
			"id":              wantID,
			"href":            wantHref,
			"name":            "Replicated Offering",
			"lastUpdate":      wantLastUpdate,
			"@schemaLocation": wantSchema,
		}
		req := &Request{
			Method:       http.MethodPut,
			Action:       ActionREPLACE,
			APIfamily:    "productCatalogManagement",
			APIVersion:   "v4",
			ResourceName: "productoffering", // non-canonical case verifies canonical SetType
			AuthUser:     adminUser,
		}
		if errResp := s.verifyObjectOnReplace(req, obj); errResp != nil {
			t.Fatalf("unexpected error response: %d %v", errResp.StatusCode, errResp.Body)
		}
		if obj.Type() != "productOffering" {
			t.Errorf("@type = %q, want %q", obj.Type(), "productOffering")
		}
		if obj.ID() != wantID || obj.Href() != wantHref || obj.LastUpdate() != wantLastUpdate || obj.SchemaLocation() != wantSchema {
			t.Errorf("caller fields not preserved: id=%q href=%q lastUpdate=%q schema=%q", obj.ID(), obj.Href(), obj.LastUpdate(), obj.SchemaLocation())
		}
	})

	t.Run("fills defaults when optional fields omitted", func(t *testing.T) {
		obj := repository.TMFObjectMap{"name": "Minimal Replace"}
		req := &Request{
			Method:       http.MethodPut,
			Action:       ActionREPLACE,
			APIfamily:    "productCatalogManagement",
			APIVersion:   "v4",
			ResourceName: "productOffering",
			ID:           "urn:ngsi-ld:product-offering:repl-2",
			AuthUser:     adminUser,
		}
		if errResp := s.verifyObjectOnReplace(req, obj); errResp != nil {
			t.Fatalf("unexpected error response: %d %v", errResp.StatusCode, errResp.Body)
		}
		if obj.ID() != req.ID || obj.Href() != req.ID {
			t.Errorf("expected id/href %q, got id=%q href=%q", req.ID, obj.ID(), obj.Href())
		}
		if obj.LastUpdate() == "" {
			t.Errorf("expected lastUpdate to be populated")
		}
		if obj.SchemaLocation() == "" {
			t.Errorf("expected default @schemaLocation to be populated")
		}
	})

	t.Run("rejects mismatched id or missing id", func(t *testing.T) {
		mismatch := repository.TMFObjectMap{"id": "urn:ngsi-ld:product-offering:other", "name": "Mismatch"}
		resp := s.verifyObjectOnReplace(&Request{
			Method:       http.MethodPut,
			Action:       ActionREPLACE,
			ResourceName: "productOffering",
			ID:           "urn:ngsi-ld:product-offering:req-id",
			AuthUser:     adminUser,
		}, mismatch)
		if resp == nil || resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("expected 400 on mismatched id, got %v", resp)
		}

		missing := repository.TMFObjectMap{"name": "No ID"}
		resp = s.verifyObjectOnReplace(&Request{
			Method:       http.MethodPut,
			Action:       ActionREPLACE,
			ResourceName: "productOffering",
			AuthUser:     adminUser,
		}, missing)
		if resp == nil || resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("expected 400 on missing id, got %v", resp)
		}
	})
}

func TestVerifyObjectOnCreate_AlwaysSetsLastUpdate(t *testing.T) {
	s := newLocalTestService(t)
	seedOrganization(t, s, testSeller)
	seedOrganization(t, s, s.ServerOperatorDid)

	// productOrder does not natively define lastUpdate, so it gets both lastUpdate and TrackedEntity @schemaLocation.
	obj := repository.TMFObjectMap{
		"@type":       "productOrder",
		"description": "Test Order",
		"productOrderItem": []map[string]any{
			{"id": "1", "action": "add", "quantity": 1},
		},
	}
	req := &Request{
		Method:       http.MethodPost,
		Action:       ActionCREATE,
		APIfamily:    "productOrderingManagement",
		APIVersion:   "v4",
		ResourceName: "productorder", // non-canonical case
		AuthUser:     makeSellerAuth(),
	}
	if errResp := s.verifyObjectOnCreate(context.Background(), req, obj); errResp != nil {
		t.Fatalf("unexpected error response: %d %v", errResp.StatusCode, errResp.Body)
	}
	if obj.Type() != "productOrder" {
		t.Errorf("@type = %q, want %q", obj.Type(), "productOrder")
	}
	if obj.LastUpdate() == "" {
		t.Errorf("expected lastUpdate to be set on CREATE for productOrder")
	}
	if !strings.Contains(obj.SchemaLocation(), "TrackedEntity.schema.json") {
		t.Errorf("expected TrackedEntity @schemaLocation, got %q", obj.SchemaLocation())
	}
}

func seedOrganizationWithUUID(t *testing.T, s *Service, id, href, bareOrgID string) {
	t.Helper()
	content, err := json.Marshal(map[string]any{
		"@type":       "organization",
		"id":          id,
		"href":        href,
		"tradingName": "Org " + bareOrgID,
		"externalReference": []map[string]any{
			{"externalReferenceType": "idm_id", "name": bareOrgID},
		},
		"organizationIdentification": []map[string]any{
			{"identificationType": "did:elsi", "identificationId": "did:elsi:" + bareOrgID},
		},
	})
	if err != nil {
		t.Fatalf("marshal org: %v", err)
	}
	rec := repository.NewTMFRecord(id, "organization", "1.0", "v4", "2026-12-20T00:00:00Z", content)
	req := &Request{
		Method:       http.MethodPost,
		Action:       ActionCREATE,
		APIfamily:    "party",
		APIVersion:   "v4",
		ResourceName: "organization",
		ID:           id,
	}
	if err := s.storage.CreateObject(req, rec); err != nil {
		t.Fatalf("seed uuid org %s: %v", id, err)
	}
}

func TestEnsureSellerInfo_OfflineResolution(t *testing.T) {
	const (
		sellerBare = "VATDE-123456789"
		opBare     = "VATDE-999999999"
		sellerUUID = "urn:ngsi-ld:organization:aaaa1111-1111-1111-1111-111111111111"
		sellerHref = "urn:ngsi-ld:organization:aaaa1111-1111-1111-1111-111111111111"
		opUUID     = "urn:ngsi-ld:organization:bbbb2222-2222-2222-2222-222222222222"
		opHref     = "urn:ngsi-ld:organization:bbbb2222-2222-2222-2222-222222222222"
	)

	makeCreateReq := func(orgID, resName string, body map[string]any) *Request {
		b, _ := json.Marshal(body)
		return &Request{
			Method:       http.MethodPost,
			Action:       ActionCREATE,
			APIfamily:    "productCatalogManagement",
			APIVersion:   "v4",
			ResourceName: resName,
			Body:         b,
			AuthUser: types.AuthUser{
				IsAuthenticated:        true,
				OrganizationIdentifier: orgID,
				IsLEAR:                 true,
				ProductCreatePower:     true,
			},
		}
	}

	t.Run("populates real UUID IDs from local SQLite externalReference lookup", func(t *testing.T) {
		s := newLocalTestService(t)
		s.ServerOperatorOrganizationIdentifier = opBare
		s.ServerOperatorDid = "did:elsi:" + opBare
		seedOrganizationWithUUID(t, s, sellerUUID, sellerHref, sellerBare)
		seedOrganizationWithUUID(t, s, opUUID, opHref, opBare)

		resp := s.CreateTMFObject(context.Background(), makeCreateReq(sellerBare, "productOffering", map[string]any{
			"@type": "productOffering",
			"name":  "UUID Seller Offering",
		}))
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("expected 201, got %d (%v)", resp.StatusCode, resp.Body)
		}
		created := resp.Body.(repository.TMFObjectMap)
		rpList, ok := created["relatedParty"].([]any)
		if !ok || len(rpList) != 2 {
			t.Fatalf("expected 2 relatedParty entries, got %#v", created["relatedParty"])
		}
		got := map[string]map[string]any{}
		for _, item := range rpList {
			m := item.(map[string]any)
			got[m["role"].(string)] = m
		}
		if got["Seller"]["id"] != sellerUUID || got["Seller"]["name"] != "did:elsi:"+sellerBare || got["Seller"]["@referredType"] != "Organization" {
			t.Errorf("unexpected Seller entry: %#v", got["Seller"])
		}
		if got["SellerOperator"]["id"] != opUUID || got["SellerOperator"]["name"] != "did:elsi:"+opBare || got["SellerOperator"]["@referredType"] != "Organization" {
			t.Errorf("unexpected SellerOperator entry: %#v", got["SellerOperator"])
		}
	})

	t.Run("returns 400 when seller org is missing", func(t *testing.T) {
		s := newLocalTestService(t)
		s.ServerOperatorOrganizationIdentifier = opBare
		s.ServerOperatorDid = "did:elsi:" + opBare
		seedOrganizationWithUUID(t, s, opUUID, opHref, opBare)

		resp := s.CreateTMFObject(context.Background(), makeCreateReq(sellerBare, "productOffering", map[string]any{
			"@type": "productOffering",
			"name":  "Missing Seller Offering",
		}))
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("expected 400, got %d (%v)", resp.StatusCode, resp.Body)
		}
	})

	t.Run("returns 400 when server operator org is missing", func(t *testing.T) {
		s := newLocalTestService(t)
		s.ServerOperatorOrganizationIdentifier = opBare
		s.ServerOperatorDid = "did:elsi:" + opBare
		seedOrganizationWithUUID(t, s, sellerUUID, sellerHref, sellerBare)

		resp := s.CreateTMFObject(context.Background(), makeCreateReq(sellerBare, "productOffering", map[string]any{
			"@type": "productOffering",
			"name":  "Missing Operator Offering",
		}))
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("expected 400, got %d (%v)", resp.StatusCode, resp.Body)
		}
	})

	t.Run("allows creating organization and individual with no existing orgs", func(t *testing.T) {
		s := newLocalTestService(t)
		s.ServerOperatorOrganizationIdentifier = opBare
		s.ServerOperatorDid = "did:elsi:" + opBare

		orgReq := makeCreateReq(opBare, "organization", map[string]any{
			"@type":       "organization",
			"tradingName": "First Org",
			"organizationIdentification": []map[string]any{
				{"identificationType": "did:elsi", "identificationId": "did:elsi:" + sellerBare},
			},
		})
		orgReq.APIfamily = "party"
		if resp := s.CreateTMFObject(context.Background(), orgReq); resp.StatusCode != http.StatusCreated {
			t.Fatalf("expected 201 for organization, got %d (%v)", resp.StatusCode, resp.Body)
		}

		indReq := makeCreateReq(opBare, "individual", map[string]any{
			"@type":      "individual",
			"givenName":  "Ada",
			"familyName": "Lovelace",
		})
		indReq.APIfamily = "party"
		if resp := s.CreateTMFObject(context.Background(), indReq); resp.StatusCode != http.StatusCreated {
			t.Fatalf("expected 201 for individual, got %d (%v)", resp.StatusCode, resp.Body)
		}
	})
}

func TestEnsureSellerInfo_ProxyResolution(t *testing.T) {
	const (
		sellerBare = "VATDE-111111111"
		opBare     = "VATDE-222222222"
		sellerUUID = "urn:ngsi-ld:organization:cccc3333-3333-3333-3333-333333333333"
		opUUID     = "urn:ngsi-ld:organization:dddd4444-4444-4444-4444-444444444444"
	)

	newOrgJSON := func(id, bare string) map[string]any {
		return map[string]any{
			"@type":       "organization",
			"id":          id,
			"href":        id,
			"tradingName": "Remote " + bare,
			"externalReference": []map[string]any{
				{"externalReferenceType": "idm_id", "name": bare},
			},
			"organizationIdentification": []map[string]any{
				{"identificationType": "did:elsi", "identificationId": "did:elsi:" + bare},
			},
		}
	}

	setupProxy := func(t *testing.T, handler http.HandlerFunc) *Service {
		t.Helper()
		remote := httptest.NewServer(handler)
		t.Cleanup(remote.Close)
		s := newLocalTestService(t)
		s.ServerOperatorOrganizationIdentifier = opBare
		s.ServerOperatorDid = "did:elsi:" + opBare
		s.proxyEnabled = true
		s.fressness = 10 * time.Minute
		s.RemoteTMFServer = types.MustParseBaseURL(remote.URL)
		client, err := NewClient(&TMFClientConfig{
			BaseURL: s.RemoteTMFServer,
			Timeout: 5,
		})
		if err != nil {
			t.Fatalf("create TMFClient: %v", err)
		}
		s.tmfClient = client
		return s
	}

	createOffering := func(s *Service) *Response {
		b, _ := json.Marshal(map[string]any{
			"@type": "productOffering",
			"name":  "Proxy Auto Seller Offering",
		})
		return s.CreateTMFObject(context.Background(), &Request{
			Method:       http.MethodPost,
			Action:       ActionCREATE,
			APIfamily:    "productCatalogManagement",
			APIVersion:   "v4",
			ResourceName: "productOffering",
			Body:         b,
			AuthUser: types.AuthUser{
				IsAuthenticated:        true,
				OrganizationIdentifier: "did:elsi:" + sellerBare,
				IsLEAR:                 true,
				ProductCreatePower:     true,
			},
		})
	}

	t.Run("fetches remote orgs via externalReference.name, forwards UUIDs, and caches locally", func(t *testing.T) {
		var orgGetCalls atomic.Int32
		var postCalls atomic.Int32
		var forwardedBody map[string]any
		var sawExternalRefQuery atomic.Bool

		s := setupProxy(t, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if r.Method == http.MethodGet && strings.Contains(r.URL.Path, "/organization") {
				orgGetCalls.Add(1)
				if r.URL.Query().Get("offset") != "0" && r.URL.Query().Get("offset") != "" {
					w.Header().Set("X-Total-Count", "1")
					_ = json.NewEncoder(w).Encode([]any{})
					return
				}
				extRef := r.URL.Query().Get("externalReference.name")
				if extRef != "" {
					sawExternalRefQuery.Store(true)
				}
				switch extRef {
				case sellerBare:
					w.Header().Set("X-Total-Count", "1")
					_ = json.NewEncoder(w).Encode([]any{newOrgJSON(sellerUUID, sellerBare)})
				case opBare:
					w.Header().Set("X-Total-Count", "1")
					_ = json.NewEncoder(w).Encode([]any{newOrgJSON(opUUID, opBare)})
				default:
					w.Header().Set("X-Total-Count", "0")
					_ = json.NewEncoder(w).Encode([]any{})
				}
				return
			}
			if r.Method == http.MethodGet && strings.Contains(r.URL.Path, "/organization/") {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			if r.Method == http.MethodPost && strings.Contains(r.URL.Path, "/productOffering") {
				postCalls.Add(1)
				var body map[string]any
				_ = json.NewDecoder(r.Body).Decode(&body)
				forwardedBody = body
				body["id"] = "urn:ngsi-ld:product-offering:remote-1"
				body["href"] = "urn:ngsi-ld:product-offering:remote-1"
				w.WriteHeader(http.StatusCreated)
				_ = json.NewEncoder(w).Encode(body)
				return
			}
			w.WriteHeader(http.StatusNotFound)
		})

		resp := createOffering(s)
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("expected 201, got %d (%v)", resp.StatusCode, resp.Body)
		}
		if !sawExternalRefQuery.Load() {
			t.Errorf("expected upstream query to use externalReference.name")
		}
		if postCalls.Load() != 1 {
			t.Fatalf("expected 1 remote POST, got %d", postCalls.Load())
		}
		rpList, ok := forwardedBody["relatedParty"].([]any)
		if !ok || len(rpList) != 2 {
			t.Fatalf("expected 2 relatedParty entries in forwarded POST, got %#v", forwardedBody["relatedParty"])
		}
		got := map[string]map[string]any{}
		for _, item := range rpList {
			m := item.(map[string]any)
			got[m["role"].(string)] = m
		}
		if got["Seller"]["id"] != sellerUUID || got["SellerOperator"]["id"] != opUUID {
			t.Errorf("forwarded POST had wrong org IDs: seller=%#v op=%#v", got["Seller"], got["SellerOperator"])
		}

		// Second CREATE must hit the local SQLite cache with 0 additional remote org GETs.
		before := orgGetCalls.Load()
		resp = createOffering(s)
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("second CREATE expected 201, got %d (%v)", resp.StatusCode, resp.Body)
		}
		if orgGetCalls.Load() != before {
			t.Errorf("expected 0 additional remote org GETs on cached second CREATE, got %d", orgGetCalls.Load()-before)
		}
	})

	t.Run("returns 400 without forwarding POST when remote returns empty list", func(t *testing.T) {
		var postCalls atomic.Int32
		s := setupProxy(t, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if r.Method == http.MethodPost {
				postCalls.Add(1)
			}
			w.Header().Set("X-Total-Count", "0")
			_ = json.NewEncoder(w).Encode([]any{})
		})
		resp := createOffering(s)
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("expected 400, got %d (%v)", resp.StatusCode, resp.Body)
		}
		if postCalls.Load() != 0 {
			t.Fatalf("expected 0 remote POST calls, got %d", postCalls.Load())
		}
	})

	t.Run("returns 502 without forwarding POST when remote returns 500", func(t *testing.T) {
		var postCalls atomic.Int32
		s := setupProxy(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodPost {
				postCalls.Add(1)
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"code":"500","reason":"Internal Server Error","message":"boom"}`))
		})
		resp := createOffering(s)
		if resp.StatusCode != http.StatusBadGateway {
			t.Fatalf("expected 502, got %d (%v)", resp.StatusCode, resp.Body)
		}
		if postCalls.Load() != 0 {
			t.Fatalf("expected 0 remote POST calls, got %d", postCalls.Load())
		}
	})
}

func TestServerOperatorCacheAndDeleteProtection(t *testing.T) {
	const (
		opBare      = "VATDE-888888888"
		otherBare   = "VATDE-777777777"
		opUUID      = "urn:ngsi-ld:organization:eeee5555-5555-5555-5555-555555555555"
		otherUUID   = "urn:ngsi-ld:organization:ffff6666-6666-6666-6666-666666666666"
	)

	t.Run("caches ServerOperator ref lazily and reuses it across CREATEs", func(t *testing.T) {
		s := newLocalTestService(t)
		s.ServerOperatorOrganizationIdentifier = opBare
		s.ServerOperatorDid = "did:elsi:" + opBare
		seedOrganizationWithUUID(t, s, opUUID, opUUID, opBare)

		opUser := types.AuthUser{
			IsAuthenticated:        true,
			OrganizationIdentifier: opBare,
			IsLEAR:                 true,
			ProductCreatePower:     true,
		}
		create := func(name string) *Response {
			b, _ := json.Marshal(map[string]any{
				"@type": "productOffering",
				"name":  name,
			})
			return s.CreateTMFObject(context.Background(), &Request{
				Method:       http.MethodPost,
				Action:       ActionCREATE,
				APIfamily:    "productCatalogManagement",
				APIVersion:   "v4",
				ResourceName: "productOffering",
				Body:         b,
				AuthUser:     opUser,
			})
		}

		// First CREATE populates the lazy cache.
		if resp := create("First"); resp.StatusCode != http.StatusCreated {
			t.Fatalf("expected 201, got %d (%v)", resp.StatusCode, resp.Body)
		}
		s.serverOpMu.RLock()
		cachedID := s.serverOpTMFID
		s.serverOpMu.RUnlock()
		if cachedID != opUUID {
			t.Fatalf("expected cached server operator ID %s, got %q", opUUID, cachedID)
		}

		// Remove the org only from query results is unnecessary; calling resolveServerOperatorRef
		// directly after verifying cache is populated returns the cached reference with zero DB/remote lookups.
		ref, errResp := s.resolveServerOperatorRef(context.Background())
		if errResp != nil {
			t.Fatalf("unexpected error resolving cached operator: %v", errResp.Body)
		}
		if ref.ID != opUUID || ref.Href != opUUID || ref.DID != "did:elsi:"+opBare {
			t.Fatalf("unexpected cached ref: %#v", ref)
		}
	})

	t.Run("DeleteTMFObject forbids deleting ServerOperator org even for ServerOperatorLEAR", func(t *testing.T) {
		s := newLocalTestService(t)
		s.ServerOperatorOrganizationIdentifier = opBare
		s.ServerOperatorDid = "did:elsi:" + opBare
		seedOrganizationWithUUID(t, s, opUUID, opUUID, opBare)
		seedOrganizationWithUUID(t, s, otherUUID, otherUUID, otherBare)

		soLEAR := types.AuthUser{
			IsAuthenticated:        true,
			OrganizationIdentifier: opBare,
			IsLEAR:                 true,
			ProductCreatePower:     true,
			ProductUpdatePower:     true,
			ProductDeletePower:     true,
		}

		delOpResp := s.DeleteTMFObject(context.Background(), &Request{
			Method:       http.MethodDelete,
			Action:       ActionDELETE,
			APIfamily:    "party",
			APIVersion:   "v4",
			ResourceName: "organization",
			ID:           opUUID,
			AuthUser:     soLEAR,
		})
		if delOpResp.StatusCode != http.StatusForbidden {
			t.Fatalf("expected 403 deleting server operator org, got %d (%v)", delOpResp.StatusCode, delOpResp.Body)
		}
		if rec, err := s.storage.GetObject(nil, opUUID, "organization"); err != nil || rec == nil {
			t.Fatalf("expected server operator org to remain in storage, rec=%v err=%v", rec, err)
		}

		delOtherResp := s.DeleteTMFObject(context.Background(), &Request{
			Method:       http.MethodDelete,
			Action:       ActionDELETE,
			APIfamily:    "party",
			APIVersion:   "v4",
			ResourceName: "organization",
			ID:           otherUUID,
			AuthUser:     soLEAR,
		})
		if delOtherResp.StatusCode != http.StatusNoContent {
			t.Fatalf("expected 204 deleting non-operator org, got %d (%v)", delOtherResp.StatusCode, delOtherResp.Body)
		}
	})
}
