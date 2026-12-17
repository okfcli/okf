package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func checkCLI(t *testing.T, code int, args ...string) string {
	t.Helper()
	out, got := runOKF(t, args...)
	if got != code || !json.Valid([]byte(out)) {
		t.Fatalf("%v: exit %d, want %d: %s", args, got, code, out)
	}
	return out
}

func TestDiscovery(t *testing.T) {
	for _, tc := range []struct{ topic, want string }{
		{"concept", "sources[].id"}, {"rules", "okf/sources/footnote-unmatched"}, {"index", "overwrites_existing"}, {"init", "writes_files"}, {"validate", "strict-citations"}, {"search", "status"}, {"describe", "bundle"}, {"template", "type"}, {"show", "extra"}, {"list", "extra"},
	} {
		t.Run(tc.topic, func(t *testing.T) {
			out := checkCLI(t, 0, "schema", tc.topic)
			if !strings.Contains(out, tc.want) {
				t.Fatal(out)
			}
		})
	}
}

func TestIndexPreview(t *testing.T) {
	d := t.TempDir()
	p := filepath.Join(d, "index.md")
	writeFile(t, p, "# Curated\n")
	writeFile(t, filepath.Join(d, "sub", "x.md"), "---\ntype: T\n---\nBody")
	out := checkCLI(t, 0, "index", d, "--dry-run")
	if !strings.Contains(out, `"action": "overwrite"`) || !strings.Contains(out, `"action": "create"`) {
		t.Fatal(out)
	}
	if data, err := os.ReadFile(p); err != nil || string(data) != "# Curated\n" {
		t.Fatal("preview changed root index")
	}
	if _, err := os.Stat(filepath.Join(d, "sub", "index.md")); !os.IsNotExist(err) {
		t.Fatal("preview created child index")
	}
	checkCLI(t, 0, "index", d)
	out = checkCLI(t, 0, "index", "--dry-run", d)
	if strings.Count(out, `"action": "unchanged"`) != 2 {
		t.Fatal(out)
	}
}

func TestStrictCitations(t *testing.T) {
	d := t.TempDir()
	p := filepath.Join(d, "x.md")
	doc := "---\ntype: T\nsources: [{resource: /policy.md}]\n---\nClaim.[^p]\n\n[^p]: Policy\n"
	writeFile(t, p, doc)
	const rule = "okf/sources/footnote-unmatched"
	if strings.Contains(checkCLI(t, 0, "validate", d), rule) {
		t.Fatal("default changed")
	}
	for _, cmd := range []string{"validate", "lint"} {
		out := checkCLI(t, 1, cmd, d, "--strict-citations", "--promote", rule)
		if !strings.Contains(out, rule) || !strings.Contains(out, "suggestion") {
			t.Fatal(out)
		}
	}
	writeFile(t, p, strings.Replace(doc, "resource:", "id: p, resource:", 1))
	if strings.Contains(checkCLI(t, 0, "validate", "--strict-citations", d), rule) {
		t.Fatal("matching id rejected")
	}
}

func TestLifecycleSearch(t *testing.T) {
	d := t.TempDir()
	writeFile(t, filepath.Join(d, "a.md"), "---\ntype: KPI\nstatus: deprecated\nstale_after: 2000-01-01\ntags: [a,b]\n---\nOld")
	writeFile(t, filepath.Join(d, "b.md"), "---\ntype: KPI\ntags: [a]\n---\nNot deprecated")
	for _, args := range [][]string{{"--status", "deprecated"}, {"--stale"}, {"--status", "stable", "--text", "deprecated"}} {
		out := checkCLI(t, 0, append([]string{"search", d}, args...)...)
		if !strings.Contains(out, `"count": 1`) {
			t.Fatal(out)
		}
	}
	checkCLI(t, 4, "search", d, "--status", "bogus")
	out := checkCLI(t, 0, "describe", d)
	for _, s := range []string{`"KPI": 2`, `"a": 2`, `"unverified": 2`, `"stable": 1`} {
		if !strings.Contains(out, s) {
			t.Fatal(out)
		}
	}
}

func TestTemplate(t *testing.T) {
	d := t.TempDir()
	for _, typ := range []string{"Reference", "Table", "Playbook", "Meeting Note", "KPI: #1", "Attested Computation"} {
		var result struct{ Markdown string }
		if err := json.Unmarshal([]byte(checkCLI(t, 0, "template", "--type", typ)), &result); err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(d, "example.md"), result.Markdown)
		checkCLI(t, 0, "validate", d)
		if !strings.Contains(checkCLI(t, 0, "list", d), typ) {
			t.Fatal(result.Markdown)
		}
	}
}
