package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/DOME-Marketplace/tmfgo/config"
	repo "github.com/DOME-Marketplace/tmfgo/tmfserver/repository"
	"github.com/DOME-Marketplace/tmfgo/types"
	_ "github.com/mattn/go-sqlite3"
)

func TestDiagDBPath(t *testing.T) {
	t.Run("derives path from dbname dir and remote hostname", func(t *testing.T) {
		cfg := &config.Config{
			Dbname:          "data/tmf.lcl.db",
			RemoteTMFServer: types.MustParseBaseURL("https://tmf.dome-marketplace-dev2.org:8443"),
		}
		got, err := DiagDBPath(cfg)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := filepath.Join("data", "diag.tmf.dome-marketplace-dev2.org.db")
		if got != want {
			t.Errorf("DiagDBPath() = %q, want %q", got, want)
		}
	})

	t.Run("defaults to data dir when dbname is memory or empty", func(t *testing.T) {
		for _, dbname := range []string{"", ":memory:"} {
			cfg := &config.Config{
				Dbname:          dbname,
				RemoteTMFServer: types.MustParseBaseURL("https://example.org"),
			}
			got, err := DiagDBPath(cfg)
			if err != nil {
				t.Fatalf("dbname=%q unexpected error: %v", dbname, err)
			}
			want := filepath.Join("data", "diag.example.org.db")
			if got != want {
				t.Errorf("dbname=%q DiagDBPath() = %q, want %q", dbname, got, want)
			}
		}
	})

	t.Run("errors when remoteTMFServer is empty", func(t *testing.T) {
		cfg := &config.Config{Dbname: "data/tmf.lcl.db"}
		if _, err := DiagDBPath(cfg); err == nil {
			t.Fatalf("expected error for empty remoteTMFServer")
		}
	})

	t.Run("errors if computed path collides with dbname", func(t *testing.T) {
		cfg := &config.Config{
			Dbname:          filepath.Join("data", "diag.example.org.db"),
			RemoteTMFServer: types.MustParseBaseURL("https://example.org"),
		}
		if _, err := DiagDBPath(cfg); err == nil {
			t.Fatalf("expected error when diag db collides with dbname")
		}
	})
}

