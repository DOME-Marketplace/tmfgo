package harness

import (
	"bufio"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
)

var reportFileMu sync.Mutex

// IsVerbose reports whether verbose E2E diagnostic output is enabled via E2E_VERBOSE.
func IsVerbose() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("E2E_VERBOSE"))) {
	case "1", "true", "yes":
		return true
	default:
		return false
	}
}

// SummaryRecord represents a serialized CTK scenario summary for cross-package aggregation.
type SummaryRecord struct {
	Scenario string   `json:"scenario"`
	Mode     Mode     `json:"mode"`
	Total    int      `json:"total"`
	Passed   int      `json:"passed"`
	Failed   int      `json:"failed"`
	Failures []string `json:"failures,omitempty"`
}

// Scenario tracks CTK conformance steps and prints a summary report on test cleanup.
type Scenario struct {
	t        *testing.T
	name     string
	mode     Mode
	total    int
	passed   int
	failed   int
	failures []string
}

// NewScenario creates a Scenario reporter tied to t and registers PrintSummary via t.Cleanup.
func NewScenario(t *testing.T, name string, mode Mode) *Scenario {
	t.Helper()
	s := &Scenario{
		t:    t,
		name: name,
		mode: mode,
	}
	t.Cleanup(s.PrintSummary)
	return s
}

// Step records and executes a single CTK step. Failures fail the test without aborting later steps.
func (s *Scenario) Step(operation string, fn func(st *Step)) {
	s.t.Helper()
	s.runStep(operation, false, fn)
}

// RequireStep executes a prerequisite CTK step and aborts the scenario immediately if it fails.
func (s *Scenario) RequireStep(operation string, fn func(st *Step)) {
	s.t.Helper()
	s.runStep(operation, true, fn)
}

func (s *Scenario) runStep(operation string, fatal bool, fn func(st *Step)) {
	s.t.Helper()
	s.total++
	num := s.total
	st := &Step{
		num:       num,
		operation: operation,
	}
	fn(st)

	if len(st.issues) == 0 {
		s.passed++
		if IsVerbose() {
			s.t.Logf("[STEP %d] [%s] -> PASS", num, operation)
		}
		return
	}

	s.failed++
	var b strings.Builder
	fmt.Fprintf(&b, "[STEP %d] [%s] -> FAIL", num, operation)
	for _, issue := range st.issues {
		fmt.Fprintf(&b, "\n  - %s", issue)
	}
	msg := b.String()
	s.failures = append(s.failures, msg)
	s.t.Error(msg)
	if fatal {
		s.t.FailNow()
	}
}

// PrintSummary logs the CTK summary table for the scenario and appends it to E2E_REPORT_FILE if set.
func (s *Scenario) PrintSummary() {
	var b strings.Builder
	b.WriteString("\n+------------------------------------------------------------\n")
	fmt.Fprintf(&b, "| CTK Scenario : %s\n", s.name)
	fmt.Fprintf(&b, "| Mode         : %s\n", s.mode)
	fmt.Fprintf(&b, "| Total Steps  : %d | Passed: %d | Failed: %d\n", s.total, s.passed, s.failed)
	if len(s.failures) > 0 {
		b.WriteString("| Non-compliant assertions:\n")
		for _, f := range s.failures {
			for _, line := range strings.Split(f, "\n") {
				fmt.Fprintf(&b, "|   %s\n", line)
			}
		}
	}
	b.WriteString("+------------------------------------------------------------")
	s.t.Log(b.String())

	s.appendReportRecord()
}

func (s *Scenario) appendReportRecord() {
	reportPath := strings.TrimSpace(os.Getenv("E2E_REPORT_FILE"))
	if reportPath == "" {
		return
	}

	rec := SummaryRecord{
		Scenario: s.name,
		Mode:     s.mode,
		Total:    s.total,
		Passed:   s.passed,
		Failed:   s.failed,
		Failures: slices.Clone(s.failures),
	}
	line, err := json.Marshal(rec)
	if err != nil {
		s.t.Logf("warning: failed to marshal CTK summary record: %v", err)
		return
	}
	line = append(line, '\n')

	reportFileMu.Lock()
	defer reportFileMu.Unlock()

	f, err := os.OpenFile(reportPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		s.t.Logf("warning: failed to open E2E_REPORT_FILE %q: %v", reportPath, err)
		return
	}
	defer func() {
		if cerr := f.Close(); cerr != nil {
			s.t.Logf("warning: failed to close E2E_REPORT_FILE %q: %v", reportPath, cerr)
		}
	}()

	if _, err := f.Write(line); err != nil {
		s.t.Logf("warning: failed to write to E2E_REPORT_FILE %q: %v", reportPath, err)
	}
}

// ReadReportFile reads JSONL SummaryRecord entries from path.
// If path does not exist, it returns (nil, nil).
func ReadReportFile(path string) ([]SummaryRecord, error) {
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	defer f.Close()

	var records []SummaryRecord
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	lineNum := 0
	for scanner.Scan() {
		lineNum++
		text := strings.TrimSpace(scanner.Text())
		if text == "" {
			continue
		}
		var rec SummaryRecord
		if err := json.Unmarshal([]byte(text), &rec); err != nil {
			return nil, fmt.Errorf("parse report file %q line %d: %w", path, lineNum, err)
		}
		records = append(records, rec)
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("scan report file %q: %w", path, err)
	}
	return records, nil
}

