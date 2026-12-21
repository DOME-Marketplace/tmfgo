package config

import (
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/DOME-Marketplace/tmfgo/types"
	"github.com/goccy/go-yaml"
)

func TestReadConfigFile(t *testing.T) {
	yamlPath := filepath.Join("..", "tmf.yaml")
	cfg, err := readConfigFile(yamlPath)
	if err != nil {
		t.Fatalf("failed to read config file %s: %v", yamlPath, err)
	}

	if cfg.Environment != LOCAL {
		t.Errorf("expected Environment %q, got %q", LOCAL, cfg.Environment)
	}
	if !cfg.ProxyEnabled {
		t.Errorf("expected ProxyEnabled true, got %v", cfg.ProxyEnabled)
	}
	if cfg.ServerOperatorOrganizationIdentifier != "VATES-A15456585" {
		t.Errorf("expected ServerOperatorOrganizationIdentifier %q, got %q", "VATES-A15456585", cfg.ServerOperatorOrganizationIdentifier)
	}
	if cfg.ServerOperatorDid != "did:elsi:VATES-A15456585" {
		t.Errorf("expected ServerOperatorDid %q, got %q", "did:elsi:VATES-A15456585", cfg.ServerOperatorDid)
	}
	if cfg.ServerOperatorName != "ALTIA CONSULTORES SA" {
		t.Errorf("expected ServerOperatorName %q, got %q", "ALTIA CONSULTORES SA", cfg.ServerOperatorName)
	}
	if cfg.ServerOperatorCountry != "ES" {
		t.Errorf("expected ServerOperatorCountry %q, got %q", "ES", cfg.ServerOperatorCountry)
	}

	wantLEAR := types.OnePower{Type: "domain", Domain: "DOME", Function: "Onboarding", Action: []string{"execute"}}
	if !reflect.DeepEqual(cfg.LEARPower, wantLEAR) {
		t.Errorf("expected LEARPower %+v, got %+v", wantLEAR, cfg.LEARPower)
	}
	wantCreate := types.OnePower{Type: "domain", Domain: "DOME", Function: "ProductOffering", Action: []string{"Create"}}
	if !reflect.DeepEqual(cfg.ProductCreatePower, wantCreate) {
		t.Errorf("expected ProductCreatePower %+v, got %+v", wantCreate, cfg.ProductCreatePower)
	}
	wantUpdate := types.OnePower{Type: "domain", Domain: "DOME", Function: "ProductOffering", Action: []string{"Update"}}
	if !reflect.DeepEqual(cfg.ProductUpdatePower, wantUpdate) {
		t.Errorf("expected ProductUpdatePower %+v, got %+v", wantUpdate, cfg.ProductUpdatePower)
	}
	wantDelete := types.OnePower{Type: "domain", Domain: "DOME", Function: "ProductOffering", Action: []string{"Delete"}}
	if !reflect.DeepEqual(cfg.ProductDeletePower, wantDelete) {
		t.Errorf("expected ProductDeletePower %+v, got %+v", wantDelete, cfg.ProductDeletePower)
	}

	if cfg.PolicyFileName != "auth_policies.star" {
		t.Errorf("expected PolicyFileName %q, got %q", "auth_policies.star", cfg.PolicyFileName)
	}
	if cfg.RemoteTMFServer.String() != "https://tmf.dome-marketplace-sbx.org" {
		t.Errorf("expected RemoteTMFServer %q, got %q", "https://tmf.dome-marketplace-sbx.org", cfg.RemoteTMFServer)
	}
	if cfg.VerifierServer.String() != "https://verifier.dome-marketplace-sbx.org" {
		t.Errorf("expected VerifierServer %q, got %q", "https://verifier.dome-marketplace-sbx.org", cfg.VerifierServer)
	}
	if cfg.Dbname != "data/tmf.lcl.db" {
		t.Errorf("expected Dbname %q, got %q", "data/tmf.lcl.db", cfg.Dbname)
	}
	if cfg.ClonePeriod != 10*time.Minute {
		t.Errorf("expected ClonePeriod %v, got %v", 10*time.Minute, cfg.ClonePeriod)
	}
	if cfg.RestartHour != 3 || cfg.RestartMinute != 0 {
		t.Errorf("expected RestartHour/Minute 3/0, got %d/%d", cfg.RestartHour, cfg.RestartMinute)
	}
	wantFeatures := Features{
		OfferingLaunchOnlyByAdmin: false,
		GenerateIDOnCreate:        false,
		AllowIDInBody:             false,
		VerifyJWTSignature:        false,
		RetrieveLocalFirst:        true,
		InsideKubeCluster:         false,
	}
	if cfg.Features != wantFeatures {
		t.Errorf("expected Features %+v, got %+v", wantFeatures, cfg.Features)
	}
}