func TestDumpRemoteServer(t *testing.T) {
	var (
		mu       sync.Mutex
		datasets = map[string][]string{}
		failPath = ""
		seenPath = map[string]int{}
	)

	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("sort") != "id" {
			t.Errorf("expected sort=id query param on %s, got %q", r.URL.Path, r.URL.Query().Get("sort"))
		}
		mu.Lock()
		seenPath[r.URL.Path]++
		fp := failPath
		items := append([]string(nil), datasets[r.URL.Path]...)
		mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		if fp != "" && r.URL.Path == fp {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"code":"500","reason":"boom"}`))
			return
		}
		if r.URL.Query().Get("offset") != "0" && r.URL.Query().Get("offset") != "" {
			w.Header().Set("X-Total-Count", "0")
			_, _ = w.Write([]byte(`[]`))
			return
		}
		w.Header().Set("X-Total-Count", "0")
		_, _ = w.Write([]byte("[" + strings.Join(items, ",") + "]"))
	}))
	defer remote.Close()

	client, err := NewClient(&TMFClientConfig{
		BaseURL: types.MustParseBaseURL(remote.URL),
		Timeout: 5,
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}

	dbPath := filepath.Join(t.TempDir(), "diag.test.db")
	db, err := repo.NewDBService(dbPath, "VATES-TEST")
	if err != nil {
		t.Fatalf("NewDBService: %v", err)
	}
	defer func() { _ = db.Close() }()

	findStats := func(s *DumpSummary, resource string) ResourceDumpStats {
		t.Helper()
		for _, r := range s.Resources {
			if r.Resource == resource {
				return r
			}
		}
		t.Fatalf("resource %q not found in summary", resource)
		return ResourceDumpStats{}
	}

	const (
		orgValidID     = "urn:ngsi-ld:organization:org-valid"
		orgNoHrefID    = "urn:ngsi-ld:organization:org-no-href"
		orgWrongCaseID = "urn:ngsi-ld:organization:org-wrong-case"
		orgNoTypeID    = "urn:ngsi-ld:organization:org-no-type"
		orgBadTypeID   = "urn:ngsi-ld:organization:org-bad-type"
		agreementID    = "urn:ngsi-ld:agreement:agr-1"
		orgPath        = "/tmf-api/party/v4/organization"
		agreementPath  = "/tmf-api/agreementManagement/v4/agreement"
	)

	// Run 1: DumpPublic stores valid AND invalid objects (including missing href, mismatched @type, and missing id),
	// silently normalizes wrong-case and missing @type from NGSI-LD URN id with zero warnings_fixed,
	// and skips private resources.
	mu.Lock()
	datasets[orgPath] = []string{
		`{"@type":"organization","id":"` + orgValidID + `","href":"` + orgValidID + `","tradingName":"Valid Org","lastUpdate":"2026-01-01T00:00:00Z"}`,
		`{"@type":"organization","id":"` + orgNoHrefID + `","tradingName":"Missing Href"}`,
		`{"@type":"Organization","id":"` + orgWrongCaseID + `","href":"` + orgWrongCaseID + `","tradingName":"Wrong Case Type"}`,
		`{"id":"` + orgNoTypeID + `","href":"` + orgNoTypeID + `","tradingName":"No Type"}`,
		`{"@type":"category","id":"` + orgBadTypeID + `","href":"` + orgBadTypeID + `","tradingName":"Bad Type"}`,
		`{"@type":"organization","tradingName":"Missing ID"}`,
	}
	datasets[agreementPath] = []string{
		`{"@type":"agreement","id":"` + agreementID + `","href":"` + agreementID + `","name":"Priv Agreement"}`,
	}
	seenPath = map[string]int{}
	mu.Unlock()

	s1, err := DumpRemoteServer(context.Background(), client, db, DumpOptions{Scope: DumpPublic})
	if err != nil {
		t.Fatalf("DumpPublic run 1: %v", err)
	}
	orgStats1 := findStats(s1, config.Organization)
	if orgStats1.Fetched != 6 || orgStats1.Created != 6 || orgStats1.Invalid != 3 || orgStats1.StoreErrors != 0 {
		t.Errorf("unexpected org stats run 1: %+v", orgStats1)
	}
	mu.Lock()
	if seenPath[agreementPath] != 0 {
		t.Errorf("DumpPublic must not query private agreement path, got %d calls", seenPath[agreementPath])
	}
	mu.Unlock()

	// Helper to decode stored _validation from a record without calling ToTMFObjectMap.
	readStoredValidation := func(id, resType string) (*repo.ValidationResult, map[string]any) {
		t.Helper()
		rec, err := db.GetObject(nil, id, resType)
		if err != nil || rec == nil {
			t.Fatalf("GetObject %s/%s: rec=%v err=%v", resType, id, rec, err)
		}
		var raw map[string]any
		if err := json.Unmarshal(rec.Content(), &raw); err != nil {
			t.Fatalf("unmarshal raw %s/%s: %v", resType, id, err)
		}
		var env struct {
			Validation *repo.ValidationResult `json:"_validation"`
		}
		if err := json.Unmarshal(rec.Content(), &env); err != nil {
			t.Fatalf("unmarshal %s/%s: %v", resType, id, err)
		}
		if env.Validation == nil {
			t.Fatalf("expected stored _validation for %s/%s", resType, id)
		}
		return env.Validation, raw
	}

	validV, _ := readStoredValidation(orgValidID, config.Organization)
	if !validV.Valid || validV.ObjectID != orgValidID || validV.Href != orgValidID || validV.ObjectType != config.Organization || validV.HasMessages() {
		t.Errorf("unexpected _validation for org-valid: %+v", validV)
	}

	invalidV, _ := readStoredValidation(orgNoHrefID, config.Organization)
	if invalidV.Valid || len(invalidV.Errors) != 1 || invalidV.Errors[0].Field != "href" || invalidV.Errors[0].Code != "MISSING_REQUIRED_FIELD" {
		t.Errorf("unexpected _validation for org-no-href: %+v", invalidV)
	}

	wrongCaseV, wrongCaseRaw := readStoredValidation(orgWrongCaseID, config.Organization)
	if !wrongCaseV.Valid || wrongCaseV.HasMessages() || wrongCaseRaw["@type"] != config.Organization {
		t.Errorf("expected silent normalization for org-wrong-case: validation=%+v @type=%v", wrongCaseV, wrongCaseRaw["@type"])
	}

	noTypeV, noTypeRaw := readStoredValidation(orgNoTypeID, config.Organization)
	if !noTypeV.Valid || noTypeV.HasMessages() || noTypeRaw["@type"] != config.Organization {
		t.Errorf("expected silent normalization for org-no-type: validation=%+v @type=%v", noTypeV, noTypeRaw["@type"])
	}

	badTypeV, badTypeRaw := readStoredValidation(orgBadTypeID, config.Organization)
	if badTypeV.Valid || len(badTypeV.Errors) != 1 || badTypeV.Errors[0].Field != "@type" || badTypeV.Errors[0].Code != "MISSING_INVALID_VALUE" {
		t.Errorf("unexpected _validation for org-bad-type: %+v", badTypeV)
	}
	if badTypeRaw["@type"] != "category" {
		t.Errorf("expected conflicting @type preserved for diagnostics, got %v", badTypeRaw["@type"])
	}

	// Backdate updated_at on all rows so run 2 can verify unchanged objects are touched and vanished ones are unseen.
	rawDB, err := sql.Open("sqlite3", "file:"+dbPath)
	if err != nil {
		t.Fatalf("open raw sqlite: %v", err)
	}
	defer func() { _ = rawDB.Close() }()
	const oldTS int64 = 1000
	if _, err := rawDB.Exec(`UPDATE tmf_object SET updated_at = ?`, oldTS); err != nil {
		t.Fatalf("backdate updated_at: %v", err)
	}

	// Ensure dumpStart is strictly greater than oldTS.
	time.Sleep(10 * time.Millisecond)

	// Run 2: org-valid has reordered JSON (Unchanged, updated_at touched),
	// org-wrong-case and org-no-type are identical (Unchanged — proves @type normalization and _validation hash are deterministic),
	// org-no-href is modified (Updated), org-bad-type and missing-id vanished (Unseen: 2).
	mu.Lock()
	datasets[orgPath] = []string{
		`{ "lastUpdate": "2026-01-01T00:00:00Z", "tradingName": "Valid Org", "href": "` + orgValidID + `", "id": "` + orgValidID + `", "@type": "organization" }`,
		`{"@type":"Organization","id":"` + orgWrongCaseID + `","href":"` + orgWrongCaseID + `","tradingName":"Wrong Case Type"}`,
		`{"id":"` + orgNoTypeID + `","href":"` + orgNoTypeID + `","tradingName":"No Type"}`,
		`{"@type":"organization","id":"` + orgNoHrefID + `","href":"` + orgNoHrefID + `","tradingName":"Now Has Href"}`,
	}
	mu.Unlock()

	s2, err := DumpRemoteServer(context.Background(), client, db, DumpOptions{Scope: DumpPublic})
	if err != nil {
		t.Fatalf("DumpPublic run 2: %v", err)
	}
	orgStats2 := findStats(s2, config.Organization)
	if orgStats2.Fetched != 4 || orgStats2.Unchanged != 3 || orgStats2.Updated != 1 || orgStats2.Unseen != 2 || orgStats2.Invalid != 0 {
		t.Errorf("unexpected org stats run 2: %+v", orgStats2)
	}

	// Verify unchanged org's updated_at was touched.
	validRec, err := db.GetObject(nil, orgValidID, config.Organization)
	if err != nil || validRec == nil {
		t.Fatalf("GetObject org-valid: rec=%v err=%v", validRec, err)
	}
	if validRec.UpdatedAt() <= oldTS {
		t.Errorf("expected org-valid updated_at > %d, got %d", oldTS, validRec.UpdatedAt())
	}

	// Verify vanished synthetic-ID row is still stored with oldTS.
	var synthCount int
	if err := rawDB.QueryRow(`SELECT COUNT(*) FROM tmf_object WHERE id LIKE '__missing_id__:%' AND updated_at = ?`, oldTS).Scan(&synthCount); err != nil {
		t.Fatalf("query synthetic id row: %v", err)
	}
	if synthCount != 1 {
		t.Errorf("expected 1 vanished synthetic-ID row with old updated_at, got %d", synthCount)
	}

	// Verify modified org has updated content & hash.
	modRec, err := db.GetObject(nil, orgNoHrefID, config.Organization)
	if err != nil || modRec == nil {
		t.Fatalf("GetObject org-no-href: rec=%v err=%v", modRec, err)
	}
	var m map[string]any
	if err := json.Unmarshal(modRec.Content(), &m); err != nil {
		t.Fatalf("unmarshal org-no-href: %v", err)
	}
	if m["tradingName"] != "Now Has Href" {
		t.Errorf("expected updated tradingName, got %v", m["tradingName"])
	}

	// Run 3: DumpPrivate fetches only private resources.
	mu.Lock()
	seenPath = map[string]int{}
	mu.Unlock()

	s3, err := DumpRemoteServer(context.Background(), client, db, DumpOptions{Scope: DumpPrivate})
	if err != nil {
		t.Fatalf("DumpPrivate: %v", err)
	}
	agrStats3 := findStats(s3, "agreement")
	if agrStats3.Fetched != 1 || agrStats3.Created != 1 {
		t.Errorf("unexpected agreement stats: %+v", agrStats3)
	}
	mu.Lock()
	if seenPath[orgPath] != 0 {
		t.Errorf("DumpPrivate must not query public organization path, got %d calls", seenPath[orgPath])
	}
	mu.Unlock()

	// Run 4: DumpAll fetches both and continues when one resource returns 500.
	mu.Lock()
	failPath = orgPath
	mu.Unlock()

	s4, err := DumpRemoteServer(context.Background(), client, db, DumpOptions{Scope: DumpAll})
	if err != nil {
		t.Fatalf("DumpAll with 500 error: %v", err)
	}
	if orgStats4 := findStats(s4, config.Organization); orgStats4.Err == "" {
		t.Errorf("expected fetch error recorded for %s", config.Organization)
	}
	if agrStats4 := findStats(s4, "agreement"); agrStats4.Unchanged != 1 || agrStats4.Err != "" {
		t.Errorf("expected DumpAll to continue to agreement, got %+v", agrStats4)
	}
	table := s4.FormatTable()
	if !strings.Contains(table, "DUPES") || !strings.Contains(table, "TOTAL") || !strings.Contains(table, "organization") || !strings.Contains(table, "agreement") {
		t.Errorf("unexpected summary table output:\n%s", table)
	}
}

func TestDumpRemoteServer_CountsPageDuplicates(t *testing.T) {
	const catPath = "/tmf-api/productCatalogManagement/v4/category"

	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path != catPath {
			w.Header().Set("X-Total-Count", "0")
			_, _ = w.Write([]byte(`[]`))
			return
		}
		switch r.URL.Query().Get("offset") {
		case "0":
			w.Header().Set("X-Total-Count", "4")
			_, _ = w.Write([]byte(`[
				{"@type":"category","id":"urn:ngsi-ld:category:cat-1","href":"urn:ngsi-ld:category:cat-1","name":"One"},
				{"@type":"category","id":"urn:ngsi-ld:category:cat-2","href":"urn:ngsi-ld:category:cat-2","name":"Two"}
			]`))
		case "2":
			// cat-2 repeats across the page boundary.
			w.Header().Set("X-Total-Count", "4")
			_, _ = w.Write([]byte(`[
				{"@type":"category","id":"urn:ngsi-ld:category:cat-2","href":"urn:ngsi-ld:category:cat-2","name":"Two"},
				{"@type":"category","id":"urn:ngsi-ld:category:cat-3","href":"urn:ngsi-ld:category:cat-3","name":"Three"}
			]`))
		default:
			w.Header().Set("X-Total-Count", "0")
			_, _ = w.Write([]byte(`[]`))
		}
	}))
	defer remote.Close()

	client, err := NewClient(&TMFClientConfig{
		BaseURL:  types.MustParseBaseURL(remote.URL),
		Timeout:  5,
		PageSize: 2,
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}

	dbPath := filepath.Join(t.TempDir(), "diag.dupes.db")
	db, err := repo.NewDBService(dbPath, "VATES-TEST")
	if err != nil {
		t.Fatalf("NewDBService: %v", err)
	}
	defer func() { _ = db.Close() }()

	summary, err := DumpRemoteServer(context.Background(), client, db, DumpOptions{Scope: DumpPublic})
	if err != nil {
		t.Fatalf("DumpRemoteServer: %v", err)
	}

	var catStats ResourceDumpStats
	found := false
	for _, r := range summary.Resources {
		if r.Resource == config.Category {
			catStats = r
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("category stats not found")
	}
	if catStats.Fetched != 4 || catStats.Created != 3 || catStats.Dupes != 1 || catStats.Unchanged != 0 || catStats.Updated != 0 {
		t.Errorf("unexpected category stats: %+v", catStats)
	}
	if catStats.Fetched != catStats.Created+catStats.Updated+catStats.Unchanged+catStats.Dupes+catStats.StoreErrors {
		t.Errorf("counts do not sum to Fetched: %+v", catStats)
	}
	if !strings.Contains(summary.FormatTable(), "DUPES") {
		t.Errorf("expected DUPES header in table:\n%s", summary.FormatTable())
	}
}

func TestDisplayDiagValidations(t *testing.T) {
	const (
		orgPath = "/tmf-api/party/v4/organization"
		catPath = "/tmf-api/productCatalogManagement/v4/category"
		poPath  = "/tmf-api/productCatalogManagement/v4/productOffering"
	)

	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Total-Count", "0")
		if r.URL.Query().Get("offset") != "0" && r.URL.Query().Get("offset") != "" {
			_, _ = w.Write([]byte(`[]`))
			return
		}
		switch r.URL.Path {
		case orgPath:
			_, _ = w.Write([]byte(`[
				{"@type":"organization","id":"urn:ngsi-ld:organization:org-clean","href":"urn:ngsi-ld:organization:org-clean","tradingName":"Clean"},
				{"@type":"organization","id":"urn:ngsi-ld:organization:org-err","tradingName":"No Href"},
				{"@type":"Organization","id":"urn:ngsi-ld:organization:org-normalized","href":"urn:ngsi-ld:organization:org-normalized","tradingName":"Normalized Silently"}
			]`))
		case poPath:
			_, _ = w.Write([]byte(`[
				{"@type":"productOffering","id":"urn:ngsi-ld:product-offering:po-fixed","href":"urn:ngsi-ld:product-offering:po-fixed","name":"Fixed Role Offer","relatedParty":[
					{"id":"urn:ngsi-ld:organization:s1","name":"Seller One","role":"seller","@referredType":"Organization"},
					{"id":"urn:ngsi-ld:organization:op1","name":"Operator One","role":"selleroperator","@referredType":"Organization"}
				]}
			]`))
		case catPath:
			_, _ = w.Write([]byte(`[
				{"@type":"category","id":"urn:ngsi-ld:category:cat-err","name":"Cat No Href"}
			]`))
		default:
			_, _ = w.Write([]byte(`[]`))
		}
	}))
	defer remote.Close()

	client, err := NewClient(&TMFClientConfig{
		BaseURL: types.MustParseBaseURL(remote.URL),
		Timeout: 5,
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}

	dbPath := filepath.Join(t.TempDir(), "diag.display.db")
	db, err := repo.NewDBService(dbPath, "VATES-TEST")
	if err != nil {
		t.Fatalf("NewDBService: %v", err)
	}
	defer func() { _ = db.Close() }()

	if _, err := DumpRemoteServer(context.Background(), client, db, DumpOptions{Scope: DumpPublic}); err != nil {
		t.Fatalf("DumpRemoteServer: %v", err)
	}

	// Insert a raw legacy object without _validation.
	legacyObj := repo.TMFObjectMap{
		"@type":       config.Organization,
		"id":          "urn:ngsi-ld:organization:org-legacy",
		"href":        "urn:ngsi-ld:organization:org-legacy",
		"tradingName": "Legacy",
	}
	if err := db.CreateObject(nil, legacyObj.ToTMFRecord(config.Organization)); err != nil {
		t.Fatalf("CreateObject legacy: %v", err)
	}

	// Insert an object carrying a stored warnings_fixed entry.
	fixedObj := repo.TMFObjectMap{
		"@type":       config.Organization,
		"id":          "urn:ngsi-ld:organization:org-fixed",
		"href":        "urn:ngsi-ld:organization:org-fixed",
		"tradingName": "Fixed",
		DiagValidationField: &repo.ValidationResult{
			ObjectID:   "urn:ngsi-ld:organization:org-fixed",
			Href:       "urn:ngsi-ld:organization:org-fixed",
			ObjectType: config.Organization,
			Valid:      true,
			WarningsFixed: []repo.ValidationWarning{
				{Field: "example", Message: "auto-fixed", Code: "EXAMPLE_FIXED"},
			},
		},
	}
	if err := db.CreateObject(nil, fixedObj.ToTMFRecord(config.Organization)); err != nil {
		t.Fatalf("CreateObject fixed: %v", err)
	}

	t.Run("default mode omits clean objects", func(t *testing.T) {
		report, err := DisplayDiagValidations(db, DisplayOptions{})
		if err != nil {
			t.Fatalf("DisplayDiagValidations: %v", err)
		}
		if report.TotalScanned != 7 || report.WithErrors != 2 || report.WithWarnings != 1 || report.WithWarningsFixed != 1 || report.Clean != 2 || report.MissingValidation != 1 {
			t.Errorf("unexpected report counts: %+v", report)
		}
		if len(report.Entries) != 5 {
			t.Fatalf("expected 5 displayed entries, got %d: %+v", len(report.Entries), report.Entries)
		}
		out := report.Format()
		for _, want := range []string{"[ERROR]", "[WARN]", "[FIXED]", "[NO VALIDATION]", "Scanned: 7 | Displayed: 5 | Errors: 2 | Warnings: 1 | Fixed: 1 | Clean: 2 | Missing validation: 1"} {
			if !strings.Contains(out, want) {
				t.Errorf("expected %q in output:\n%s", want, out)
			}
		}
		if strings.Contains(out, "org-clean") || strings.Contains(out, "org-normalized") {
			t.Errorf("expected clean and silently normalized objects omitted by default:\n%s", out)
		}
	})

	t.Run("show all includes clean objects", func(t *testing.T) {
		report, err := DisplayDiagValidations(db, DisplayOptions{ShowAll: true})
		if err != nil {
			t.Fatalf("DisplayDiagValidations: %v", err)
		}
		if len(report.Entries) != 7 {
			t.Fatalf("expected 7 displayed entries, got %d", len(report.Entries))
		}
		out := report.Format()
		if !strings.Contains(out, "org-clean") || !strings.Contains(out, "[OK]") {
			t.Errorf("expected clean object and [OK] marker:\n%s", out)
		}
	})

	t.Run("resource filter is case-insensitive", func(t *testing.T) {
		report, err := DisplayDiagValidations(db, DisplayOptions{Resource: "ORGANIZATION"})
		if err != nil {
			t.Fatalf("DisplayDiagValidations: %v", err)
		}
		if report.TotalScanned != 5 || report.WithErrors != 1 || report.WithWarnings != 0 || report.WithWarningsFixed != 1 || report.Clean != 2 || report.MissingValidation != 1 {
			t.Errorf("unexpected filtered counts: %+v", report)
		}
		for _, e := range report.Entries {
			if e.Type != config.Organization {
				t.Errorf("unexpected entry type %q in filtered report", e.Type)
			}
		}
	})
}