// FormatConsolidatedSummary renders a sorted ASCII summary table and optional failures section.
func FormatConsolidatedSummary(records []SummaryRecord) string {
	var b strings.Builder
	if len(records) == 0 {
		b.WriteString("================================================================================\n")
		b.WriteString("CTK CONFORMANCE SUMMARY\n")
		b.WriteString("================================================================================\n")
		b.WriteString("No CTK scenarios were recorded.\n")
		b.WriteString("================================================================================\n")
		return b.String()
	}

	sorted := slices.Clone(records)
	slices.SortFunc(sorted, func(a, b SummaryRecord) int {
		if c := cmp.Compare(a.Mode, b.Mode); c != 0 {
			return c
		}
		return cmp.Compare(a.Scenario, b.Scenario)
	})

	scenarioWidth := 40
	modeWidth := 10
	for _, rec := range sorted {
		if l := len(rec.Scenario) + 2; l > scenarioWidth {
			scenarioWidth = l
		}
		if l := len(rec.Mode) + 2; l > modeWidth {
			modeWidth = l
		}
	}

	totalLabel := fmt.Sprintf("TOTAL (%d scenarios)", len(sorted))
	if l := len(totalLabel) + 2; l > scenarioWidth {
		scenarioWidth = l
	}

	// Columns: scenario + mode + "STEPS"(5) + 2 + "PASS"(4) + 2 + "FAIL"(4)
	tableWidth := scenarioWidth + modeWidth + 2 + 5 + 2 + 5 + 2 + 4
	eqLine := strings.Repeat("=", tableWidth)
	dashLine := strings.Repeat("-", tableWidth)

	b.WriteString(eqLine + "\n")
	b.WriteString("CTK CONFORMANCE SUMMARY\n")
	b.WriteString(eqLine + "\n")
	fmt.Fprintf(&b, "%-*s%-*s  %5s  %5s  %4s\n", scenarioWidth, "SCENARIO", modeWidth, "MODE", "STEPS", "PASS", "FAIL")
	b.WriteString(dashLine + "\n")

	var totalSteps, totalPassed, totalFailed int
	var failing []SummaryRecord
	for _, rec := range sorted {
		totalSteps += rec.Total
		totalPassed += rec.Passed
		totalFailed += rec.Failed
		fmt.Fprintf(&b, "%-*s%-*s  %5d  %5d  %4d\n",
			scenarioWidth, rec.Scenario,
			modeWidth, rec.Mode,
			rec.Total, rec.Passed, rec.Failed,
		)
		if rec.Failed > 0 || len(rec.Failures) > 0 {
			failing = append(failing, rec)
		}
	}

	b.WriteString(dashLine + "\n")
	fmt.Fprintf(&b, "%-*s%-*s  %5d  %5d  %4d\n",
		scenarioWidth, totalLabel,
		modeWidth, "",
		totalSteps, totalPassed, totalFailed,
	)
	b.WriteString(eqLine + "\n")

	if len(failing) > 0 {
		b.WriteString("\nFAILURES:\n")
		for _, rec := range failing {
			fmt.Fprintf(&b, "- %s [%s] (%d failed):\n", rec.Scenario, rec.Mode, rec.Failed)
			for _, f := range rec.Failures {
				for _, line := range strings.Split(f, "\n") {
					fmt.Fprintf(&b, "    %s\n", line)
				}
			}
		}
	}

	return b.String()
}

// Step collects assertions for a single CTK verification step.
type Step struct {
	num       int
	operation string
	issues    []string
}

func (st *Step) failf(format string, args ...any) {
	st.issues = append(st.issues, fmt.Sprintf(format, args...))
}

// NoError checks that err is nil.
func (st *Step) NoError(err error) bool {
	if err != nil {
		st.failf("unexpected error: %v", err)
		return false
	}
	return true
}

// Status checks that got equals want.
func (st *Step) Status(got, want int) bool {
	if got != want {
		st.failf("HTTP status: expected %d, got %d", want, got)
		return false
	}
	return true
}

// StatusIn checks that got matches one of wants.
func (st *Step) StatusIn(got int, wants ...int) bool {
	if !slices.Contains(wants, got) {
		st.failf("HTTP status: expected one of %v, got %d", wants, got)
		return false
	}
	return true
}

// Equal checks equality between expected and actual field values.
func (st *Step) Equal(field string, got, want any) bool {
	if got != want {
		st.failf("field %q: expected %v, got %v", field, want, got)
		return false
	}
	return true
}

// NonEmpty checks that a string field is non-empty.
func (st *Step) NonEmpty(field, val string) bool {
	if strings.TrimSpace(val) == "" {
		st.failf("field %q: expected non-empty value", field)
		return false
	}
	return true
}

// True checks that cond is true.
func (st *Step) True(desc string, cond bool) bool {
	if !cond {
		st.failf("assertion failed: %s", desc)
		return false
	}
	return true
}

// Fail records a custom assertion failure message.
func (st *Step) Fail(format string, args ...any) {
	st.failf(format, args...)
}
