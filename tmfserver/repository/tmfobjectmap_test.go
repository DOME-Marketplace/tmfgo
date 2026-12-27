package repository

import (
	"strings"
	"testing"

	"github.com/DOME-Marketplace/tmfgo/config"
)

func TestValidateRelatedPartyEntries(t *testing.T) {
	t.Run("absent relatedParty and engagedParty passes", func(t *testing.T) {
		obj := TMFObjectMap{"@type": "productOffering", "name": "No Parties"}
		if err := obj.ValidateRelatedPartyEntries("v4"); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if err := obj.ValidateRelatedPartyEntries("v5"); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("valid v4 []any passes", func(t *testing.T) {
		obj := TMFObjectMap{
			"relatedParty": []any{
				map[string]any{
					"id":            "urn:ngsi-ld:organization:did:elsi:VATES-1",
					"name":          "did:elsi:VATES-1",
					"role":          "Seller",
					"@referredType": "Organization",
				},
			},
			"engagedParty": []any{
				map[string]any{
					"id":            "urn:ngsi-ld:organization:did:elsi:VATES-2",
					"name":          "did:elsi:VATES-2",
					"role":          "Buyer",
					"@referredType": "Organization",
				},
			},
		}
		if err := obj.ValidateRelatedPartyEntries("v4"); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("valid v4 []map[string]any passes", func(t *testing.T) {
		obj := TMFObjectMap{
			"relatedParty": []map[string]any{
				{
					"id":            "urn:ngsi-ld:organization:did:elsi:VATES-1",
					"name":          "did:elsi:VATES-1",
					"role":          "Seller",
					"@referredType": "Organization",
				},
			},
		}
		if err := obj.ValidateRelatedPartyEntries(""); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("v4 missing single and multiple properties", func(t *testing.T) {
		obj := TMFObjectMap{
			"relatedParty": []any{
				map[string]any{"name": "n", "role": "Seller", "@referredType": "Organization"},
				map[string]any{"id": "i", "role": "Seller", "@referredType": "Organization"},
				map[string]any{"id": "i", "name": "n", "@referredType": "Organization"},
				map[string]any{"id": "i", "name": "n", "role": "Seller"},
				map[string]any{"role": "Seller"},
			},
		}
		err := obj.ValidateRelatedPartyEntries("v4")
		if err == nil {
			t.Fatal("expected error, got nil")
		}
		msg := err.Error()
		wants := []string{
			"/relatedParty/0: required property 'id' not found",
			"/relatedParty/1: required property 'name' not found",
			"/relatedParty/2: required property 'role' not found",
			"/relatedParty/3: required property '@referredType' not found",
			"/relatedParty/4: required property 'id' not found",
			"/relatedParty/4: required property 'name' not found",
			"/relatedParty/4: required property '@referredType' not found",
		}
		for _, w := range wants {
			if !strings.Contains(msg, w) {
				t.Errorf("expected error to contain %q, got %s", w, msg)
			}
		}
	})

	t.Run("v4 rejects blank strings and non-string values", func(t *testing.T) {
		obj := TMFObjectMap{
			"engagedParty": []any{
				map[string]any{
					"id":            "   ",
					"name":          123,
					"role":          "",
					"@referredType": true,
				},
			},
		}
		err := obj.ValidateRelatedPartyEntries("v4")
		if err == nil {
			t.Fatal("expected error, got nil")
		}
		msg := err.Error()
		for _, prop := range []string{"id", "name", "role", "@referredType"} {
			want := "/engagedParty/0: required property '" + prop + "' not found"
			if !strings.Contains(msg, want) {
				t.Errorf("expected error to contain %q, got %s", want, msg)
			}
		}
	})

	t.Run("rejects non-array fields and non-object elements", func(t *testing.T) {
		cases := []struct {
			name string
			obj  TMFObjectMap
			want string
		}{
			{"relatedParty nil", TMFObjectMap{"relatedParty": nil}, "/relatedParty: must be an array"},
			{"engagedParty string", TMFObjectMap{"engagedParty": "bad"}, "/engagedParty: must be an array"},
			{"relatedParty object", TMFObjectMap{"relatedParty": map[string]any{}}, "/relatedParty: must be an array"},
			{"element string", TMFObjectMap{"relatedParty": []any{"bad"}}, "/relatedParty/0: must be an object"},
			{"element nil", TMFObjectMap{"engagedParty": []any{nil}}, "/engagedParty/0: must be an object"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				err := tc.obj.ValidateRelatedPartyEntries("v4")
				if err == nil || !strings.Contains(err.Error(), tc.want) {
					t.Fatalf("expected error containing %q, got %v", tc.want, err)
				}
			})
		}
	})

	t.Run("v5 valid and invalid partyOrPartyRole", func(t *testing.T) {
		valid := TMFObjectMap{
			"relatedParty": []any{
				map[string]any{
					"role": "Seller",
					"partyOrPartyRole": map[string]any{
						"id":            "urn:ngsi-ld:organization:did:elsi:VATES-1",
						"name":          "did:elsi:VATES-1",
						"@referredType": "Organization",
					},
				},
			},
		}
		if err := valid.ValidateRelatedPartyEntries("v5"); err != nil {
			t.Fatalf("unexpected error for valid v5: %v", err)
		}

		invalid := TMFObjectMap{
			"relatedParty": []any{
				map[string]any{},
				map[string]any{
					"role": "Seller",
					"partyOrPartyRole": map[string]any{
						"id":   "urn:ngsi-ld:organization:did:elsi:VATES-1",
						"name": "did:elsi:VATES-1",
					},
				},
				map[string]any{
					"role":             "Buyer",
					"partyOrPartyRole": "not-an-object",
				},
			},
		}
		err := invalid.ValidateRelatedPartyEntries("V5")
		if err == nil {
			t.Fatal("expected error for invalid v5, got nil")
		}
		msg := err.Error()
		wants := []string{
			"/relatedParty/0: required property 'role' not found",
			"/relatedParty/0: required property 'partyOrPartyRole' not found",
			"/relatedParty/1/partyOrPartyRole: required property '@referredType' not found",
			"/relatedParty/2/partyOrPartyRole: must be an object",
		}
		for _, w := range wants {
			if !strings.Contains(msg, w) {
				t.Errorf("expected error to contain %q, got %s", w, msg)
			}
		}
	})
}

func TestSetDefaultSchemaLocation(t *testing.T) {
	cases := []struct {
		name     string
		resource string
		want     string
	}{
		{"agreement lacks both", "agreement", schemaBothLastUpdateAndRelatedParty},
		{"productOrder lacks lastUpdate", "productOrder", schemaLastUpdate},
		{"productOffering lacks relatedParty", "productOffering", schemaRelatedParty},
		{"productSpecification has both", "productSpecification", ""},
		{"nil resource is no-op", "", ""},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var res *config.Resource
			if tc.resource != "" {
				res = config.ResourceDefinition(tc.resource)
				if res == nil {
					t.Fatalf("resource %q not found in config", tc.resource)
				}
			}
			obj := TMFObjectMap{}
			obj.SetDefaultSchemaLocation(res)
			if got := obj.SchemaLocation(); got != tc.want {
				t.Errorf("SetDefaultSchemaLocation(%q) = %q, want %q", tc.resource, got, tc.want)
			}
		})
	}
}

func TestValidateRequiredFields_TypeMatching(t *testing.T) {
	t.Run("exact canonical match produces no warning or error", func(t *testing.T) {
		obj := TMFObjectMap{"@type": "organization", "id": "urn:ngsi-ld:organization:org-1", "href": "urn:ngsi-ld:organization:org-1", "tradingName": "Acme"}
		var res ValidationResult
		obj.validateRequiredFields("organization", &res)
		if len(res.Errors) != 0 || len(res.WarningsFixed) != 0 {
			t.Errorf("unexpected errors=%v warningsFixed=%v", res.Errors, res.WarningsFixed)
		}
		if obj.Type() != "organization" {
			t.Errorf("obj.Type() = %q, want %q", obj.Type(), "organization")
		}
	})

	t.Run("wrong case records MISSING_INVALID_VALUE error without mutating", func(t *testing.T) {
		obj := TMFObjectMap{"@type": "ProductOffering", "id": "urn:ngsi-ld:product-offering:po-1", "href": "urn:ngsi-ld:product-offering:po-1", "name": "Offer"}
		var res ValidationResult
		obj.validateRequiredFields("PRODUCTOFFERING", &res)
		if len(res.WarningsFixed) != 0 {
			t.Errorf("unexpected warningsFixed: %+v", res.WarningsFixed)
		}
		if len(res.Errors) != 1 || res.Errors[0].Field != "@type" || res.Errors[0].Code != "MISSING_INVALID_VALUE" {
			t.Errorf("expected MISSING_INVALID_VALUE error on @type, got %+v", res.Errors)
		}
		if obj.Type() != "ProductOffering" {
			t.Errorf("obj.Type() should not be mutated, got %q", obj.Type())
		}
	})

	t.Run("empty @type records MISSING_INVALID_VALUE error without mutating", func(t *testing.T) {
		obj := TMFObjectMap{"id": "urn:ngsi-ld:product-offering:po-1", "href": "urn:ngsi-ld:product-offering:po-1", "name": "Offer"}
		var res ValidationResult
		obj.validateRequiredFields("PRODUCTOFFERING", &res)
		if len(res.WarningsFixed) != 0 {
			t.Errorf("unexpected warningsFixed: %+v", res.WarningsFixed)
		}
		if len(res.Errors) != 1 || res.Errors[0].Field != "@type" || res.Errors[0].Code != "MISSING_INVALID_VALUE" {
			t.Errorf("expected MISSING_INVALID_VALUE error on @type, got %+v", res.Errors)
		}
		if obj.Type() != "" {
			t.Errorf("obj.Type() should not be mutated, got %q", obj.Type())
		}
	})

	t.Run("mismatched @type records MISSING_INVALID_VALUE error", func(t *testing.T) {
		obj := TMFObjectMap{"@type": "category", "id": "urn:ngsi-ld:organization:org-1", "href": "urn:ngsi-ld:organization:org-1", "tradingName": "Acme"}
		var res ValidationResult
		obj.validateRequiredFields("organization", &res)
		if len(res.Errors) != 1 || res.Errors[0].Field != "@type" || res.Errors[0].Code != "MISSING_INVALID_VALUE" {
			t.Errorf("expected MISSING_INVALID_VALUE error, got %+v", res.Errors)
		}
		if obj.Type() != "category" {
			t.Errorf("mismatched obj.Type() should not be overwritten, got %q", obj.Type())
		}
	})

	t.Run("non-URN id records MISSING_INVALID_VALUE error on id", func(t *testing.T) {
		obj := TMFObjectMap{"@type": "organization", "id": "org-1", "href": "org-1", "tradingName": "Acme"}
		var res ValidationResult
		obj.validateRequiredFields("organization", &res)
		if len(res.Errors) != 1 || res.Errors[0].Field != "id" || res.Errors[0].Code != "MISSING_INVALID_VALUE" {
			t.Errorf("expected MISSING_INVALID_VALUE error on id, got %+v", res.Errors)
		}
	})

	t.Run("mismatched URN resource type records MISSING_INVALID_VALUE error on id", func(t *testing.T) {
		obj := TMFObjectMap{"@type": "organization", "id": "urn:ngsi-ld:category:1", "href": "urn:ngsi-ld:category:1", "tradingName": "Acme"}
		var res ValidationResult
		obj.validateRequiredFields("organization", &res)
		if len(res.Errors) != 1 || res.Errors[0].Field != "id" || res.Errors[0].Code != "MISSING_INVALID_VALUE" {
			t.Errorf("expected MISSING_INVALID_VALUE error on id, got %+v", res.Errors)
		}
	})

	t.Run("missing id and href produce MISSING_REQUIRED_FIELD errors", func(t *testing.T) {
		obj := TMFObjectMap{"@type": "organization", "tradingName": "Acme"}
		var res ValidationResult
		obj.validateRequiredFields("organization", &res)
		if len(res.Errors) != 2 {
			t.Fatalf("expected 2 errors for missing id and href, got %+v", res.Errors)
		}
		if res.Errors[0].Field != "id" || res.Errors[1].Field != "href" {
			t.Errorf("expected missing id and href errors, got %+v", res.Errors)
		}
	})
}

func TestNormalizeTypeFromID(t *testing.T) {
	t.Run("derives canonical type when empty", func(t *testing.T) {
		obj := TMFObjectMap{"id": "urn:ngsi-ld:product-offering:po-1"}
		if err := obj.NormalizeTypeFromID("productOffering"); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if obj.Type() != "productOffering" {
			t.Errorf("obj.Type() = %q, want %q", obj.Type(), "productOffering")
		}
	})

	t.Run("normalizes wrong case silently", func(t *testing.T) {
		obj := TMFObjectMap{"id": "urn:ngsi-ld:organization:org-1", "@type": "Organization"}
		if err := obj.NormalizeTypeFromID(""); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if obj.Type() != "organization" {
			t.Errorf("obj.Type() = %q, want %q", obj.Type(), "organization")
		}
	})

	t.Run("errors on conflicting @type without mutating", func(t *testing.T) {
		obj := TMFObjectMap{"id": "urn:ngsi-ld:organization:org-1", "@type": "category"}
		if err := obj.NormalizeTypeFromID("organization"); err == nil {
			t.Fatalf("expected error for conflicting @type")
		}
		if obj.Type() != "category" {
			t.Errorf("conflicting @type should not be overwritten, got %q", obj.Type())
		}
	})

	t.Run("errors on non-URN id", func(t *testing.T) {
		obj := TMFObjectMap{"id": "org-1"}
		if err := obj.NormalizeTypeFromID("organization"); err == nil {
			t.Fatalf("expected error for non-URN id")
		}
	})

	t.Run("errors when URN mismatches expectedResource", func(t *testing.T) {
		obj := TMFObjectMap{"id": "urn:ngsi-ld:category:cat-1"}
		if err := obj.NormalizeTypeFromID("organization"); err == nil {
			t.Fatalf("expected error for mismatched expectedResource")
		}
	})
}

func TestNewRemoteAndClientTMFObjectMapFromBytes(t *testing.T) {
	t.Run("remote derives @type from id", func(t *testing.T) {
		obj, err := NewRemoteTMFObjectMapFromBytes("productOffering", []byte(`{"id":"urn:ngsi-ld:product-offering:po-1","name":"Offer"}`))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if obj.Type() != "productOffering" {
			t.Errorf("obj.Type() = %q, want %q", obj.Type(), "productOffering")
		}
	})

	t.Run("remote rejects non-URN id", func(t *testing.T) {
		if _, err := NewRemoteTMFObjectMapFromBytes("productOffering", []byte(`{"id":"po-1","name":"Offer"}`)); err == nil {
			t.Fatalf("expected error for non-URN id")
		}
	})

	t.Run("remote rejects mismatched @type", func(t *testing.T) {
		if _, err := NewRemoteTMFObjectMapFromBytes("organization", []byte(`{"id":"urn:ngsi-ld:organization:1","@type":"category"}`)); err == nil {
			t.Fatalf("expected error for mismatched @type")
		}
	})

	t.Run("client normalizes missing and wrong-case @type without id", func(t *testing.T) {
		obj, err := NewClientTMFObjectMapFromBytes("productOffering", []byte(`{"name":"Offer"}`))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if obj.Type() != "productOffering" {
			t.Errorf("obj.Type() = %q, want %q", obj.Type(), "productOffering")
		}

		obj2, err := NewClientTMFObjectMapFromBytes("productOffering", []byte(`{"@type":"ProductOffering","name":"Offer"}`))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if obj2.Type() != "productOffering" {
			t.Errorf("obj2.Type() = %q, want %q", obj2.Type(), "productOffering")
		}
	})

	t.Run("client rejects mismatched @type", func(t *testing.T) {
		if _, err := NewClientTMFObjectMapFromBytes("organization", []byte(`{"@type":"category"}`)); err == nil {
			t.Fatalf("expected error for mismatched @type")
		}
	})
}
