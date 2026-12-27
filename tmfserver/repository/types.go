package repository

import (
	"encoding/json"
	"strings"
	"time"
)

// ValidationResult represents the result of validating a single object
type ValidationResult struct {
	ObjectID      string              `json:"object_id,omitempty"`
	Href          string              `json:"href,omitempty"`
	ObjectType    string              `json:"object_type,omitempty"`
	Valid         bool                `json:"valid"`
	Errors        []ValidationError   `json:"errors,omitempty"`
	Warnings      []ValidationWarning `json:"warnings,omitempty"`
	WarningsFixed []ValidationWarning `json:"warnings_fixed,omitempty"`
	Timestamp     time.Time           `json:"-"`
}

// HasMessages reports whether the validation result contains any errors, warnings, or fixed warnings.
func (v *ValidationResult) HasMessages() bool {
	if v == nil {
		return false
	}
	return len(v.Errors) > 0 || len(v.Warnings) > 0 || len(v.WarningsFixed) > 0
}

func (v *ValidationResult) AddError(e ValidationError) {
	v.Errors = append(v.Errors, e)
}

func (v *ValidationResult) AddWarning(w ValidationWarning) {
	v.Warnings = append(v.Warnings, w)
}

func (v *ValidationResult) AddWarningFixed(w ValidationWarning) {
	v.WarningsFixed = append(v.WarningsFixed, w)
}

func (v *ValidationResult) IsValid() bool {
	return len(v.Errors) == 0
}

// ValidationError represents a validation error
type ValidationError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
	Code    string `json:"code"`
}

// ValidationWarning represents a validation warning
type ValidationWarning struct {
	Field   string `json:"field"`
	Message string `json:"message"`
	Code    string `json:"code"`
}

func (vr *ValidationResult) String() string {
	var buf strings.Builder
	buf.WriteString("ValidationError{")
	buf.WriteString("ObjectID=")
	buf.WriteString(vr.ObjectID)

	out, _ := json.Marshal(vr.Errors)

	buf.WriteString(string(out))
	buf.WriteString("}")
	return buf.String()
}
