package config

import (
	_ "embed"
	"sync/atomic"

	"github.com/DOME-Marketplace/tmfgo/internal/errl"
	"github.com/DOME-Marketplace/tmfgo/types"
	"github.com/goccy/go-yaml"
)

// UpstreamURL for an API family and resource type returns a url with the full path to the resource
// For internal Kubernetes pods it is of the form: http://hostname:port/tmf-api/<apiFamily>/v4/<resourceName>
// For external access it is of the form: https://hostname/tmf-api/<apiFamily>/v4/<resourceName>
func UpstreamURL(internal bool, resourceName string, apiFamily string, baseURL types.BaseURL) (types.BaseURL, error) {

	// Make sure the resource type exists
	rd := ResourceDefinition(resourceName)
	if rd == nil {
		return types.BaseURL{}, errl.Errorf("unknown resource type: %s", resourceName)
	}

	// For routing in the Kubernetes cluster we derive the host name of the pod from the apiFamily.
	if internal {
		// The internal upstream URL is of the form: http://<pod-hostname>:port/tmf-api/<apiFamily>/v4
		upstreamURL, err := InternalUpstreamURL(apiFamily)
		if err != nil {
			return types.BaseURL{}, errl.Errorf("failed to get internal upstream URL for %s: %w", apiFamily, err)
		}
		return upstreamURL.JoinPath(resourceName), nil
	}

	// For external access, we use the provided base URL, which can not be empty
	if baseURL.IsZero() {
		return types.BaseURL{}, errl.Errorf("base URL is empty")
	}

	// We just have to append the TMForum path of the resource definition to the base URL
	return baseURL.JoinPath(rd.BasePath), nil
}

// UpstreamEntry represents the upstream entry for a specific API family.
// An example entry would be:
//
//	url: "http://tm-forum-api-product-catalog:8080/tmf-api/productCatalogManagement/v4"
type UpstreamEntry struct {
	URL types.BaseURL `yaml:"url"`
}

type UpstreamEntries map[string]UpstreamEntry
type ProxyConfig struct {
	internalUpstreamEntries UpstreamEntries
}

//go:generate go run ../cmd/tmf4 upstreams -in configmap.yaml -host tmf.dome-marketplace-sbx.org -out upstream_internal.yaml

//go:embed upstream_internal.yaml
var internalUpstreamYAMLContent []byte

func (p *ProxyConfig) GetUpstreamEntries() UpstreamEntries {
	return p.internalUpstreamEntries
}

var proxyConfig atomic.Pointer[ProxyConfig]

// GetProxyConfig returns the current proxy config, loading it from the embedded yaml file if not already loaded.
func GetProxyConfig() *ProxyConfig {
	cfg := proxyConfig.Load()
	// 	Parse the proxy yaml content only once at first time
	if cfg == nil {
		var newUpstreamEntries UpstreamEntries
		err := yaml.Unmarshal(internalUpstreamYAMLContent, &newUpstreamEntries)
		if err != nil {
			panic("error parsing proxy yaml content: " + err.Error())
		}
		cfg = UpdateProxyConfig(newUpstreamEntries)
	}
	return cfg
}

// UpdateProxyConfig updates in an atomic way the proxy config with new upstream entries.
func UpdateProxyConfig(newUpstreamEntries UpstreamEntries) *ProxyConfig {
	cfg := &ProxyConfig{
		internalUpstreamEntries: newUpstreamEntries,
	}
	proxyConfig.Store(cfg)
	return cfg
}

// InternalUpstreamURL for an API family returns a url of the form: http://hostname:port/tmf-api/<apiFamily>/v4
func InternalUpstreamURL(apiFamily string) (types.BaseURL, error) {

	cfg := GetProxyConfig()

	// Get the entry for the API family
	entry, ok := cfg.internalUpstreamEntries[apiFamily]
	if !ok {
		return types.BaseURL{}, errl.Errorf("unknown API family: %s", apiFamily)
	}

	return entry.URL, nil
}
