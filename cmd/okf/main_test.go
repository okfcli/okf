package main

import (
	"encoding/json"
	"errors"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/okfcli/okf/internal/cerr"
)

// --- issue #31: commands without flags must still reject flags as usage ---

func TestRejectFlags(t *testing.T) {
	if err := rejectFlags("index", []string{"./bundle"}); err != nil {
		t.Fatalf("plain path rejected: %v", err)
	}
	if err := rejectFlags("index", nil); err != nil {
		t.Fatalf("empty args rejected: %v", err)
	}
	for _, args := range [][]string{
		{"--nope", "./bundle"},
		{"./bundle", "--check"},
		{"-x"},
	} {
		err := rejectFlags("index", args)
		if err == nil {
			t.Fatalf("args %v: want usage error", args)
		}
		if err.Kind != cerr.KindUsage {
			t.Errorf("args %v: kind = %v, want usage", args, err.Kind)
		}
		if !strings.Contains(err.Message, "unknown index flag: -") {
			t.Errorf("args %v: message = %q", args, err.Message)
		}
	}
}

// --- issue #27: a non-concept .md is a validation error naming the file ---

func TestLoadBundle_MissingFrontmatterIsValidationError(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "index.md"), "# Demo\n")
	writeFile(t, filepath.Join(dir, "README.md"), "# Demo project\n")

	_, err := loadBundle(dir)
	if err == nil {
		t.Fatal("expected error")
	}
	if err.Kind != cerr.KindValidation {
		t.Errorf("kind = %v, want validation", err.Kind)
	}
	for _, want := range []string{"README.md", "no YAML frontmatter"} {
		if !strings.Contains(err.Message, want) {
			t.Errorf("message %q does not mention %q", err.Message, want)
		}
	}
	if err.Hint == "" {
		t.Error("expected a hint explaining the frontmatter requirement")
	}
}

func TestLoadBundle_MissingDirIsIOError(t *testing.T) {
	_, err := loadBundle(filepath.Join(t.TempDir(), "nope"))
	if err == nil || err.Kind != cerr.KindIO {
		t.Fatalf("want io error, got %v", err)
	}
}

// --- end to end: the built binary's JSON envelope and exit code ---

var okfBin string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "okf-test-bin")
	if err != nil {
		panic(err)
	}
	okfBin = filepath.Join(dir, "okf")
	if runtime.GOOS == "windows" {
		okfBin += ".exe"
	}
	build := exec.Command("go", "build", "-o", okfBin, ".")
	if out, err := build.CombinedOutput(); err != nil {
		panic("build okf: " + err.Error() + "\n" + string(out))
	}
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

type envelope struct {
	Error struct {
		Kind    string `json:"kind"`
		Code    int    `json:"code"`
		Message string `json:"message"`
		Hint    string `json:"hint"`
	} `json:"error"`
}

func runOKF(t *testing.T, args ...string) (string, int) {
	t.Helper()
	cmd := exec.Command(okfBin, args...) //nolint:gosec // test runs the binary built in TestMain
	out, err := cmd.Output()
	code := 0
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		code = exitErr.ExitCode()
	} else if err != nil {
		t.Fatalf("run %v: %v", args, err)
	}
	return string(out), code
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestE2E_UnknownFlagIsUsageError(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "a.md"), "---\ntype: T\n---\n\nbody")
	for _, c := range []string{"index", "list", "graph", "search", "validate", "lint"} {
		out, code := runOKF(t, c, "--nope", dir)
		if code != cerr.ExitCodeUsage {
			t.Errorf("%s --nope: exit %d, want %d; out=%s", c, code, cerr.ExitCodeUsage, out)
		}
		var env envelope
		if err := json.Unmarshal([]byte(out), &env); err != nil {
			t.Errorf("%s --nope: bad json %q", c, out)
			continue
		}
		if env.Error.Kind != "usage" || env.Error.Code != 400 {
			t.Errorf("%s --nope: envelope %+v", c, env.Error)
		}
		if !strings.Contains(env.Error.Message, "--nope") {
			t.Errorf("%s --nope: message %q does not name the flag", c, env.Error.Message)
		}
	}
	for _, c := range []string{"show", "backlinks"} {
		out, code := runOKF(t, c, dir, "--nope")
		if code != cerr.ExitCodeUsage {
			t.Errorf("%s dir --nope: exit %d, want %d; out=%s", c, code, cerr.ExitCodeUsage, out)
		}
	}
	// Sanity: the bundle itself still loads.
	if _, code := runOKF(t, "list", dir); code != 0 {
		t.Errorf("list: exit %d, want 0", code)
	}
}

