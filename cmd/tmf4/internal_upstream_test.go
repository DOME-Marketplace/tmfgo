package main

import (
	"maps"
	"strings"
	"testing"

	"github.com/DOME-Marketplace/tmfgo/config"
	"github.com/DOME-Marketplace/tmfgo/types"
)

func TestParseConfigMapFile(t *testing.T) {
	got, err := ParseCaddyConfigMapFile("../../config/configmap.yaml", "tmf.dome-marketplace-sbx.org", "v4")
	if err != nil {
		t.Fatalf("ParseCaddyConfigMapFile() unexpected error: %v", err)
	}
	if len(got) == 0 {
		t.Fatalf("ParseCaddyConfigMapFile() returned no entries")
	}

	wantEntries := map[string]string{
		"accountManagement":        "http://tm-forum-api-account.marketplace.svc.cluster.local:8080/tmf-api/accountManagement/v4",
		"productCatalogManagement": "http://tm-forum-api-product-catalog.marketplace.svc.cluster.local:8080/tmf-api/productCatalogManagement/v4",
	}
	for family, wantURL := range wantEntries {
		entry, ok := got[family]
		if !ok {
			t.Errorf("expected entry for %q, got keys %v", family, got)
			continue
		}
		if entry.URL.String() != wantURL {
			t.Errorf("entry %q URL = %q, want %q", family, entry.URL, wantURL)
		}
	}

	for family, entry := range got {
		if !strings.HasPrefix(entry.URL.String(), "http://") {
			t.Errorf("entry %q URL = %q, want http:// prefix", family, entry.URL)
		}
		wantSuffix := "/tmf-api/" + family + "/v4"
		if !strings.HasSuffix(entry.URL.String(), wantSuffix) {
			t.Errorf("entry %q URL = %q, want suffix %q", family, entry.URL, wantSuffix)
		}
	}
}

func TestParseCaddyHostHandlesHostHeaders(t *testing.T) {
	const bodyTemplate = `
    handle /tmf-api/productCatalogManagement* {
        reverse_proxy backend.svc.cluster.local:8080
    }
}
`
	wantMatched := config.UpstreamEntries{
		"productCatalogManagement": {
			URL: types.MustParseBaseURL("http://backend.svc.cluster.local:8080/tmf-api/productCatalogManagement/v4"),
		},
	}

	tests := []struct {
		name       string
		headerLine string
		targetHost string
		want       config.UpstreamEntries
	}{
		{
			name:       "mixed comma without space and comma with space matches first",
			headerLine: "host1,host2, host3 {",
			targetHost: "host1",
			want:       wantMatched,
		},
		{
			name:       "mixed comma without space and comma with space matches middle",
			headerLine: "host1,host2, host3 {",
			targetHost: "host2",
			want:       wantMatched,
		},
		{
			name:       "mixed comma without space and comma with space matches last",
			headerLine: "host1,host2, host3 {",
			targetHost: "host3",
			want:       wantMatched,
		},
		{
			name:       "mixed comma without space and comma with space does not match host4",
			headerLine: "host1,host2, host3 {",
			targetHost: "host4",
			want:       config.UpstreamEntries{},
		},
		{
			name:       "mixed comma without space does not match combined token",
			headerLine: "host1,host2, host3 {",
			targetHost: "host1,host2",
			want:       config.UpstreamEntries{},
		},
		{
			name:       "no whitespace around commas or before brace matches first",
			headerLine: "host1,host2{",
			targetHost: "host1",
			want:       wantMatched,
		},
		{
			name:       "no whitespace around commas or before brace matches second",
			headerLine: "host1,host2{",
			targetHost: "host2",
			want:       wantMatched,
		},
		{
			name:       "spaces on both sides of commas matches first",
			headerLine: "host1 , host2 {",
			targetHost: "host1",
			want:       wantMatched,
		},
		{
			name:       "spaces on both sides of commas matches second",
			headerLine: "host1 , host2 {",
			targetHost: "host2",
			want:       wantMatched,
		},
		{
			name:       "whitespace-only separators matches first",
			headerLine: "host1 host2 {",
			targetHost: "host1",
			want:       wantMatched,
		},
		{
			name:       "whitespace-only separators matches second",
			headerLine: "host1 host2 {",
			targetHost: "host2",
			want:       wantMatched,
		},
		{
			name:       "single host matches",
			headerLine: "host1 {",
			targetHost: "host1",
			want:       wantMatched,
		},
		{
			name:       "single host does not match other host",
			headerLine: "host1 {",
			targetHost: "host2",
			want:       config.UpstreamEntries{},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			caddyfile := tc.headerLine + "\n" + bodyTemplate
			got, err := parseCaddyHostHandles(caddyfile, tc.targetHost, "v4")
			if err != nil {
				t.Fatalf("parseCaddyHostHandles() unexpected error: %v", err)
			}
			if !maps.Equal(got, tc.want) {
				t.Fatalf("parseCaddyHostHandles() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestParseCaddyHostHandlesSuffixesAndComments(t *testing.T) {
	caddyfile := `
tmf.example.org {
    handle /tmf-api/productCatalogManagement/* {` + "\t# trailing slash wildcard\n" + `
        reverse_proxy catalog.svc.local:8080` + "\t# upstream comment\n" + `
    }
    handle /tmf-api/accountManagement* {
        reverse_proxy account.svc.local:9090
    }
    handle /tmf-api/party/v4* {
        reverse_proxy party.svc.local:8081
    }
}
`
	got, err := parseCaddyHostHandles(caddyfile, "tmf.example.org", "v4")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	want := config.UpstreamEntries{
		"productCatalogManagement": {
			URL: types.MustParseBaseURL("http://catalog.svc.local:8080/tmf-api/productCatalogManagement/v4"),
		},
		"accountManagement": {
			URL: types.MustParseBaseURL("http://account.svc.local:9090/tmf-api/accountManagement/v4"),
		},
		"party/v4": {
			URL: types.MustParseBaseURL("http://party.svc.local:8081/tmf-api/party/v4"),
		},
	}

	if !maps.Equal(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestParseCaddyHostHandlesInvalidPrefix(t *testing.T) {
	caddyfile := `
tmf.example.org {
    handle /api/* {
        reverse_proxy backend.svc.local:8080
    }
}
`
	_, err := parseCaddyHostHandles(caddyfile, "tmf.example.org", "v4")
	if err == nil {
		t.Fatal("expected error for non-/tmf-api/ handle, got nil")
	}
	if !strings.Contains(err.Error(), "/tmf-api/") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestParseCaddyConfigMapUnknownHost(t *testing.T) {
	cm := []byte(`
data:
  site.caddy: |
    tmf.example.org {
        handle /tmf-api/accountManagement* {
            reverse_proxy account.svc.local:8080
        }
    }
`)
	_, err := ParseCaddyConfigMap(cm, "missing.example.org", "v4")
	if err == nil {
		t.Fatal("expected error for unknown target host, got nil")
	}
	if !strings.Contains(err.Error(), "missing.example.org") {
		t.Fatalf("unexpected error: %v", err)
	}
}
