package harness

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestIsVerbose(t *testing.T) {
	cases := []struct {
		val  string
		want bool
	}{
		{"", false},
		{"0", false},
		{"false", false},
		{"no", false},
		{"1", true},
		{"true", true},
		{"TRUE", true},
		{"yes", true},
		{"  Yes  ", true},
	}

	for _, tc := range cases {
		t.Run("val="+tc.val, func(t *testing.T) {
			t.Setenv("E2E_VERBOSE", tc.val)
			if got := IsVerbose(); got != tc.want {
				t.Errorf("IsVerbose() with E2E_VERBOSE=%q = %v, want %v", tc.val, got, tc.want)
			}
		})
	}
}

func TestReportFileRoundTrip(t *testing.T) {
	reportPath := filepath.Join(t.TempDir(), "ctk-report.jsonl")
	t.Setenv("E2E_REPORT_FILE", reportPath)

	s1 := &Scenario{
		t:    t,
		name: "Scenario A",
		mode: ModeStandalone,
	}
	s1.Step("create item", func(st *Step) {
		st.Equal("status", 201, 201)
	})
	s1.appendReportRecord()

	s2 := &Scenario{
		t:        t,
		name:     "Scenario B",
		mode:     ModeDOMEDev,
		total:    3,
		passed:   2,
		failed:   1,
		failures: []string{"[STEP 3] [delete item] -> FAIL\n  - HTTP status: expected 204, got 500"},
	}
	s2.appendReportRecord()

	records, err := ReadReportFile(reportPath)
	if err != nil {
		t.Fatalf("ReadReportFile() unexpected error: %v", err)
	}
	if len(records) != 2 {
		t.Fatalf("got %d records, want 2", len(records))
	}

	if records[0].Scenario != "Scenario A" || records[0].Mode != ModeStandalone || records[0].Total != 1 || records[0].Passed != 1 || records[0].Failed != 0 {
		t.Errorf("unexpected record[0]: %+v", records[0])
	}
	if records[1].Scenario != "Scenario B" || records[1].Mode != ModeDOMEDev || records[1].Total != 3 || records[1].Passed != 2 || records[1].Failed != 1 || len(records[1].Failures) != 1 {
		t.Errorf("unexpected record[1]: %+v", records[1])
	}

	missing, err := ReadReportFile(filepath.Join(t.TempDir(), "does-not-exist.jsonl"))
	if err != nil {
		t.Fatalf("ReadReportFile(missing) unexpected error: %v", err)
	}
	if missing != nil {
		t.Errorf("ReadReportFile(missing) = %v, want nil", missing)
	}
}

func TestFormatConsolidatedSummary(t *testing.T) {
	t.Run("empty", func(t *testing.T) {
		out := FormatConsolidatedSummary(nil)
		if !strings.Contains(out, "CTK CONFORMANCE SUMMARY") {
			t.Errorf("missing header in output:\n%s", out)
		}
		if !strings.Contains(out, "No CTK scenarios were recorded.") {
			t.Errorf("missing empty message in output:\n%s", out)
		}
	})

	t.Run("sorted with totals", func(t *testing.T) {
		records := []SummaryRecord{
			{Scenario: "Zeta", Mode: ModeStandalone, Total: 10, Passed: 10, Failed: 0},
			{Scenario: "Alpha", Mode: ModeDOMEDev, Total: 5, Passed: 5, Failed: 0},
			{Scenario: "Beta", Mode: ModeStandalone, Total: 7, Passed: 7, Failed: 0},
		}
		out := FormatConsolidatedSummary(records)

		idxAlpha := strings.Index(out, "Alpha")
		idxBeta := strings.Index(out, "Beta")
		idxZeta := strings.Index(out, "Zeta")
		if idxAlpha == -1 || idxBeta == -1 || idxZeta == -1 {
			t.Fatalf("missing scenario names in output:\n%s", out)
		}
		if !(idxAlpha < idxBeta && idxBeta < idxZeta) {
			t.Errorf("expected order Alpha (dome_dev) < Beta (standalone) < Zeta (standalone), got:\n%s", out)
		}
		if !strings.Contains(out, "TOTAL (3 scenarios)") {
			t.Errorf("missing total row in output:\n%s", out)
		}
		if !strings.Contains(out, "22     22     0") {
			t.Errorf("missing summed counts (22, 22, 0) in output:\n%s", out)
		}
		if strings.Contains(out, "FAILURES:") {
			t.Errorf("unexpected FAILURES section for passing run:\n%s", out)
		}
	})

	t.Run("with failures", func(t *testing.T) {
		records := []SummaryRecord{
			{Scenario: "OK Scenario", Mode: ModeStandalone, Total: 4, Passed: 4, Failed: 0},
			{
				Scenario: "Broken Scenario",
				Mode:     ModeStandalone,
				Total:    3,
				Passed:   2,
				Failed:   1,
				Failures: []string{"[STEP 3] [GET /item] -> FAIL\n  - HTTP status: expected 200, got 403"},
			},
		}
		out := FormatConsolidatedSummary(records)

		if !strings.Contains(out, "FAILURES:") {
			t.Fatalf("expected FAILURES section in output:\n%s", out)
		}
		if !strings.Contains(out, "Broken Scenario [standalone] (1 failed):") {
			t.Errorf("missing failing scenario header in output:\n%s", out)
		}
		if !strings.Contains(out, "HTTP status: expected 200, got 403") {
			t.Errorf("missing failure detail in output:\n%s", out)
		}
	})
}
