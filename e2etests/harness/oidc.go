package harness

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/golang-jwt/jwt/v5"
)

const testKeyID = "ctk-key-1"

// MockOIDCServer serves OpenID Connect discovery and JWKS endpoints backed by an
// ephemeral ES256 keypair so E2E tests exercise real JWT signature verification
// without external dependencies.
type MockOIDCServer struct {
	URL          string
	server       *httptest.Server
	trustedKey   *ecdsa.PrivateKey
	untrustedKey *ecdsa.PrivateKey
}

// NewMockOIDCServer starts an in-process mock OIDC/JWKS server.
func NewMockOIDCServer(t *testing.T) *MockOIDCServer {
	t.Helper()

	trustedKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("failed to generate trusted ECDSA key: %v", err)
	}
	untrustedKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("failed to generate untrusted ECDSA key: %v", err)
	}

	jwks := jose.JSONWebKeySet{
		Keys: []jose.JSONWebKey{
			{
				Key:       trustedKey.Public(),
				KeyID:     testKeyID,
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

	return &MockOIDCServer{
		URL:          srv.URL,
		server:       srv,
		trustedKey:   trustedKey,
		untrustedKey: untrustedKey,
	}
}

// Close shuts down the mock OIDC server.
func (m *MockOIDCServer) Close() {
	if m != nil && m.server != nil {
		m.server.Close()
	}
}

// MintToken creates a signed DOME LEARCredential JWT for the given actor.
// Anonymous actors receive an empty string. Tampered actors are signed with an
// untrusted key that is not published in /jwks.
func (m *MockOIDCServer) MintToken(t *testing.T, actor Actor) string {
	t.Helper()

	if actor.Anonymous {
		return ""
	}

	powers := make([]map[string]any, 0, len(actor.Powers))
	for _, p := range actor.Powers {
		powers = append(powers, map[string]any{
			"type":     p.Type,
			"domain":   p.Domain,
			"function": p.Function,
			"action":   p.Action,
		})
	}

	now := time.Now().UTC()
	claims := jwt.MapClaims{
		"sub": "did:elsi:" + actor.OrgID,
		"iat": now.Unix(),
		"exp": now.Add(time.Hour).Unix(),
		"vc": map[string]any{
			"credentialSubject": map[string]any{
				"mandate": map[string]any{
					"mandator": map[string]any{
						"organization":           actor.OrgName,
						"organizationIdentifier": actor.OrgID,
						"country":                actor.Country,
						"commonName":             actor.CommonName,
						"emailAddress":           actor.Email,
						"serialNumber":           actor.SerialNumber,
					},
					"power": powers,
				},
			},
		},
	}

	tok := jwt.NewWithClaims(jwt.SigningMethodES256, claims)
	tok.Header["kid"] = testKeyID

	key := m.trustedKey
	if actor.Tampered {
		key = m.untrustedKey
	}

	signed, err := tok.SignedString(key)
	if err != nil {
		t.Fatalf("failed to sign JWT for actor %s: %v", actor.Name, err)
	}
	return signed
}
