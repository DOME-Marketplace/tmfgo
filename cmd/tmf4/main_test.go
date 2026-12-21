package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DOME-Marketplace/tmfgo/config"
	"github.com/goccy/go-yaml"
)

func TestParseSwaggerDir(t *testing.T) {
	resources, err := parseSwaggerDir("../../www/oapiv4/oapiv4")
	if err != nil {
		t.Fatalf("parseSwaggerDir() unexpected error: %v", err)
	}
	if len(resources) == 0 {
		t.Fatal("parseSwaggerDir() returned no resources")
	}

	agreement, ok := resources["agreement"]
	if !ok {
		t.Fatalf("expected resource %q in parsed swagger output", "agreement")
	}
	if agreement.ApiFamily != "agreementManagement" {
		t.Errorf("agreement.ApiFamily = %q, want %q", agreement.ApiFamily, "agreementManagement")
	}
	if agreement.Actions["CREATE"] == nil {
		t.Errorf("expected agreement CREATE action")
	}
	if agreement.Actions["UPDATE"] == nil {
		t.Errorf("expected agreement UPDATE action")
	}

	offering, ok := resources["productOffering"]
	if !ok {
		t.Fatalf("expected resource %q in parsed swagger output", "productOffering")
	}
	if !offering.Public {
		t.Errorf("expected productOffering.Public to be true")
	}
	if offering.ApiFamily != "productCatalogManagement" {
		t.Errorf("productOffering.ApiFamily = %q, want %q", offering.ApiFamily, "productCatalogManagement")
	}
	if offering.Actions["CREATE"] == nil {
		t.Errorf("expected productOffering CREATE action")
	}
	if offering.Actions["UPDATE"] == nil {
		t.Errorf("expected productOffering UPDATE action")
	}
}

func TestRunUpstreams(t *testing.T) {
	outPath := filepath.Join(t.TempDir(), "nested", "upstream_internal.yaml")
	var stdout, stderr bytes.Buffer

	err := run([]string{
		"upstreams",
		"-in", "../../config/configmap.yaml",
		"-host", "tmf.dome-marketplace-sbx.org",
		"-api-version", "v4",
		"-out", outPath,
	}, &stdout, &stderr)
	if err != nil {
		t.Fatalf("run(upstreams) unexpected error: %v (stderr: %s)", err, stderr.String())
	}

	data, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("reading output file: %v", err)
	}
	if !strings.HasPrefix(string(data), generatedYAMLHeader) {
		t.Errorf("output missing generated header; got prefix %q", string(data[:min(len(data), 40)]))
	}

	var entries config.UpstreamEntries
	if err := yaml.Unmarshal(data, &entries); err != nil {
		t.Fatalf("unmarshaling generated upstreams YAML: %v", err)
	}
	if len(entries) == 0 {
		t.Fatal("unmarshaled upstreams map is empty")
	}
	const wantURL = "http://tm-forum-api-product-catalog.marketplace.svc.cluster.local:8080/tmf-api/productCatalogManagement/v4"
	if got := entries["productCatalogManagement"].URL.String(); got != wantURL {
		t.Errorf("productCatalogManagement.URL = %q, want %q", got, wantURL)
	}
}

func TestRunOperations(t *testing.T) {
	outPath := filepath.Join(t.TempDir(), "tmf_operations.yaml")
	var stdout, stderr bytes.Buffer

	err := run([]string{
		"operations",
		"-in", "../../www/oapiv4/oapiv4",
		"-out", outPath,
	}, &stdout, &stderr)
	if err != nil {
		t.Fatalf("run(operations) unexpected error: %v (stderr: %s)", err, stderr.String())
	}

	data, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("reading output file: %v", err)
	}
	if !strings.HasPrefix(string(data), generatedYAMLHeader) {
		t.Errorf("output missing generated header; got prefix %q", string(data[:min(len(data), 40)]))
	}

	var resources config.Resources
	if err := yaml.Unmarshal(data, &resources); err != nil {
		t.Fatalf("unmarshaling generated operations YAML: %v", err)
	}
	if resources["productOffering"] == nil {
		t.Error("expected productOffering in unmarshaled operations YAML")
	}
}

