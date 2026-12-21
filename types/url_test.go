package types

import (
	"encoding/json"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
)

func TestParseBaseURL_Valid(t *testing.T) {
	tests := []struct {
		name         string
		raw          string
		wantString   string
		wantScheme   string
		wantHost     string
		wantHostname string
		wantPort     string
		wantPath     string
		wantHTTPS    bool
	}{
		{
			name:         "https origin",
			raw:          "https://tmf.example.org",
			wantString:   "https://tmf.example.org",
			wantScheme:   "https",
			wantHost:     "tmf.example.org",
			wantHostname: "tmf.example.org",
			wantHTTPS:    true,
		},
		{
			name:         "http origin with port and trailing whitespace",
			raw:          "  http://localhost:8080/  ",
			wantString:   "http://localhost:8080",
			wantScheme:   "http",
			wantHost:     "localhost:8080",
			wantHostname: "localhost",
			wantPort:     "8080",
			wantHTTPS:    false,
		},
		{
			name:         "uppercase scheme normalized",
			raw:          "HTTPS://EXAMPLE.COM/api/v4///",
			wantString:   "https://EXAMPLE.COM/api/v4",
			wantScheme:   "https",
			wantHost:     "EXAMPLE.COM",
			wantHostname: "EXAMPLE.COM",
			wantPath:     "/api/v4",
			wantHTTPS:    true,
		},
		{
			name:         "IPv4 with port",
			raw:          "http://127.0.0.1:9000/base/",
			wantString:   "http://127.0.0.1:9000/base",
			wantScheme:   "http",
			wantHost:     "127.0.0.1:9000",
			wantHostname: "127.0.0.1",
			wantPort:     "9000",
			wantPath:     "/base",
		},
		{
			name:         "IPv6 with port",
			raw:          "http://[::1]:8080/",
			wantString:   "http://[::1]:8080",
			wantScheme:   "http",
			wantHost:     "[::1]:8080",
			wantHostname: "::1",
			wantPort:     "8080",
		},
		{
			name:         "IPv6 without port",
			raw:          "https://[2001:db8::1]/realm/test/",
			wantString:   "https://[2001:db8::1]/realm/test",
			wantScheme:   "https",
			wantHost:     "[2001:db8::1]",
			wantHostname: "2001:db8::1",
			wantPath:     "/realm/test",
			wantHTTPS:    true,
		},
		{
			name:         "max valid port 65535",
			raw:          "https://example.com:65535",
			wantString:   "https://example.com:65535",
			wantScheme:   "https",
			wantHost:     "example.com:65535",
			wantHostname: "example.com",
			wantPort:     "65535",
			wantHTTPS:    true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			b, err := ParseBaseURL(tc.raw)
			if err != nil {
				t.Fatalf("ParseBaseURL(%q) unexpected error: %v", tc.raw, err)
			}
			if b.IsZero() {
				t.Fatalf("expected non-zero BaseURL")
			}
			if b.String() != tc.wantString {
				t.Errorf("String() = %q, want %q", b.String(), tc.wantString)
			}
			if b.Scheme() != tc.wantScheme {
				t.Errorf("Scheme() = %q, want %q", b.Scheme(), tc.wantScheme)
			}
			if b.Host() != tc.wantHost {
				t.Errorf("Host() = %q, want %q", b.Host(), tc.wantHost)
			}
			if b.Hostname() != tc.wantHostname {
				t.Errorf("Hostname() = %q, want %q", b.Hostname(), tc.wantHostname)
			}
			if b.Port() != tc.wantPort {
				t.Errorf("Port() = %q, want %q", b.Port(), tc.wantPort)
			}
			if b.Path() != tc.wantPath {
				t.Errorf("Path() = %q, want %q", b.Path(), tc.wantPath)
			}
			if b.IsHTTPS() != tc.wantHTTPS {
				t.Errorf("IsHTTPS() = %v, want %v", b.IsHTTPS(), tc.wantHTTPS)
			}
		})
	}

	t.Run("normalized equality", func(t *testing.T) {
		a := MustParseBaseURL("https://example.com/api/")
		b := MustParseBaseURL("HTTPS://example.com/api///")
		if a != b {
			t.Errorf("expected %v == %v", a, b)
		}
	})
}

