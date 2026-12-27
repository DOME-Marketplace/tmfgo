package service

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/DOME-Marketplace/tmfgo/config"
	"github.com/DOME-Marketplace/tmfgo/internal/errl"
	repo "github.com/DOME-Marketplace/tmfgo/tmfserver/repository"
	"github.com/DOME-Marketplace/tmfgo/types"
)

// DisplayOptions configures DisplayDiagValidations.
type DisplayOptions struct {
	Resource string // Optional resource type filter (case-insensitive)
	ShowAll  bool   // When true, also include valid objects with no validation messages
}

// DisplayEntry represents one object's validation output for diag display.
type DisplayEntry struct {
	ID         string
	Type       string
	Validation *repo.ValidationResult
	ParseErr   string
}

// DisplayReport aggregates the validation records read from a diagnostic SQLite database.
type DisplayReport struct {
	DBPath            string
	ResourceFilter    string
	TotalScanned      int
	WithErrors        int
	WithWarnings      int
	WithWarningsFixed int
	Clean             int
	MissingValidation int
	Entries           []DisplayEntry
}

type diagValidationEnvelope struct {
	Validation *repo.ValidationResult `json:"_validation"`
}

// DisplayDiagValidations reads objects strictly from db and extracts their stored
// _validation results without re-validating via ToTMFObjectMap (which rejects invalid objects).
func DisplayDiagValidations(db *repo.DBService, opts DisplayOptions) (*DisplayReport, error) {
	if db == nil {
		return nil, errl.Errorf("database service is nil")
	}

	filterName := strings.TrimSpace(opts.Resource)
	if filterName != "" {
		if resDef := config.ResourceDefinition(filterName); resDef != nil {
			filterName = resDef.Name
		}
	}

	// Query all rows and filter in Go because BuildSelectFromParms uses case-sensitive
	// WHERE type = ?, whereas diagnostic databases may contain mixed-case legacy rows.
	records, _, err := db.ListObjects(&types.Request{}, nil)
	if err != nil {
		return nil, errl.Errorf("listing objects from diagnostic database: %w", err)
	}

	filtered := make([]repo.TMFRecord, 0, len(records))
	for _, rec := range records {
		if filterName != "" && !strings.EqualFold(rec.Type(), filterName) {
			continue
		}
		filtered = append(filtered, rec)
	}

	sort.Slice(filtered, func(i, j int) bool {
		ti := strings.ToLower(filtered[i].Type())
		tj := strings.ToLower(filtered[j].Type())
		if ti != tj {
			return ti < tj
		}
		return filtered[i].ID() < filtered[j].ID()
	})

	report := &DisplayReport{
		ResourceFilter: filterName,
		Entries:        make([]DisplayEntry, 0),
	}

	for _, rec := range filtered {
		report.TotalScanned++

		var envelope diagValidationEnvelope
		if err := json.Unmarshal(rec.Content(), &envelope); err != nil {
			report.MissingValidation++
			report.Entries = append(report.Entries, DisplayEntry{
				ID:       rec.ID(),
				Type:     rec.Type(),
				ParseErr: err.Error(),
			})
			continue
		}

		v := envelope.Validation
		if v == nil {
			report.MissingValidation++
			report.Entries = append(report.Entries, DisplayEntry{
				ID:   rec.ID(),
				Type: rec.Type(),
			})
			continue
		}

		if len(v.Errors) > 0 {
			report.WithErrors++
		}
		if len(v.Warnings) > 0 {
			report.WithWarnings++
		}
		if len(v.WarningsFixed) > 0 {
			report.WithWarningsFixed++
		}
		if !v.HasMessages() {
			report.Clean++
		}

		if opts.ShowAll || v.HasMessages() {
			report.Entries = append(report.Entries, DisplayEntry{
				ID:         rec.ID(),
				Type:       rec.Type(),
				Validation: v,
			})
		}
	}

	return report, nil
}

// Format renders the validation report as human-readable text.
func (r *DisplayReport) Format() string {
	var b strings.Builder

	fmt.Fprintf(&b, "Diagnostic validation report\n")
	if r.DBPath != "" {
		fmt.Fprintf(&b, "  Database : %s\n", r.DBPath)
	}
	if r.ResourceFilter != "" {
		fmt.Fprintf(&b, "  Resource : %s\n", r.ResourceFilter)
	}
	b.WriteByte('\n')

	for _, entry := range r.Entries {
		fmt.Fprintf(&b, "[%s] %s\n", entry.Type, entry.ID)
		switch {
		case entry.ParseErr != "":
			fmt.Fprintf(&b, "  [PARSE ERROR] %s\n", entry.ParseErr)
		case entry.Validation == nil:
			fmt.Fprintf(&b, "  [NO VALIDATION] object has no stored %s property\n", DiagValidationField)
		case !entry.Validation.HasMessages():
			fmt.Fprintf(&b, "  [OK] valid (no messages)\n")
		default:
			for _, e := range entry.Validation.Errors {
				writeValidationMessage(&b, "[ERROR]", e.Code, e.Field, e.Message)
			}
			for _, w := range entry.Validation.Warnings {
				writeValidationMessage(&b, "[WARN] ", w.Code, w.Field, w.Message)
			}
			for _, w := range entry.Validation.WarningsFixed {
				writeValidationMessage(&b, "[FIXED]", w.Code, w.Field, w.Message)
			}
		}
	}

	if len(r.Entries) > 0 {
		b.WriteByte('\n')
	}
	fmt.Fprintf(&b, "Scanned: %d | Displayed: %d | Errors: %d | Warnings: %d | Fixed: %d | Clean: %d | Missing validation: %d\n",
		r.TotalScanned, len(r.Entries), r.WithErrors, r.WithWarnings, r.WithWarningsFixed, r.Clean, r.MissingValidation)

	return b.String()
}

func writeValidationMessage(b *strings.Builder, level, code, field, message string) {
	if code != "" {
		fmt.Fprintf(b, "  %s %s %s: %s\n", level, code, field, message)
		return
	}
	fmt.Fprintf(b, "  %s %s: %s\n", level, field, message)
}
