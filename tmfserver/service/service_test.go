package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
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
				"@type": "agreement",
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
			action:       ActionCREATE,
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
			action:       ActionCREATE,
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
		ID:           rec.ID,
	}
	if existing, err := s.storage.GetObject(req, rec.ID, "organization"); err != nil {
		t.Fatalf("check org %s: %v", orgID, err)
	} else if existing != nil {
		return rec.ID
	}
	if err := s.storage.CreateObject(req, rec); err != nil {
		t.Fatalf("seed org %s: %v", orgID, err)
	}
	return rec.ID
}
