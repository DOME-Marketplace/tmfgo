package service

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/DOME-Marketplace/tmfgo/config"
	"github.com/DOME-Marketplace/tmfgo/internal/errl"
	repo "github.com/DOME-Marketplace/tmfgo/tmfserver/repository"
	"github.com/DOME-Marketplace/tmfgo/types"
)

type nestedHref struct {
	path     string
	rawValue any
}

// extractNestedHrefs recursively collects every "href" field inside nested attributes
// and sub-attributes of obj, skipping the top-level "href" of the object itself.
func extractNestedHrefs(obj map[string]any) []nestedHref {
	var out []nestedHref
	keys := sortedKeys(obj)
	for _, k := range keys {
		if k == "href" {
			continue
		}
		walkForHrefs(obj[k], "/"+k, &out)
	}
	return out
}

func walkForHrefs(val any, path string, out *[]nestedHref) {
	switch v := val.(type) {
	case map[string]any:
		keys := sortedKeys(v)
		for _, k := range keys {
			childPath := path + "/" + k
			if k == "href" {
				*out = append(*out, nestedHref{path: childPath, rawValue: v[k]})
				continue
			}
			walkForHrefs(v[k], childPath, out)
		}
	case []any:
		for i, elem := range v {
			walkForHrefs(elem, fmt.Sprintf("%s/%d", path, i), out)
		}
	case []map[string]any:
		for i, elem := range v {
			walkForHrefs(elem, fmt.Sprintf("%s/%d", path, i), out)
		}
	}
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// parseNGSILDUrnHref parses a DOME NGSI-LD URN of the form:
// urn:ngsi-ld:<kebab-resource-type>:<unique-part>
// and resolves its canonical config.Resource definition.
func parseNGSILDUrnHref(href string) (*config.Resource, error) {
	if !strings.HasPrefix(href, "urn:ngsi-ld:") {
		return nil, errl.Errorf("missing urn:ngsi-ld: prefix")
	}
	if strings.ContainsAny(href, " \t\r\n") {
		return nil, errl.Errorf("URN contains whitespace")
	}
	rest := strings.TrimPrefix(href, "urn:ngsi-ld:")
	kebabType, uniquePart, ok := strings.Cut(rest, ":")
	if !ok || kebabType == "" || uniquePart == "" {
		return nil, errl.Errorf("invalid NGSI-LD URN format: %q", href)
	}
	normalized := strings.ReplaceAll(kebabType, "-", "")
	rd := config.ResourceDefinition(normalized)
	if rd == nil {
		return nil, errl.Errorf("unknown resource type %q in URN %q", kebabType, href)
	}
	return rd, nil
}

func (svc *Service) checkURLExists(ctx context.Context, target types.RequestURL) (bool, error) {
	client := svc.httpClient
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodHead, target.String(), nil)
	if err != nil {
		return false, errl.Errorf("failed to build HEAD request for %s: %w", target.String(), err)
	}
	resp, err := client.Do(req)
	if err != nil {
		return false, errl.Errorf("failed to check URL %s: %w", target.String(), err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()

	if resp.StatusCode == http.StatusMethodNotAllowed || resp.StatusCode == http.StatusNotImplemented {
		getReq, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
		if err != nil {
			return false, errl.Errorf("failed to build GET request for %s: %w", target.String(), err)
		}
		getReq.Header.Set("Range", "bytes=0-0")
		resp, err = client.Do(getReq)
		if err != nil {
			return false, errl.Errorf("failed to check URL %s with GET: %w", target.String(), err)
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
	}

	if resp.StatusCode >= http.StatusOK && resp.StatusCode < http.StatusMultipleChoices {
		return true, nil
	}
	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone {
		return false, nil
	}
	return false, errl.Errorf("URL %s returned unexpected status %d", target.String(), resp.StatusCode)
}

// verifyReferencedHrefs checks that every nested "href" in incomingObjMap is either
// a valid NGSI-LD URN referring to an existing TMF object (resolved local-first then remote
// when proxying) or a reachable HTTP(S) URL.
func (svc *Service) verifyReferencedHrefs(ctx context.Context, req *Request, incomingObjMap repo.TMFObjectMap) *Response {
	hrefs := extractNestedHrefs(incomingObjMap)
	if len(hrefs) == 0 {
		return nil
	}

	apiVersion := req.APIVersion
	if apiVersion == "" {
		apiVersion = "v4"
	}

	checked := make(map[string]struct{}, len(hrefs))

	for _, item := range hrefs {
		hrefStr, ok := item.rawValue.(string)
		if !ok {
			return ErrorResponsef(http.StatusBadRequest, "invalid href at %s: must be a string", item.path)
		}
		if hrefStr == "" || strings.TrimSpace(hrefStr) != hrefStr {
			return ErrorResponsef(http.StatusBadRequest, "invalid href at %s: must be a non-empty string without surrounding whitespace", item.path)
		}
		if _, seen := checked[hrefStr]; seen {
			continue
		}
		checked[hrefStr] = struct{}{}

		lower := strings.ToLower(hrefStr)
		switch {
		case strings.HasPrefix(hrefStr, "urn:ngsi-ld:"):
			rd, err := parseNGSILDUrnHref(hrefStr)
			if err != nil {
				return ErrorResponsef(http.StatusBadRequest, "invalid href at %s: %w", item.path, err)
			}
			refReq := &Request{
				Method:       http.MethodGet,
				Action:       ActionREAD,
				APIfamily:    rd.ApiFamily,
				APIVersion:   apiVersion,
				ResourceName: rd.Name,
				ID:           hrefStr,
				AuthUser:     req.AuthUser,
			}
			record, err := svc.getLocalOrRemoteObject(ctx, refReq)
			if err != nil {
				status := http.StatusInternalServerError
				if svc.proxyEnabled {
					status = http.StatusBadGateway
				}
				return ErrorResponsef(status, "failed to verify referenced object %s at %s: %w", hrefStr, item.path, err)
			}
			if record == nil {
				return ErrorResponsef(http.StatusBadRequest, "referenced object %s at %s does not exist", hrefStr, item.path)
			}

		case strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://"):
			target, err := types.ParseRequestURL(hrefStr)
			if err != nil {
				return ErrorResponsef(http.StatusBadRequest, "invalid href URL at %s: %w", item.path, err)
			}
			exists, err := svc.checkURLExists(ctx, target)
			if err != nil {
				return ErrorResponsef(http.StatusBadGateway, "failed to verify referenced URL %s at %s: %w", hrefStr, item.path, err)
			}
			if !exists {
				return ErrorResponsef(http.StatusBadRequest, "referenced URL %s at %s does not exist", hrefStr, item.path)
			}

		default:
			return ErrorResponsef(http.StatusBadRequest, "unsupported href format at %s: %q (only urn:ngsi-ld:... URNs and http(s):// URLs are supported)", item.path, hrefStr)
		}
	}

	return nil
}