func TestParseBaseURL_Invalid(t *testing.T) {
	tests := []struct {
		name string
		raw  string
	}{
		{"empty", ""},
		{"whitespace only", "   \t\n "},
		{"missing scheme", "example.com"},
		{"ftp scheme", "ftp://example.com"},
		{"ws scheme", "ws://example.com"},
		{"opaque url", "https:example.com"},
		{"missing host", "https://"},
		{"path only with scheme", "https:///path"},
		{"port only", "https://:8080"},
		{"trailing colon", "https://example.com:"},
		{"port zero", "https://example.com:0"},
		{"port too large", "https://example.com:65536"},
		{"non-numeric port", "https://example.com:abc"},
		{"userinfo", "https://user:pass@example.com"},
		{"query param", "https://example.com?a=1"},
		{"trailing question mark", "https://example.com?"},
		{"fragment", "https://example.com#frag"},
		{"trailing hash", "https://example.com#"},
		{"invalid escape", "https://example.com/%ZZ"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if b, err := ParseBaseURL(tc.raw); err == nil {
				t.Fatalf("ParseBaseURL(%q) = %q, expected error", tc.raw, b)
			}
		})
	}
}

func TestParseHTTPSConstructors(t *testing.T) {
	if b, err := ParseHTTPSBaseURL("https://example.com/"); err != nil || b.String() != "https://example.com" {
		t.Fatalf("ParseHTTPSBaseURL valid failed: b=%q err=%v", b, err)
	}
	if _, err := ParseHTTPSBaseURL("http://example.com"); err == nil {
		t.Fatalf("expected error for http:// in ParseHTTPSBaseURL")
	}

	if r, err := ParseHTTPSRequestURL("https://example.com/a?x=1#f"); err != nil || r.String() != "https://example.com/a?x=1#f" {
		t.Fatalf("ParseHTTPSRequestURL valid failed: r=%q err=%v", r, err)
	}
	if _, err := ParseHTTPSRequestURL("http://example.com/a?x=1"); err == nil {
		t.Fatalf("expected error for http:// in ParseHTTPSRequestURL")
	}
}

func TestMustParsePanics(t *testing.T) {
	assertPanics := func(name string, fn func()) {
		t.Helper()
		t.Run(name, func(t *testing.T) {
			defer func() {
				if r := recover(); r == nil {
					t.Fatalf("expected panic in %s", name)
				}
			}()
			fn()
		})
	}

	assertPanics("MustParseBaseURL", func() { _ = MustParseBaseURL("not-a-url") })
	assertPanics("MustParseHTTPSBaseURL", func() { _ = MustParseHTTPSBaseURL("http://example.com") })
	assertPanics("MustParseRequestURL", func() { _ = MustParseRequestURL("ftp://example.com") })
	assertPanics("MustParseHTTPSRequestURL", func() { _ = MustParseHTTPSRequestURL("http://example.com?a=1") })

	// Non-panicking valid calls
	_ = MustParseBaseURL("http://example.com")
	_ = MustParseHTTPSBaseURL("https://example.com")
	_ = MustParseRequestURL("http://example.com/x?a=1")
	_ = MustParseHTTPSRequestURL("https://example.com/x?a=1")
}

func TestParseRequestURL(t *testing.T) {
	r, err := ParseRequestURL("  HTTPS://example.com/path/to/res?a=1&b=2#sec  ")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if r.IsZero() || !r.IsHTTPS() {
		t.Fatalf("unexpected flags: isZero=%v isHTTPS=%v", r.IsZero(), r.IsHTTPS())
	}
	if r.Scheme() != "https" || r.Host() != "example.com" || r.Hostname() != "example.com" || r.Port() != "" {
		t.Errorf("unexpected host parts: scheme=%q host=%q hostname=%q port=%q", r.Scheme(), r.Host(), r.Hostname(), r.Port())
	}
	if r.Path() != "/path/to/res" || r.RawQuery() != "a=1&b=2" || r.Fragment() != "sec" {
		t.Errorf("unexpected path/query/frag: path=%q query=%q frag=%q", r.Path(), r.RawQuery(), r.Fragment())
	}
	wantQuery := url.Values{"a": {"1"}, "b": {"2"}}
	if !reflect.DeepEqual(r.Query(), wantQuery) {
		t.Errorf("Query() = %v, want %v", r.Query(), wantQuery)
	}

	b := r.BaseURL()
	if b.String() != "https://example.com/path/to/res" {
		t.Errorf("BaseURL() = %q, want %q", b.String(), "https://example.com/path/to/res")
	}

	// Trailing slash stripped when converting to BaseURL
	rSlash := MustParseRequestURL("https://example.com/api/?k=v#frag")
	if rSlash.BaseURL().String() != "https://example.com/api" {
		t.Errorf("BaseURL() = %q, want %q", rSlash.BaseURL().String(), "https://example.com/api")
	}

	// Invalid RequestURL cases
	for _, raw := range []string{"", "ftp://example.com", "https://user@example.com", "https://example.com:99999", "https://example.com:", "https://"} {
		if _, err := ParseRequestURL(raw); err == nil {
			t.Errorf("ParseRequestURL(%q) expected error", raw)
		}
	}
}

