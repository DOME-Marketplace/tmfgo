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
