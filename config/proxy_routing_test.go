package config

import (
	"fmt"
	"testing"

	"github.com/DOME-Marketplace/tmfgo/types"
)

func TestUpstreamURL(t *testing.T) {
	tests := []struct {
		name      string
		apiFamily string
		wantURL   string
		wantErr   bool
	}{
		{
			name:      "accountManagement",
			apiFamily: "accountManagement",
			wantURL:   "http://tm-forum-api-account.marketplace.svc.cluster.local:8080/tmf-api/accountManagement/v4",
		},
		{
			name:      "agreementManagement",
			apiFamily: "agreementManagement",
			wantURL:   "http://tm-forum-api-agreement.marketplace.svc.cluster.local:8080/tmf-api/agreementManagement/v4",
		},
		{
			name:      "customerBillManagement",
			apiFamily: "customerBillManagement",
			wantURL:   "http://tm-forum-api-customer-bill-management.marketplace.svc.cluster.local:8080/tmf-api/customerBillManagement/v4",
		},
		{
			name:      "customerManagement",
			apiFamily: "customerManagement",
			wantURL:   "http://tm-forum-api-customer-management.marketplace.svc.cluster.local:8080/tmf-api/customerManagement/v4",
		},
		{
			name:      "documentManagement",
			apiFamily: "documentManagement",
			wantURL:   "http://tm-forum-api-document-management.marketplace.svc.cluster.local:8080/tmf-api/documentManagement/v4",
		},
		{
			name:      "party",
			apiFamily: "party",
			wantURL:   "http://tm-forum-api-party-catalog.marketplace.svc.cluster.local:8080/tmf-api/party/v4",
		},
		{
			name:      "partyRoleManagement",
			apiFamily: "partyRoleManagement",
			wantURL:   "http://tm-forum-api-party-role.marketplace.svc.cluster.local:8080/tmf-api/partyRoleManagement/v4",
		},
		{
			name:      "productCatalogManagement",
			apiFamily: "productCatalogManagement",
			wantURL:   "http://tm-forum-api-product-catalog.marketplace.svc.cluster.local:8080/tmf-api/productCatalogManagement/v4",
		},
		{
			name:      "productInventory",
			apiFamily: "productInventory",
			wantURL:   "http://tm-forum-api-product-inventory.marketplace.svc.cluster.local:8080/tmf-api/productInventory/v4",
		},
		{
			name:      "productOrderingManagement",
			apiFamily: "productOrderingManagement",
			wantURL:   "http://tm-forum-api-product-ordering-management.marketplace.svc.cluster.local:8080/tmf-api/productOrderingManagement/v4",
		},
		{
			name:      "quoteManagement",
			apiFamily: "quoteManagement",
			wantURL:   "http://tm-forum-api-quote.marketplace.svc.cluster.local:8080/tmf-api/quoteManagement/v4",
		},
		{
			name:      "resourceCatalog",
			apiFamily: "resourceCatalog",
			wantURL:   "http://tm-forum-api-resource-catalog.svc.cluster.local:8080/tmf-api/resourceCatalog/v4",
		},
		{
			name:      "resourceFunctionActivation",
			apiFamily: "resourceFunctionActivation",
			wantURL:   "http://tm-forum-api-resource-function-activation.svc.cluster.local:8080/tmf-api/resourceFunctionActivation/v4",
		},
		{
			name:      "resourceInventoryManagement",
			apiFamily: "resourceInventoryManagement",
			wantURL:   "http://tm-forum-api-resource-inventory.svc.cluster.local:8080/tmf-api/resourceInventoryManagement/v4",
		},
		{
			name:      "serviceCatalogManagement",
			apiFamily: "serviceCatalogManagement",
			wantURL:   "http://tm-forum-api-service-catalog.svc.cluster.local:8080/tmf-api/serviceCatalogManagement/v4",
		},
		{
			name:      "serviceInventory",
			apiFamily: "serviceInventory",
			wantURL:   "http://tm-forum-api-service-inventory.svc.cluster.local:8080/tmf-api/serviceInventory/v4",
		},
		{
			name:      "usageManagement",
			apiFamily: "usageManagement",
			wantURL:   "http://tm-forum-api-usage-management.svc.cluster.local:8080/tmf-api/usageManagement/v4",
		},
		{
			name:      "unknown resource returns error",
			apiFamily: "nonExistentResource",
			wantURL:   "",
			wantErr:   true,
		},
		{
			name:      "empty resource name returns error",
			apiFamily: "",
			wantURL:   "",
			wantErr:   true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotURL, err := InternalUpstreamURL(tt.apiFamily)

			if (err != nil) != tt.wantErr {
				t.Errorf("InternalUpstreamURL(%q) error = %v, wantErr %v", tt.apiFamily, err, tt.wantErr)
				return
			}

			if gotURL.String() != tt.wantURL {
				t.Errorf("InternalUpstreamURL(%q) = %q, want %q", tt.apiFamily, gotURL, tt.wantURL)
			}
		})
	}
}

func TestUpstreamURL_URLFormat(t *testing.T) {
	url, err := InternalUpstreamURL("productCatalogManagement")
	if err != nil {
		t.Fatalf("InternalUpstreamURL(\"productCatalogManagement\") unexpected error: %v", err)
	}

	// Verify the URL follows the expected http://host:port/path pattern
	want := fmt.Sprintf("http://%s:%d%s", "tm-forum-api-product-catalog.marketplace.svc.cluster.local", 8080, "/tmf-api/productCatalogManagement/v4")
	if url.String() != want {
		t.Errorf("URL format mismatch: got %q, want %q", url, want)
	}
}

func TestUpstreamURL_BaseURL(t *testing.T) {
	t.Run("internal mode", func(t *testing.T) {
		got, err := UpstreamURL(true, "productOffering", "productCatalogManagement", types.BaseURL{})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		const want = "http://tm-forum-api-product-catalog.marketplace.svc.cluster.local:8080/tmf-api/productCatalogManagement/v4/productOffering"
		if got.String() != want {
			t.Errorf("got %q, want %q", got, want)
		}
	})

	t.Run("external mode", func(t *testing.T) {
		base := types.MustParseBaseURL("https://tmf.example.org/")
		got, err := UpstreamURL(false, "productOffering", "productCatalogManagement", base)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		const want = "https://tmf.example.org/tmf-api/productCatalogManagement/v4/productOffering"
		if got.String() != want {
			t.Errorf("got %q, want %q", got, want)
		}
	})

	t.Run("external mode zero baseURL returns error", func(t *testing.T) {
		if _, err := UpstreamURL(false, "productOffering", "productCatalogManagement", types.BaseURL{}); err == nil {
			t.Fatalf("expected error for zero BaseURL in external mode")
		}
	})

	t.Run("unknown resource returns error", func(t *testing.T) {
		base := types.MustParseBaseURL("https://tmf.example.org")
		if _, err := UpstreamURL(false, "nonExistentResource", "productCatalogManagement", base); err == nil {
			t.Fatalf("expected error for unknown resource")
		}
	})

	t.Run("unknown apiFamily in internal mode returns error", func(t *testing.T) {
		if _, err := UpstreamURL(true, "productOffering", "unknownFamily", types.BaseURL{}); err == nil {
			t.Fatalf("expected error for unknown API family")
		}
	})
}