func TestURLDerivationAndImmutability(t *testing.T) {
	base := MustParseBaseURL("https://tmf.example.org/base")

	// Mutating URL() copy does not mutate BaseURL
	uCopy := base.URL()
	uCopy.Path = "/mutated"
	uCopy.RawQuery = "x=1"
	if base.String() != "https://tmf.example.org/base" {
		t.Fatalf("BaseURL was mutated via URL() copy: %q", base.String())
	}

	// JoinPath returns new BaseURL without trailing slash
	joined := base.JoinPath("/tmf-api/productCatalogManagement/v4/", "productOffering/")
	if joined.String() != "https://tmf.example.org/base/tmf-api/productCatalogManagement/v4/productOffering" {
		t.Errorf("JoinPath() = %q", joined.String())
	}
	if base.String() != "https://tmf.example.org/base" {
		t.Errorf("original base mutated: %q", base.String())
	}
	if base.JoinPath() != base {
		t.Errorf("JoinPath() with no elems should return base unchanged")
	}

	// JoinSegment safely escapes special characters
	segCases := []struct {
		seg  string
		want string
	}{
		{"a/b", "https://tmf.example.org/base/a%2Fb"},
		{"a?x=1", "https://tmf.example.org/base/a%3Fx=1"},
		{"a#frag", "https://tmf.example.org/base/a%23frag"},
		{"hello world", "https://tmf.example.org/base/hello%20world"},
		{"urn:ngsi-ld:offer:1", "https://tmf.example.org/base/urn:ngsi-ld:offer:1"},
		{"", "https://tmf.example.org/base"},
	}
	for _, tc := range segCases {
		got := base.JoinSegment(tc.seg)
		if got.String() != tc.want {
			t.Errorf("BaseURL.JoinSegment(%q) = %q, want %q", tc.seg, got.String(), tc.want)
		}
		gotReq := base.RequestURL().JoinSegment(tc.seg)
		if gotReq.String() != tc.want {
			t.Errorf("RequestURL.JoinSegment(%q) = %q, want %q", tc.seg, gotReq.String(), tc.want)
		}
	}

	// Ensure JoinSegment does not turn ? or # into query/fragment
	injected := base.JoinSegment("id?admin=true#x")
	if strings.Contains(injected.URL().RawQuery, "admin") || injected.URL().Fragment != "" {
		t.Errorf("JoinSegment allowed injection: %+v", injected.URL())
	}

	// Query and fragment chaining leaves originals intact
	req1 := base.WithQuery(url.Values{"fields": {"id,name"}})
	req2 := req1.AddQuery("fields", "status").SetQuery("limit", "10").WithFragment("top")
	req3 := req2.DelQuery("limit").JoinPath("extra")

	if req1.String() != "https://tmf.example.org/base?fields=id%2Cname" {
		t.Errorf("req1 mutated: %q", req1.String())
	}
	if req2.RawQuery() != "fields=id%2Cname&fields=status&limit=10" || req2.Fragment() != "top" {
		t.Errorf("unexpected req2: %q", req2.String())
	}
	if req3.RawQuery() != "fields=id%2Cname&fields=status" || req3.Path() != "/base/extra" {
		t.Errorf("unexpected req3: %q", req3.String())
	}

	// Direct BaseURL AddQuery / SetQuery
	if got := base.AddQuery("k", "v1").AddQuery("k", "v2").String(); got != "https://tmf.example.org/base?k=v1&k=v2" {
		t.Errorf("AddQuery chain = %q", got)
	}
	if got := base.SetQuery("k", "1").SetQuery("k", "2").String(); got != "https://tmf.example.org/base?k=2" {
		t.Errorf("SetQuery chain = %q", got)
	}

	// Mutating RequestURL.URL() copy does not mutate RequestURL
	ruCopy := req2.URL()
	ruCopy.Host = "evil.example"
	if req2.Host() != "tmf.example.org" {
		t.Errorf("RequestURL mutated via URL() copy: %q", req2.String())
	}
}