func TestLoadConfig_BaseURLValidation(t *testing.T) {
	t.Run("domedev profile without TMF_REMOTE_SERVER env var succeeds", func(t *testing.T) {
		t.Setenv("TMF_RUN_ENVIRONMENT", "")
		t.Setenv("ISBETMF_RUN_ENVIRONMENT", "")
		t.Setenv("TMF_PROXY_ENABLED", "")
		t.Setenv("ISBETMF_PROXY_ENABLED", "")
		t.Setenv("TMF_REMOTE_SERVER", "")
		t.Setenv("ISBETMF_REMOTE_SERVER", "")
		t.Setenv("TMF_VERIFIER", "")
		t.Setenv("ISBETMF_VERIFIER", "")
		t.Setenv("TMF_ADMIN_TOKEN", "test-admin-token")

		cfg, err := LoadConfig("domedev", false)
		if err != nil {
			t.Fatalf("LoadConfig(domedev) unexpected error: %v", err)
		}
		if cfg.RemoteTMFServer != domedevConfig.RemoteTMFServer {
			t.Errorf("RemoteTMFServer = %q, want %q", cfg.RemoteTMFServer, domedevConfig.RemoteTMFServer)
		}
		if cfg.VerifierServer != domedevConfig.VerifierServer {
			t.Errorf("VerifierServer = %q, want %q", cfg.VerifierServer, domedevConfig.VerifierServer)
		}
	})

	t.Run("TMF_REMOTE_SERVER trailing slash is normalized", func(t *testing.T) {
		t.Setenv("TMF_REMOTE_SERVER", "https://custom-tmf.example.org/base/")
		t.Setenv("TMF_VERIFIER", "")
		t.Setenv("ISBETMF_VERIFIER", "")
		t.Setenv("TMF_ADMIN_TOKEN", "test-admin-token")

		cfg, err := LoadConfig("domedev", false)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if cfg.RemoteTMFServer.String() != "https://custom-tmf.example.org/base" {
			t.Errorf("RemoteTMFServer = %q, want %q", cfg.RemoteTMFServer, "https://custom-tmf.example.org/base")
		}
	})

	t.Run("TMF_REMOTE_SERVER with http rejected when proxy enabled", func(t *testing.T) {
		t.Setenv("TMF_REMOTE_SERVER", "http://insecure-tmf.example.org")
		t.Setenv("TMF_ADMIN_TOKEN", "test-admin-token")

		if _, err := LoadConfig("domedev", false); err == nil {
			t.Fatalf("expected error for http:// RemoteTMFServer when ProxyEnabled is true")
		}
	})

	t.Run("TMF_REMOTE_SERVER invalid URL or query rejected", func(t *testing.T) {
		t.Setenv("TMF_ADMIN_TOKEN", "test-admin-token")
		for _, bad := range []string{"not-a-url", "https://tmf.example.org?a=1", "https://tmf.example.org#frag"} {
			t.Setenv("TMF_REMOTE_SERVER", bad)
			if _, err := LoadConfig("domedev", false); err == nil {
				t.Errorf("expected error for TMF_REMOTE_SERVER=%q", bad)
			}
		}
	})

	t.Run("TMF_VERIFIER override valid and invalid", func(t *testing.T) {
		t.Setenv("TMF_REMOTE_SERVER", "")
		t.Setenv("ISBETMF_REMOTE_SERVER", "")
		t.Setenv("TMF_ADMIN_TOKEN", "test-admin-token")

		t.Setenv("TMF_VERIFIER", "https://verifier.custom.example/realm/")
		cfg, err := LoadConfig("domedev", false)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if cfg.VerifierServer.String() != "https://verifier.custom.example/realm" {
			t.Errorf("VerifierServer = %q, want %q", cfg.VerifierServer, "https://verifier.custom.example/realm")
		}

		t.Setenv("TMF_VERIFIER", "https://verifier.custom.example?foo=bar")
		if _, err := LoadConfig("domedev", false); err == nil {
			t.Fatalf("expected error for invalid TMF_VERIFIER")
		}
	})

	t.Run("YAML unmarshal into Config validates BaseURL fields", func(t *testing.T) {
		var valid Config
		if err := yaml.Unmarshal([]byte("remoteTMFServer: \"https://tmf.example.org/\"\nverifierServer: \"https://verifier.example.org/\"\n"), &valid); err != nil {
			t.Fatalf("unexpected yaml error: %v", err)
		}
		if valid.RemoteTMFServer.String() != "https://tmf.example.org" || valid.VerifierServer.String() != "https://verifier.example.org" {
			t.Errorf("unexpected decoded URLs: remote=%q verifier=%q", valid.RemoteTMFServer, valid.VerifierServer)
		}

		var empty Config
		if err := yaml.Unmarshal([]byte("remoteTMFServer: \"\"\n"), &empty); err != nil {
			t.Fatalf("unexpected yaml error for empty URL: %v", err)
		}
		if !empty.RemoteTMFServer.IsZero() || !empty.VerifierServer.IsZero() {
			t.Errorf("expected zero BaseURLs, got remote=%q verifier=%q", empty.RemoteTMFServer, empty.VerifierServer)
		}

		var invalid Config
		if err := yaml.Unmarshal([]byte("remoteTMFServer: \"https://tmf.example.org?bad=1\"\n"), &invalid); err == nil {
			t.Fatalf("expected yaml error for invalid remoteTMFServer")
		}
	})
}
