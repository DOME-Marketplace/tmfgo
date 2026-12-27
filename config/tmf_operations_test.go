package config

import "testing"

func TestResource_MatchName(t *testing.T) {
	res := ResourceDefinition(ProductOffering)
	if res == nil {
		t.Fatalf("resource %q not found", ProductOffering)
	}

	tests := []struct {
		name   string
		res    *Resource
		actual string
		want   NameMatch
	}{
		{"exact match", res, "productOffering", NameExact},
		{"wrong case", res, "ProductOffering", NameWrongCase},
		{"empty actual", res, "", NameEmpty},
		{"mismatch", res, "category", NameMismatch},
		{"nil receiver", nil, "productOffering", NameMismatch},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.res.MatchName(tc.actual); got != tc.want {
				t.Errorf("MatchName(%q) = %v, want %v", tc.actual, got, tc.want)
			}
		})
	}
}

func TestResourceDefinition_CaseInsensitiveForLowercaseName(t *testing.T) {
	got := ResourceDefinition("ORGANIZATION")
	if got == nil {
		t.Fatalf("expected ResourceDefinition(\"ORGANIZATION\") to resolve, got nil")
	}
	if got.Name != Organization {
		t.Errorf("ResourceDefinition(\"ORGANIZATION\").Name = %q, want %q", got.Name, Organization)
	}
}

func TestResourceFromURN(t *testing.T) {
	tests := []struct {
		name    string
		urn     string
		want    string
		wantErr bool
	}{
		{"productOffering", "urn:ngsi-ld:product-offering:123", ProductOffering, false},
		{"organization with did:elsi", "urn:ngsi-ld:organization:did:elsi:VATES-123", Organization, false},
		{"productOfferingPrice", "urn:ngsi-ld:product-offering-price:abc", ProductOfferingPrice, false},
		{"missing prefix", "product-offering:123", "", true},
		{"contains whitespace", "urn:ngsi-ld:product-offering:12 3", "", true},
		{"missing unique part", "urn:ngsi-ld:product-offering:", "", true},
		{"missing colon after type", "urn:ngsi-ld:product-offering", "", true},
		{"empty type", "urn:ngsi-ld::123", "", true},
		{"unknown resource type", "urn:ngsi-ld:nonexistent-resource:123", "", true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ResourceFromURN(tc.urn)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("ResourceFromURN(%q) expected error, got %+v", tc.urn, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("ResourceFromURN(%q) unexpected error: %v", tc.urn, err)
			}
			if got == nil || got.Name != tc.want {
				t.Errorf("ResourceFromURN(%q) = %+v, want %q", tc.urn, got, tc.want)
			}
		})
	}
}

func TestResource_SafeWithoutCreateAction(t *testing.T) {
	// Nil receiver must not panic.
	var nilRes *Resource
	if nilRes.RequiredFields() != nil {
		t.Errorf("nil Resource.RequiredFields() should be nil")
	}
	if nilRes.HasField("id") {
		t.Errorf("nil Resource.HasField() should be false")
	}
	if nilRes.ActionDefinition("CREATE") != nil {
		t.Errorf("nil Resource.ActionDefinition() should be nil")
	}

	// Every configured resource (including customerBill, which only defines UPDATE) must be safe.
	for name, res := range TMFResources() {
		_ = res.RequiredFields()
		_ = res.HasField("id")
		_ = res.ActionDefinition("CREATE")
		_ = res.ActionDefinition("UPDATE")
		if name == "customerBill" && res.ActionDefinition("CREATE") == nil && res.ActionDefinition("UPDATE") != nil {
			if len(res.fields) == 0 && len(res.ActionDefinition("UPDATE").Fields) > 0 {
				t.Errorf("expected customerBill.fields populated from UPDATE action")
			}
		}
	}
}