func TestZeroValues(t *testing.T) {
	var zb BaseURL
	if !zb.IsZero() || zb.String() != "" {
		t.Errorf("unexpected zero BaseURL: isZero=%v str=%q", zb.IsZero(), zb.String())
	}
	if !zb.JoinPath("a").IsZero() || !zb.JoinSegment("a").IsZero() {
		t.Errorf("zero BaseURL derivation should stay zero")
	}
	if !zb.WithQuery(url.Values{"a": {"1"}}).IsZero() || !zb.AddQuery("a", "1").IsZero() || !zb.SetQuery("a", "1").IsZero() {
		t.Errorf("zero BaseURL query derivation should return zero RequestURL")
	}

	var zr RequestURL
	if !zr.IsZero() || zr.String() != "" || !zr.BaseURL().IsZero() {
		t.Errorf("unexpected zero RequestURL: isZero=%v str=%q", zr.IsZero(), zr.String())
	}
	if !zr.JoinPath("a").IsZero() || !zr.JoinSegment("a").IsZero() || !zr.WithQuery(url.Values{"a": {"1"}}).IsZero() ||
		!zr.AddQuery("a", "1").IsZero() || !zr.SetQuery("a", "1").IsZero() || !zr.DelQuery("a").IsZero() || !zr.WithFragment("f").IsZero() {
		t.Errorf("zero RequestURL derivation should stay zero")
	}
}

func TestURLSerialization_JSONAndYAML(t *testing.T) {
	type doc struct {
		Base BaseURL    `json:"base" yaml:"base"`
		Req  RequestURL `json:"req" yaml:"req"`
	}

	orig := doc{
		Base: MustParseBaseURL("https://example.org/api/"),
		Req:  MustParseRequestURL("https://example.org/api/items?limit=5#s"),
	}

	// JSON round-trip
	jb, err := json.Marshal(orig)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}
	var jDecoded doc
	if err := json.Unmarshal(jb, &jDecoded); err != nil {
		t.Fatalf("json.Unmarshal failed: %v", err)
	}
	if jDecoded.Base.String() != "https://example.org/api" || jDecoded.Req.String() != "https://example.org/api/items?limit=5#s" {
		t.Errorf("JSON round-trip mismatch: %+v", jDecoded)
	}

	// JSON empty/omitted -> zero
	var jEmpty doc
	if err := json.Unmarshal([]byte(`{"base":"","req":"  "}`), &jEmpty); err != nil {
		t.Fatalf("json.Unmarshal empty failed: %v", err)
	}
	if !jEmpty.Base.IsZero() || !jEmpty.Req.IsZero() {
		t.Errorf("expected zero values for empty JSON strings, got %+v", jEmpty)
	}

	// JSON invalid -> error
	if err := json.Unmarshal([]byte(`{"base":"https://example.org?q=1"}`), &jEmpty); err == nil {
		t.Errorf("expected JSON error for BaseURL with query")
	}
	if err := json.Unmarshal([]byte(`{"req":"ftp://example.org"}`), &jEmpty); err == nil {
		t.Errorf("expected JSON error for invalid RequestURL")
	}

	// YAML round-trip
	yb, err := yaml.Marshal(orig)
	if err != nil {
		t.Fatalf("yaml.Marshal failed: %v", err)
	}
	var yDecoded doc
	if err := yaml.Unmarshal(yb, &yDecoded); err != nil {
		t.Fatalf("yaml.Unmarshal failed: %v", err)
	}
	if yDecoded.Base.String() != "https://example.org/api" || yDecoded.Req.String() != "https://example.org/api/items?limit=5#s" {
		t.Errorf("YAML round-trip mismatch: %+v", yDecoded)
	}

	// YAML empty/omitted -> zero
	var yEmpty doc
	if err := yaml.Unmarshal([]byte("base: \"\"\n"), &yEmpty); err != nil {
		t.Fatalf("yaml.Unmarshal empty failed: %v", err)
	}
	if !yEmpty.Base.IsZero() || !yEmpty.Req.IsZero() {
		t.Errorf("expected zero values for empty/omitted YAML, got %+v", yEmpty)
	}

	// YAML invalid -> error
	if err := yaml.Unmarshal([]byte("base: \"http://example.org#frag\"\n"), &yEmpty); err == nil {
		t.Errorf("expected YAML error for BaseURL with fragment")
	}
	if err := yaml.Unmarshal([]byte("req: \"not-a-url\"\n"), &yEmpty); err == nil {
		t.Errorf("expected YAML error for invalid RequestURL")
	}
}
