package service

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/DOME-Marketplace/tmfgo/config"
	"github.com/DOME-Marketplace/tmfgo/internal/errl"
	repo "github.com/DOME-Marketplace/tmfgo/tmfserver/repository"
)

// DumpScope selects which TMF resource types DumpRemoteServer downloads.
type DumpScope string

const (
	DumpAll     DumpScope = "all"
	DumpPublic  DumpScope = "public"
	DumpPrivate DumpScope = "private"
)

// DiagValidationField is the top-level JSON property name used by diag dump
// to store the object's repository.ValidationResult inside the diagnostic database.
const DiagValidationField = "_validation"

// DumpOptions configures DumpRemoteServer.
type DumpOptions struct {
	Scope DumpScope
}

// ResourceDumpStats holds per-resource counters for a diagnostic dump run.
type ResourceDumpStats struct {
	Resource    string
	Public      bool
	Fetched     int
	Created     int
	Updated     int
	Unchanged   int
	Dupes       int
	Invalid     int
	Unseen      int
	StoreErrors int
	Err         string
}

// DumpSummary aggregates per-resource results from DumpRemoteServer.
type DumpSummary struct {
	DBPath       string
	RemoteServer string
	Scope        DumpScope
	StartedAt    time.Time
	Duration     time.Duration
	Resources    []ResourceDumpStats
}

// DiagDBPath computes the diagnostic SQLite path (data/diag.<domain>.db)
// derived from cfg.Dbname's directory and cfg.RemoteTMFServer's hostname.
func DiagDBPath(cfg *config.Config) (string, error) {
	if cfg == nil {
		return "", errl.Errorf("configuration is nil")
	}
	if cfg.RemoteTMFServer.IsZero() {
		return "", errl.Errorf("remoteTMFServer is not configured")
	}
	domain := cfg.RemoteTMFServer.Hostname()
	if domain == "" {
		return "", errl.Errorf("remoteTMFServer has empty hostname: %s", cfg.RemoteTMFServer.String())
	}

	dir := "data"
	if cfg.Dbname != "" && cfg.Dbname != ":memory:" {
		dir = filepath.Dir(cfg.Dbname)
	}

	path := filepath.Join(dir, fmt.Sprintf("diag.%s.db", domain))
	if cfg.Dbname != "" && filepath.Clean(path) == filepath.Clean(cfg.Dbname) {
		return "", errl.Errorf("diagnostic database path %q must not match configured dbname %q", path, cfg.Dbname)
	}
	return path, nil
}