func TestRunAll(t *testing.T) {
	dir := t.TempDir()
	upstreamsOut := filepath.Join(dir, "upstream_internal.yaml")
	operationsOut := filepath.Join(dir, "tmf_operations.yaml")
	var stdout, stderr bytes.Buffer

	err := run([]string{
		"all",
		"-configmap", "../../config/configmap.yaml",
		"-host", "tmf.dome-marketplace-sbx.org",
		"-upstreams-out", upstreamsOut,
		"-swagger-dir", "../../www/oapiv4/oapiv4",
		"-operations-out", operationsOut,
	}, &stdout, &stderr)
	if err != nil {
		t.Fatalf("run(all) unexpected error: %v (stderr: %s)", err, stderr.String())
	}

	uData, err := os.ReadFile(upstreamsOut)
	if err != nil {
		t.Fatalf("reading upstreams output: %v", err)
	}
	if !strings.HasPrefix(string(uData), generatedYAMLHeader) {
		t.Errorf("upstreams output missing generated header")
	}
	var entries config.UpstreamEntries
	if err := yaml.Unmarshal(uData, &entries); err != nil {
		t.Fatalf("unmarshaling upstreams output: %v", err)
	}
	if len(entries) == 0 {
		t.Fatal("expected non-empty upstreams")
	}

	oData, err := os.ReadFile(operationsOut)
	if err != nil {
		t.Fatalf("reading operations output: %v", err)
	}
	if !strings.HasPrefix(string(oData), generatedYAMLHeader) {
		t.Errorf("operations output missing generated header")
	}
	var resources config.Resources
	if err := yaml.Unmarshal(oData, &resources); err != nil {
		t.Fatalf("unmarshaling operations output: %v", err)
	}
	if len(resources) == 0 {
		t.Fatal("expected non-empty resources")
	}
}

func TestRunUpstreamsStdout(t *testing.T) {
	var stdout, stderr bytes.Buffer

	err := run([]string{
		"upstreams",
		"-in", "../../config/configmap.yaml",
		"-host", "tmf.dome-marketplace-sbx.org",
		"-out", "-",
	}, &stdout, &stderr)
	if err != nil {
		t.Fatalf("run(upstreams -out -) unexpected error: %v", err)
	}
	if !strings.HasPrefix(stdout.String(), generatedYAMLHeader) {
		t.Errorf("stdout missing generated header")
	}

	var entries config.UpstreamEntries
	if err := yaml.Unmarshal(stdout.Bytes(), &entries); err != nil {
		t.Fatalf("unmarshaling stdout YAML: %v", err)
	}
	if len(entries) == 0 {
		t.Fatal("expected non-empty entries on stdout")
	}
}

func TestRunInvalidAndMissingSubcommands(t *testing.T) {
	t.Run("missing subcommand", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		err := run(nil, &stdout, &stderr)
		if err == nil {
			t.Fatal("expected error for missing subcommand")
		}
		if stderr.Len() == 0 {
			t.Error("expected usage output on stderr")
		}
	})

	t.Run("unknown subcommand", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		err := run([]string{"bogus"}, &stdout, &stderr)
		if err == nil {
			t.Fatal("expected error for unknown subcommand")
		}
		if stderr.Len() == 0 {
			t.Error("expected usage output on stderr")
		}
	})

	t.Run("help", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		if err := run([]string{"help"}, &stdout, &stderr); err != nil {
			t.Fatalf("unexpected error for help: %v", err)
		}
		if !strings.Contains(stdout.String(), "Usage:") {
			t.Errorf("expected usage text on stdout, got %q", stdout.String())
		}
	})
}