func TestE2E_MarkdownWithoutFrontmatterNamesFile(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "index.md"), "# Demo\n")
	writeFile(t, filepath.Join(dir, "README.md"), "# Demo project\n")

	out, code := runOKF(t, "list", dir)
	if code != cerr.ExitCodeValidation {
		t.Errorf("exit %d, want %d; out=%s", code, cerr.ExitCodeValidation, out)
	}
	var env envelope
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatalf("bad json %q", out)
	}
	if env.Error.Kind != "validation" {
		t.Errorf("kind = %q, want validation", env.Error.Kind)
	}
	if !strings.Contains(env.Error.Message, "README.md") || !strings.Contains(env.Error.Message, "frontmatter") {
		t.Errorf("message %q does not name the file and reason", env.Error.Message)
	}
	if env.Error.Hint == "" {
		t.Error("expected a hint")
	}
}

func TestE2E_BrokenLinkDoesNotFailValidate(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "a.md"), "---\ntype: T\ntitle: A\ndescription: d\ntags: [x]\n---\n\nSee [b](/b.md).")
	out, code := runOKF(t, "validate", dir)
	if code != 0 {
		t.Fatalf("exit %d, want 0; out=%s", code, out)
	}
	var rep struct {
		Valid    bool `json:"valid"`
		Warnings int  `json:"warnings"`
		Errors   int  `json:"errors"`
	}
	if err := json.Unmarshal([]byte(out), &rep); err != nil {
		t.Fatalf("bad json %q", out)
	}
	if !rep.Valid || rep.Errors != 0 || rep.Warnings != 1 {
		t.Errorf("report = %+v, want valid with one warning", rep)
	}
}

func TestE2E_IndexRefusesNonConceptMarkdown(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "a.md"), "---\ntype: T\ntitle: A\n---\n\nbody")
	writeFile(t, filepath.Join(dir, "README.md"), "# Demo project\n")

	out, code := runOKF(t, "index", dir)
	if code != cerr.ExitCodeValidation {
		t.Errorf("exit %d, want %d; out=%s", code, cerr.ExitCodeValidation, out)
	}
	if !strings.Contains(out, "README.md") {
		t.Errorf("output %q does not name the file", out)
	}
	if _, err := os.Stat(filepath.Join(dir, "index.md")); err == nil {
		t.Error("index.md was written even though the bundle failed to load")
	}
}

// --- issue #34: validate accepts the spec's datetime form of stale_after ---

