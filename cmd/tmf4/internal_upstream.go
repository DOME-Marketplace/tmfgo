package main

import (
	"bufio"
	"fmt"
	"maps"
	"net"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/DOME-Marketplace/tmfgo/config"
	"github.com/DOME-Marketplace/tmfgo/types"
	"github.com/goccy/go-yaml"
)

type k8sConfigMap struct {
	Data map[string]string `yaml:"data"`
}

// ParseCaddyConfigMapFile extracts apiFamily -> UpstreamEntry from the Caddyfile(s)
// inside a Kubernetes ConfigMap YAML for the given targetHost section.
func ParseCaddyConfigMapFile(filename, targetHost, apiVersion string) (config.UpstreamEntries, error) {
	raw, err := os.ReadFile(filename)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", filename, err)
	}

	return ParseCaddyConfigMap(raw, targetHost, apiVersion)
}

// ParseCaddyConfigMap extracts apiFamily -> UpstreamEntry from the Caddyfile(s)
// inside a Kubernetes ConfigMap YAML for the given targetHost section.
func ParseCaddyConfigMap(raw []byte, targetHost, apiVersion string) (config.UpstreamEntries, error) {
	var cm k8sConfigMap
	if err := yaml.Unmarshal(raw, &cm); err != nil {
		return nil, fmt.Errorf("unmarshaling configmap yaml: %w", err)
	}

	result := make(config.UpstreamEntries)
	for _, key := range slices.Sorted(maps.Keys(cm.Data)) {
		entries, err := parseCaddyHostHandles(cm.Data[key], targetHost, apiVersion)
		if err != nil {
			return nil, err
		}
		maps.Copy(result, entries)
	}

	if len(result) == 0 {
		return nil, fmt.Errorf("no upstream entries found for host %q", targetHost)
	}

	return result, nil
}

func parseCaddyHostHandles(caddyfile, targetHost, apiVersion string) (config.UpstreamEntries, error) {
	handles := make(config.UpstreamEntries)

	scanner := bufio.NewScanner(strings.NewReader(caddyfile))
	depth := 0
	inTargetHost := false
	currentHandle := ""
	ver := strings.TrimPrefix(apiVersion, "/")

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if idx := indexInlineComment(line); idx != -1 {
			line = strings.TrimSpace(line[:idx])
		}

		// Entering a top-level host block (depth 0 -> 1)
		if depth == 0 && strings.HasSuffix(line, "{") {
			header := strings.TrimSuffix(line, "{")
			for h := range strings.FieldsFuncSeq(header, func(r rune) bool {
				return r == ',' || unicode.IsSpace(r)
			}) {
				if h == targetHost {
					inTargetHost = true
					break
				}
			}
		}

		// Entering a "handle <path> {" block inside the target host (depth 1 -> 2)
		if inTargetHost && depth == 1 && strings.HasSuffix(line, "{") {
			header := strings.TrimSpace(strings.TrimSuffix(line, "{"))
			parts := strings.Fields(header)
			if len(parts) >= 2 && parts[0] == "handle" {
				currentHandle = parts[1]
			}
		}

		// Reading "reverse_proxy <upstream>" inside a handle block (depth 2)
		if inTargetHost && depth == 2 && currentHandle != "" {
			fields := strings.Fields(line)
			if len(fields) >= 2 && fields[0] == "reverse_proxy" {
				target := strings.TrimSuffix(fields[1], "{")
				host, port, err := parseHostPort(target)
				if err != nil {
					return nil, fmt.Errorf("parsing reverse_proxy %q for %q: %w", target, currentHandle, err)
				}

				if !strings.HasPrefix(currentHandle, "/tmf-api/") {
					return nil, fmt.Errorf("invalid handle %q: does not start with /tmf-api/", currentHandle)
				}
				handlePath := strings.TrimSuffix(currentHandle, "/*")
				handlePath = strings.TrimSuffix(handlePath, "*")

				apiFamily := strings.TrimPrefix(handlePath, "/tmf-api/")
				if apiFamily == "" {
					return nil, fmt.Errorf("invalid handle %q: empty apiFamily", currentHandle)
				}

				entryPath := handlePath
				if ver != "" && !strings.HasSuffix(handlePath, "/"+ver) {
					entryPath = handlePath + "/" + ver
				}

				u, err := types.ParseBaseURL(fmt.Sprintf("http://%s:%d%s", host, port, entryPath))
				if err != nil {
					return nil, fmt.Errorf("invalid upstream URL for %q: %w", apiFamily, err)
				}
				handles[apiFamily] = config.UpstreamEntry{
					URL: u,
				}
			}
		}

		depth += strings.Count(line, "{") - strings.Count(line, "}")
		if depth < 2 {
			currentHandle = ""
		}
		if depth <= 0 {
			depth = 0
			inTargetHost = false
		}
	}

	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("scanning caddyfile: %w", err)
	}

	return handles, nil
}

func indexInlineComment(line string) int {
	prevSpace := false
	for i, r := range line {
		if r == '#' && prevSpace {
			return i
		}
		prevSpace = unicode.IsSpace(r)
	}
	return -1
}

func parseHostPort(target string) (string, int, error) {
	if strings.Contains(target, "://") {
		u, err := url.Parse(target)
		if err != nil {
			return "", 0, err
		}
		target = u.Host
	}

	host, portStr, err := net.SplitHostPort(target)
	if err != nil {
		return "", 0, err
	}

	port, err := strconv.Atoi(portStr)
	if err != nil {
		return "", 0, fmt.Errorf("invalid port %q: %w", portStr, err)
	}

	return host, port, nil
}