// DumpRemoteServer downloads all objects matching opts.Scope from client into db.
// Every retrieved object (including objects failing Validate) is stored in db.
// Unchanged objects have updated_at touched so objects absent upstream can be counted via Unseen.
func DumpRemoteServer(ctx context.Context, client *TMFClient, db *repo.DBService, opts DumpOptions) (*DumpSummary, error) {
	if client == nil {
		return nil, errl.Errorf("TMF client is nil")
	}
	if db == nil {
		return nil, errl.Errorf("database service is nil")
	}

	scope := opts.Scope
	if scope == "" {
		scope = DumpAll
	}
	if scope != DumpAll && scope != DumpPublic && scope != DumpPrivate {
		return nil, errl.Errorf("invalid dump scope %q", scope)
	}

	var resources []*config.Resource
	for _, res := range config.TMFResources() {
		switch scope {
		case DumpPublic:
			if !res.Public {
				continue
			}
		case DumpPrivate:
			if res.Public {
				continue
			}
		}
		resources = append(resources, res)
	}
	sort.Slice(resources, func(i, j int) bool {
		return resources[i].Name < resources[j].Name
	})

	startedAt := time.Now()
	dumpStart := startedAt.Unix()
	headers := map[string]string{
		"Accept": "application/json",
	}
	pageSize := client.PageSize()
	if pageSize <= 0 {
		pageSize = 100
	}

	summary := &DumpSummary{
		Scope:     scope,
		StartedAt: startedAt,
		Resources: make([]ResourceDumpStats, 0, len(resources)),
	}

	for _, res := range resources {
		stats := ResourceDumpStats{
			Resource: res.Name,
			Public:   res.Public,
		}

		req := &Request{
			Method:       http.MethodGet,
			Action:       ActionLIST,
			APIfamily:    res.ApiFamily,
			APIVersion:   "v4",
			ResourceName: res.Name,
		}

		slog.Info("diag dump: fetching resource", slog.String("resource", res.Name), slog.Bool("public", res.Public))

		fetchFailed := false
		seen := make(map[string]struct{})
		queryParams := url.Values{"sort": {"id"}}
		pageOffset := 0
		for {
			page, _, err := client.TMFGetList(ctx, res.Name, queryParams, pageSize, pageOffset, headers, nil, false)
			if err != nil {
				slog.Warn("diag dump: failed to fetch resource", slog.String("resource", res.Name), slog.Int("offset", pageOffset), slog.Any("error", err))
				stats.Err = err.Error()
				fetchFailed = true
				break
			}
			if len(page) == 0 {
				break
			}

			for _, obj := range page {
				stats.Fetched++

				validation := obj.Validate(res.Name)
				obj[DiagValidationField] = validation

				rec := obj.ToTMFRecord(res.Name)
				rec.SetType(res.Name)
				if rec.ID() == "" {
					prefix := rec.ContentHash()
					if len(prefix) > 16 {
						prefix = prefix[:16]
					}
					rec.SetID("__missing_id__:" + prefix)
					slog.Warn("diag dump: object missing id, assigning synthetic id", slog.String("resource", res.Name), slog.String("id", rec.ID()))
				}

				key := rec.ID() + "\x00" + rec.Type()
				if _, exists := seen[key]; exists {
					stats.Dupes++
					slog.Debug("diag dump: duplicate object across pages", slog.String("resource", res.Name), slog.String("id", rec.ID()), slog.Int("offset", pageOffset), slog.Int("limit", pageSize))
					continue
				}
				seen[key] = struct{}{}

				if !validation.IsValid() {
					stats.Invalid++
				}

				status, err := db.UpsertObjectWithStatus(req, rec)
				if err != nil {
					stats.StoreErrors++
					slog.Error("diag dump: failed to store object", slog.String("resource", res.Name), slog.String("id", rec.ID()), slog.Any("error", err))
					continue
				}

				switch status {
				case repo.UpsertCreated:
					stats.Created++
				case repo.UpsertUpdated:
					stats.Updated++
				case repo.UpsertUnchanged:
					stats.Unchanged++
				}
			}

			pageOffset += pageSize
		}

		if !fetchFailed {
			unseen, err := db.CountObjectsUpdatedBefore(res.Name, dumpStart)
			if err != nil {
				slog.Warn("diag dump: failed to count unseen objects", slog.String("resource", res.Name), slog.Any("error", err))
			} else {
				stats.Unseen = unseen
			}
		}

		summary.Resources = append(summary.Resources, stats)
	}

	summary.Duration = time.Since(startedAt)
	return summary, nil
}

// FormatTable renders a human-readable summary table of the dump run.
func (s *DumpSummary) FormatTable() string {
	var b strings.Builder

	fmt.Fprintf(&b, "Diagnostic dump summary\n")
	if s.RemoteServer != "" {
		fmt.Fprintf(&b, "  Remote server : %s\n", s.RemoteServer)
	}
	if s.DBPath != "" {
		fmt.Fprintf(&b, "  Database      : %s\n", s.DBPath)
	}
	fmt.Fprintf(&b, "  Scope         : %s\n", s.Scope)
	fmt.Fprintf(&b, "  Duration      : %s\n\n", s.Duration.Round(time.Millisecond))

	const line = "---------------------------------------------------------------------------------------------------------\n"
	fmt.Fprintf(&b, "%-26s %-6s %7s %7s %7s %9s %5s %7s %6s %7s %s\n",
		"RESOURCE", "VIS", "FETCHED", "CREATED", "UPDATED", "UNCHANGED", "DUPES", "INVALID", "UNSEEN", "ERRS", "FETCH ERROR")
	b.WriteString(line)

	var total ResourceDumpStats
	for _, r := range s.Resources {
		vis := "priv"
		if r.Public {
			vis = "pub"
		}
		errText := r.Err
		if len(errText) > 40 {
			errText = errText[:37] + "..."
		}
		fmt.Fprintf(&b, "%-26s %-6s %7d %7d %7d %9d %5d %7d %6d %7d %s\n",
			r.Resource, vis, r.Fetched, r.Created, r.Updated, r.Unchanged, r.Dupes, r.Invalid, r.Unseen, r.StoreErrors, errText)

		total.Fetched += r.Fetched
		total.Created += r.Created
		total.Updated += r.Updated
		total.Unchanged += r.Unchanged
		total.Dupes += r.Dupes
		total.Invalid += r.Invalid
		total.Unseen += r.Unseen
		total.StoreErrors += r.StoreErrors
	}

	b.WriteString(line)
	fmt.Fprintf(&b, "%-26s %-6s %7d %7d %7d %9d %5d %7d %6d %7d\n",
		"TOTAL", "", total.Fetched, total.Created, total.Updated, total.Unchanged, total.Dupes, total.Invalid, total.Unseen, total.StoreErrors)

	return b.String()
}