func TestE2E_StaleAfterDatetimeIsValid(t *testing.T) {
	dir := t.TempDir()
	// A past instant, in the exact form OKF §5.5 shows, so the concept is stale.
	writeFile(t, filepath.Join(dir, "a.md"),
		"---\ntype: T\ntitle: A\ndescription: d\ntags: [x]\nstale_after: 2026-09-23T00:00:00Z\n---\n\nbody")

	out, code := runOKF(t, "validate", dir)
	if code != 0 {
		t.Fatalf("validate exit %d, want 0; out=%s", code, out)
	}
	if strings.Contains(out, "stale-after-invalid") {
		t.Errorf("validate reported stale-after-invalid for an RFC 3339 instant: %s", out)
	}

	out, code = runOKF(t, "show", dir, "a")
	if code != 0 {
		t.Fatalf("show exit %d, want 0; out=%s", code, out)
	}
	var got struct {
		Concept struct {
			Stale      bool   `json:"stale"`
			StaleAfter string `json:"stale_after"`
		} `json:"concept"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("bad json %q", out)
	}
	if !got.Concept.Stale {
		t.Errorf("show stale = false, want true for a past stale_after instant")
	}
	if got.Concept.StaleAfter != "2026-09-23T00:00:00Z" {
		t.Errorf("show stale_after = %q, want verbatim %q", got.Concept.StaleAfter, "2026-09-23T00:00:00Z")
	}
}

func TestE2E_PromoteWarnings(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "a.md"), "---\ntype: Note\ntitle: A\ndescription: Example\ntags: [demo]\n---\nSee [^missing].\n")
	const footnote = "okf/sources/footnote-undefined"
	const stale = "okf/lifecycle/stale"
	for _, command := range []string{"validate", "lint"} {
		for _, format := range []string{"json", "sarif"} {
			base, code := runOKF(t, command, dir, "--format", format)
			if code != 0 || !strings.Contains(base, footnote) {
				t.Fatalf("%s %s: expected a non-fatal warning, got %d: %s", command, format, code, base)
			}
			for _, tc := range []struct {
				first, second string
				want          int
			}{
				{stale, stale, 0},
				{footnote, stale, cerr.ExitCodeValidation},
				{stale, footnote, cerr.ExitCodeValidation},
			} {
				out, code := runOKF(t, command, "--promote", tc.first, dir, "--format", format, "--promote", tc.second)
				if code != tc.want || out != base {
					t.Errorf("%s %s %+v: want unchanged report and exit %d, got %d: %s", command, format, tc, tc.want, code, out)
				}
			}
		}
		for _, args := range [][]string{
			{command, dir, "--promote"},
			{command, filepath.Join(dir, "absent"), "--promote", footnote, "--promote", "okf/typo"},
		} {
			out, code := runOKF(t, args...)
			if code != cerr.ExitCodeUsage || !strings.Contains(out, "--promote") {
				t.Errorf("%v: expected usage error, got %d: %s", args, code, out)
			}
		}
	}
	if out, code := runOKF(t, "validate", dir, "--promote", footnote, "--exit-zero"); code != 0 || !strings.Contains(out, footnote) {
		t.Errorf("--exit-zero: got %d: %s", code, out)
	}
	if out, code := runOKF(t, "validate", dir, "--exit-zero", "--promote", "okf/typo"); code != cerr.ExitCodeUsage || !strings.Contains(out, "okf/typo") {
		t.Errorf("unknown rule with --exit-zero: got %d: %s", code, out)
	}
}

func TestE2E_PromoteStaleOnlyOnSchedule(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "a.md"), "---\ntype: Note\ntitle: A\ndescription: Example\ntags: [demo]\nstale_after: 2000-01-01\n---\nBody.\n")
	out, code := runOKF(t, "validate", dir, "--promote", "okf/sources/footnote-undefined",
		"--promote", "okf/sources/footnote-unreferenced", "--promote", "okf/sources/footnote-unmatched")
	if code != 0 || !strings.Contains(out, "okf/lifecycle/stale") {
		t.Fatalf("commit hook: got %d: %s", code, out)
	}
	weekly, code := runOKF(t, "validate", dir, "--promote", "okf/lifecycle/stale")
	if code != cerr.ExitCodeValidation || weekly != out {
		t.Errorf("scheduled check: got %d: %s", code, weekly)
	}
}

// --- issue #35: show/list expose unrecognized top-level frontmatter under extra ---

func TestNormalizeExtra(t *testing.T) {
	when := time.Date(2026, 8, 15, 10, 30, 0, 500000000, time.UTC)
	farFuture := time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC)
	input := map[string]any{
		"scalar": "ok",
		"time":   when,
		"future": farFuture,
		"nan":    math.NaN(),
		"pinf":   math.Inf(1),
		"ninf":   math.Inf(-1),
		"f32nan": float32(math.NaN()),
		"nil":    nil,
		"nilmap": map[string]any(nil),
		"nilany": map[any]any(nil),
		"nilseq": []any(nil),
		"empty":  map[string]any{},
		"list":   []any{map[any]any{1: "int", "1": "str", true: "yes", nil: "none", when: "ts"}, math.Inf(1)},
	}

	got := normalizeExtra(input)
	raw, err := json.Marshal(got)
	if err != nil {
		t.Fatalf("json.Marshal(normalizeExtra(...)) failed: %v", err)
	}

	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("json.Unmarshal failed: %v", err)
	}
	want := map[string]any{
		"scalar": "ok",
		"time":   "2026-08-15T10:30:00.5Z",
		"future": "10000-01-01T00:00:00Z",
		"nan":    "NaN",
		"pinf":   "+Inf",
		"ninf":   "-Inf",
		"f32nan": "NaN",
		"nil":    nil,
		"nilmap": nil,
		"nilany": nil,
		"nilseq": nil,
		"empty":  map[string]any{},
		"list": []any{
			map[string]any{
				"1":                      "str",
				"true":                   "yes",
				"null":                   "none",
				"2026-08-15T10:30:00.5Z": "ts",
			},
			"+Inf",
		},
	}
	if !reflect.DeepEqual(decoded, want) {
		t.Errorf("normalized JSON = %#v,\nwant %#v", decoded, want)
	}
	// Ensure input map was not mutated in place.
	if _, ok := input["time"].(time.Time); !ok {
		t.Errorf("input[time] was mutated to %T", input["time"])
	}
}

func TestE2E_ShowAndListExposeExtraFrontmatter(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "policies", "retention.md"), `---
type: Policy
title: Data Retention
description: Governs retention windows for analytics tables.
tags: [governance, compliance]
status: stable
stale_after: 2099-01-01
domain: compliance
cadence: volatile
fixity_sha256: e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855
handbook_reviewed: 2026-08-15
reviewed_at: 2026-08-15T14:30:00Z
priority: 2
confidence: 0.95
frozen: true
owners: [alice, bob]
empty_list: []
empty_map: {}
decision:
  id: ADR-042
  state: accepted
  kind: governance
  supersedes: [ADR-010, ADR-011]
  superseded_by: null
  decided_on: 2026-08-10
  governs:
    - /tables/users.md
---

Retention rules for analytics data.
`)
	writeFile(t, filepath.Join(dir, "tables", "users.md"), `---
type: Table
title: Users
description: Core user accounts table.
resource: bigquery://proj/ds/users
tags: [users]
status: stable
stale_after: 2099-01-01
generated:
  by: process:catalog-sync
  at: 2026-08-01T00:00:00Z
verified:
  by: human:alice
  at: 2026-08-02T00:00:00Z
sources:
  - id: schema
    resource: https://example.org/users
---

One row per user.
`)

	wantExtra := map[string]any{
		"domain":            "compliance",
		"cadence":           "volatile",
		"fixity_sha256":     "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
		"handbook_reviewed": "2026-08-15",
		"reviewed_at":       "2026-08-15T14:30:00Z",
		"priority":          float64(2),
		"confidence":        0.95,
		"frozen":            true,
		"owners":            []any{"alice", "bob"},
		"empty_list":        []any{},
		"empty_map":         map[string]any{},
		"decision": map[string]any{
			"id":            "ADR-042",
			"state":         "accepted",
			"kind":          "governance",
			"supersedes":    []any{"ADR-010", "ADR-011"},
			"superseded_by": nil,
			"decided_on":    "2026-08-10",
			"governs":       []any{"/tables/users.md"},
		},
	}

	// 1. show on concept with custom frontmatter exposes extra and omits spec keys from extra.
	out, code := runOKF(t, "show", dir, "policies/retention")
	if code != 0 {
		t.Fatalf("show policies/retention exit %d: %s", code, out)
	}
	var showWithExtra struct {
		Concept map[string]any `json:"concept"`
	}
	if err := json.Unmarshal([]byte(out), &showWithExtra); err != nil {
		t.Fatalf("bad show json %q: %v", out, err)
	}
	gotExtra, ok := showWithExtra.Concept["extra"].(map[string]any)
	if !ok {
		t.Fatalf("show concept.extra missing or wrong type: %#v", showWithExtra.Concept["extra"])
	}
	if !reflect.DeepEqual(gotExtra, wantExtra) {
		t.Errorf("show concept.extra =\n%#v\nwant:\n%#v", gotExtra, wantExtra)
	}
	for _, specKey := range []string{"type", "title", "description", "tags", "status", "stale_after"} {
		if _, leaked := gotExtra[specKey]; leaked {
			t.Errorf("recognized spec key %q leaked into show extra", specKey)
		}
	}

	// 2. show on concept with only spec frontmatter omits extra completely.
	out, code = runOKF(t, "show", dir, "tables/users")
	if code != 0 {
		t.Fatalf("show tables/users exit %d: %s", code, out)
	}
	var showPlain struct {
		Concept map[string]any `json:"concept"`
	}
	if err := json.Unmarshal([]byte(out), &showPlain); err != nil {
		t.Fatalf("bad show json %q: %v", out, err)
	}
	if _, exists := showPlain.Concept["extra"]; exists {
		t.Errorf("show tables/users unexpectedly included extra: %#v", showPlain.Concept["extra"])
	}

	// 3. list exposes extra on the custom concept's row and omits it on the plain concept's row.
	out, code = runOKF(t, "list", dir)
	if code != 0 {
		t.Fatalf("list exit %d: %s", code, out)
	}
	var listResp struct {
		Concepts []map[string]any `json:"concepts"`
		Count    int              `json:"count"`
	}
	if err := json.Unmarshal([]byte(out), &listResp); err != nil {
		t.Fatalf("bad list json %q: %v", out, err)
	}
	if listResp.Count != 2 || len(listResp.Concepts) != 2 {
		t.Fatalf("list count = %d (len %d), want 2", listResp.Count, len(listResp.Concepts))
	}
	rowsByID := map[string]map[string]any{}
	for _, row := range listResp.Concepts {
		id, _ := row["id"].(string)
		rowsByID[id] = row
	}
	listExtra, ok := rowsByID["policies/retention"]["extra"].(map[string]any)
	if !ok {
		t.Fatalf("list policies/retention extra missing or wrong type: %#v", rowsByID["policies/retention"])
	}
	if !reflect.DeepEqual(listExtra, wantExtra) {
		t.Errorf("list policies/retention extra =\n%#v\nwant:\n%#v", listExtra, wantExtra)
	}
	if _, exists := rowsByID["tables/users"]["extra"]; exists {
		t.Errorf("list tables/users unexpectedly included extra: %#v", rowsByID["tables/users"]["extra"])
	}

	// 4. validate behavior is unchanged: custom frontmatter keys remain valid.
	out, code = runOKF(t, "validate", dir)
	if code != 0 {
		t.Fatalf("validate exit %d, want 0: %s", code, out)
	}
	var valResp struct {
		Valid  bool `json:"valid"`
		Errors int  `json:"errors"`
	}
	if err := json.Unmarshal([]byte(out), &valResp); err != nil {
		t.Fatalf("bad validate json %q: %v", out, err)
	}
	if !valResp.Valid || valResp.Errors != 0 {
		t.Errorf("validate = %+v, want valid with 0 errors", valResp)
	}
}

func TestE2E_ShowAndListExtraEdgeCases(t *testing.T) {
	dir := t.TempDir()
	// Covers YAML non-string map keys (map[any]any), non-finite floats (.nan/.inf),
	// a custom frontmatter key literally named "extra", and a list of nested maps.
	writeFile(t, filepath.Join(dir, "edge.md"), `---
type: Reference
title: Edge Cases
extra: literal-extra-value
codes:
  200: ok
  404: not_found
  true: active
  null: unset
score: .nan
ceiling: .inf
floor: -.inf
reviewers:
  - name: alice
    date: 2026-08-15
  - name: bob
    date: 2026-09-01
---

Body.
`)

	wantExtra := map[string]any{
		"extra": "literal-extra-value",
		"codes": map[string]any{
			"200":  "ok",
			"404":  "not_found",
			"true": "active",
			"null": "unset",
		},
		"score":   "NaN",
		"ceiling": "+Inf",
		"floor":   "-Inf",
		"reviewers": []any{
			map[string]any{"name": "alice", "date": "2026-08-15"},
			map[string]any{"name": "bob", "date": "2026-09-01"},
		},
	}

	out, code := runOKF(t, "show", dir, "edge")
	if code != 0 {
		t.Fatalf("show edge exit %d: %s", code, out)
	}
	var showResp struct {
		Concept struct {
			Extra map[string]any `json:"extra"`
		} `json:"concept"`
	}
	if err := json.Unmarshal([]byte(out), &showResp); err != nil {
		t.Fatalf("bad show json %q: %v", out, err)
	}
	if !reflect.DeepEqual(showResp.Concept.Extra, wantExtra) {
		t.Errorf("show edge extra =\n%#v\nwant:\n%#v", showResp.Concept.Extra, wantExtra)
	}

	out, code = runOKF(t, "list", dir)
	if code != 0 {
		t.Fatalf("list exit %d: %s", code, out)
	}
	var listResp struct {
		Concepts []struct {
			ID    string         `json:"id"`
			Extra map[string]any `json:"extra"`
		} `json:"concepts"`
	}
	if err := json.Unmarshal([]byte(out), &listResp); err != nil {
		t.Fatalf("bad list json %q: %v", out, err)
	}
	if len(listResp.Concepts) != 1 || !reflect.DeepEqual(listResp.Concepts[0].Extra, wantExtra) {
		t.Errorf("list edge concepts = %#v, want extra %#v", listResp.Concepts, wantExtra)
	}
}
