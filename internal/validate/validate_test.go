package validate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/okfcli/okf/internal/bundle"
)

func TestExtractLinks(t *testing.T) {
	body := `See [events table](/tables/events_.md) for details.
External: [docs](https://example.com/docs).
Relative: [local](../tables/events_.md).
Fragment: [section](#schema).
Empty: [](something.md).`

	links := extractLinks(body)
	// All 5 links have non-empty targets (including the empty-text one).
	want := 5
	if len(links) != want {
		t.Fatalf("got %d links, want %d: %+v", len(links), want, links)
	}

	// First link is absolute.
	if links[0].Target != "/tables/events_.md" {
		t.Errorf("link[0] target = %q, want /tables/events_.md", links[0].Target)
	}
}

func TestResolveLink_Absolute(t *testing.T) {
	link := Link{Text: "events", Target: "/tables/events_.md"}
	got := resolveLink("datasets/ga4", link)
	want := "tables/events_"
	if got != want {
		t.Errorf("resolveLink absolute = %q, want %q", got, want)
	}
}

func TestResolveLink_Relative(t *testing.T) {
	link := Link{Text: "events", Target: "../tables/events_.md"}
	got := resolveLink("datasets/ga4", link)
	want := "tables/events_"
	if got != want {
		t.Errorf("resolveLink relative = %q, want %q", got, want)
	}
}

func TestResolveLink_External(t *testing.T) {
	link := Link{Text: "docs", Target: "https://example.com/docs"}
	got := resolveLink("datasets/ga4", link)
	if got != "" {
		t.Errorf("resolveLink external = %q, want empty (skip)", got)
	}
}

func TestResolveLink_Fragment(t *testing.T) {
	link := Link{Text: "schema", Target: "#schema"}
	got := resolveLink("datasets/ga4", link)
	if got != "" {
		t.Errorf("resolveLink fragment = %q, want empty (skip)", got)
	}
}

func TestResolveLink_WithFragment(t *testing.T) {
	link := Link{Text: "events", Target: "/tables/events_.md#schema"}
	got := resolveLink("datasets/ga4", link)
	want := "tables/events_"
	if got != want {
		t.Errorf("resolveLink with fragment = %q, want %q", got, want)
	}
}

func TestExtractFrontmatterLinks(t *testing.T) {
	links := ExtractFrontmatterLinks([]string{"/tables/events_", "users", "", "/playbooks/check"})
	if len(links) != 3 {
		t.Fatalf("got %d links, want 3 (empty skipped): %+v", len(links), links)
	}
	if links[0].Text != "" || links[0].Target != "/tables/events_" {
		t.Errorf("link[0] = %+v, want Text=\"\" Target=/tables/events_", links[0])
	}
	if links[1].Target != "users" {
		t.Errorf("link[1] target = %q, want users", links[1].Target)
	}
	if links[2].Target != "/playbooks/check" {
		t.Errorf("link[2] target = %q, want /playbooks/check", links[2].Target)
	}
}

func TestExtractFrontmatterLinks_Empty(t *testing.T) {
	if links := ExtractFrontmatterLinks(nil); len(links) != 0 {
		t.Fatalf("got %d links, want 0", len(links))
	}
	if links := ExtractFrontmatterLinks([]string{}); len(links) != 0 {
		t.Fatalf("got %d links, want 0", len(links))
	}
}

// Issue #26: OKF §6.1 and §11 say consumers MUST tolerate broken cross-links
// and MUST NOT reject a bundle because of them, so a broken link is a
// warning and never flips the conformance verdict.
func TestValidateLinks_BrokenLinkIsWarningNotError(t *testing.T) {
	b := testBundle(t, map[string]string{
		"a.md": "---\ntype: T\ntitle: A\ndescription: d\ntags: [x]\n---\n\nSee [B](/b.md) and [img](/assets/diagram.png).",
	})
	r := Validate(b)
	if r.HasErrors() {
		t.Fatalf("broken links must not make the bundle invalid: %+v", r.Findings)
	}
	got := 0
	for _, f := range r.Findings {
		if f.RuleID != RuleLinkBroken {
			continue
		}
		got++
		if f.Severity != SeverityWarning {
			t.Errorf("broken link severity = %s, want WARN: %+v", f.Severity, f)
		}
	}
	if got != 2 {
		t.Fatalf("got %d broken-link findings, want 2: %+v", got, r.Findings)
	}
}

func TestValidate_FrontmatterLinkToNonexistentConcept(t *testing.T) {
	b := testBundle(t, map[string]string{
		"a.md": "---\ntype: T\ntitle: A\ndescription: d\ntags: [x]\nlinks:\n  - /does-not-exist\n---\n\nbody",
	})

	r := Validate(b)
	found := false
	for _, f := range r.Findings {
		if f.Severity == SeverityWarning && strings.Contains(f.Message, "does-not-exist") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected a broken-link warning for the frontmatter link, findings = %+v", r.Findings)
	}
}

func TestValidate_FrontmatterLinkResolves(t *testing.T) {
	b := testBundle(t, map[string]string{
		"a.md": "---\ntype: T\ntitle: A\ndescription: d\ntags: [x]\nlinks:\n  - /b\n---\n\nbody",
		"b.md": "---\ntype: T\ntitle: B\ndescription: d\ntags: [x]\n---\n\nbody",
	})

	r := Validate(b)
	for _, f := range r.Findings {
		if f.Severity == SeverityError {
			t.Fatalf("unexpected error finding for a resolvable frontmatter link: %+v", f)
		}
	}
}

func TestNormalizePath(t *testing.T) {
	tests := []struct {
		in, want string
	}{
		{"datasets/../tables/events_.md", "tables/events_.md"},
		{"a/b/./c", "a/b/c"},
		{"a/b/c", "a/b/c"},
		{"./a", "a"},
		{"", ""},
	}
	for _, tt := range tests {
		got := normalizePath(tt.in)
		if got != tt.want {
			t.Errorf("normalizePath(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

// --- validateLinks integration tests ---

func TestValidateLinks_RelativeLinkSuggestsAbsolutePath(t *testing.T) {
	// A concept at pages/about has [Cloaked](organizations/cloaked). The
	// relative target resolves to pages/organizations/cloaked (broken), but
	// the absolute target organizations/cloaked exists. The error should
	// suggest the absolute path.
	b := testBundle(t, map[string]string{
		"pages/about.md":           "---\ntype: Page\ntitle: About\n---\n\nSee [Cloaked](organizations/cloaked).",
		"organizations/cloaked.md": "---\ntype: Org\ntitle: Cloaked\n---\n\nbody",
	})

	r := &Report{}
	validateLinks(r, b)

	var msg string
	for _, f := range r.Findings {
		if f.ConceptID == "pages/about" && strings.Contains(f.Message, "broken link") {
			msg = f.Message
			break
		}
	}
	if msg == "" {
		t.Fatalf("no broken-link finding for pages/about: %+v", r.Findings)
	}
	if !strings.Contains(msg, "use /organizations/cloaked for an absolute path") {
		t.Errorf("error %q does not suggest absolute path", msg)
	}
}

func TestValidateLinks_NonexistentConceptNoAbsolutePathSuggestion(t *testing.T) {
	// A link to a genuinely nonexistent concept should report "broken link:"
	// but must NOT mention "absolute path".
	b := testBundle(t, map[string]string{
		"pages/about.md": "---\ntype: Page\ntitle: About\n---\n\nSee [Ghost](/nonexistent/ghost).",
	})

	r := &Report{}
	validateLinks(r, b)

	var msg string
	for _, f := range r.Findings {
		if f.ConceptID == "pages/about" && strings.Contains(f.Message, "broken link") {
			msg = f.Message
			break
		}
	}
	if msg == "" {
		t.Fatalf("no broken-link finding for pages/about: %+v", r.Findings)
	}
	if !strings.Contains(msg, "broken link:") {
		t.Errorf("error %q does not contain 'broken link:'", msg)
	}
	if strings.Contains(msg, "absolute path") {
		t.Errorf("error %q should not mention 'absolute path' for a genuinely missing concept", msg)
	}
}

func TestValidateLinks_AlreadyAbsoluteBrokenNoSuggestion(t *testing.T) {
	// A link that is already written as an absolute path (/...) but does not
	// resolve must NOT produce an "absolute path" suggestion - there is
	// nothing to suggest, so it falls through to the plain broken-link message.
	b := testBundle(t, map[string]string{
		"pages/about.md": "---\ntype: Page\ntitle: About\n---\n\nSee [Cloaked](/organizations/cloaked).",
	})

	r := &Report{}
	validateLinks(r, b)

	var msg string
	for _, f := range r.Findings {
		if f.ConceptID == "pages/about" && strings.Contains(f.Message, "broken link") {
			msg = f.Message
			break
		}
	}
	if msg == "" {
		t.Fatalf("no broken-link finding for pages/about: %+v", r.Findings)
	}
	if strings.Contains(msg, "absolute path") {
		t.Errorf("error %q should not suggest an absolute path for an already-absolute broken link", msg)
	}
}

func TestValidateLinks_SuggestionPreservesFragment(t *testing.T) {
	// A broken relative link that carries a #fragment should retain the
	// fragment in the suggested absolute path (fragments are ignored for
	// resolution but kept in the displayed hint).
	b := testBundle(t, map[string]string{
		"pages/about.md":           "---\ntype: Page\ntitle: About\n---\n\nSee [Cloaked](organizations/cloaked#section).",
		"organizations/cloaked.md": "---\ntype: Org\ntitle: Cloaked\n---\n\nbody",
	})

	r := &Report{}
	validateLinks(r, b)

	var msg string
	for _, f := range r.Findings {
		if f.ConceptID == "pages/about" && strings.Contains(f.Message, "broken link") {
			msg = f.Message
			break
		}
	}
	if msg == "" {
		t.Fatalf("no broken-link finding for pages/about: %+v", r.Findings)
	}
	if !strings.Contains(msg, "use /organizations/cloaked#section for an absolute path") {
		t.Errorf("error %q does not preserve the #fragment in the suggested path", msg)
	}
}

func TestValidateLinks_AbsoluteLinkToExistingIndexIsValid(t *testing.T) {
	// A link to an existing index.md is a valid reference to a reserved
	// file, not a concept, and must not be reported as broken (issue #17).
	b := testBundle(t, map[string]string{
		"a.md":         "---\ntype: T\ntitle: A\n---\n\nSee [Sub](/sub/index.md).",
		"sub/index.md": "# Sub index\n",
	})

	r := &Report{}
	validateLinks(r, b)

	if len(r.Findings) != 0 {
		t.Fatalf("expected no findings for a link to an existing index.md, got %+v", r.Findings)
	}
}

func TestValidateLinks_RelativeLinkToExistingIndexIsValid(t *testing.T) {
	// Same as above, but via a relative link resolved from the linking
	// concept's own directory.
	b := testBundle(t, map[string]string{
		"sub/about.md": "---\ntype: T\ntitle: About\n---\n\nSee [Home](index.md).",
		"sub/index.md": "# Sub index\n",
	})

	r := &Report{}
	validateLinks(r, b)

	if len(r.Findings) != 0 {
		t.Fatalf("expected no findings for a relative link to an existing index.md, got %+v", r.Findings)
	}
}

func TestValidateLinks_LinkToNonexistentIndexIsBrokenError(t *testing.T) {
	// A link to an index.md that does not exist anywhere in the bundle
	// remains a genuine broken link.
	b := testBundle(t, map[string]string{
		"a.md": "---\ntype: T\ntitle: A\n---\n\nSee [Sub](/sub/index.md).",
	})

	r := &Report{}
	validateLinks(r, b)

	var msg string
	for _, f := range r.Findings {
		if f.Severity == SeverityWarning && strings.Contains(f.Message, "broken link") {
			msg = f.Message
			break
		}
	}
	if msg == "" {
		t.Fatalf("expected a broken-link warning for a nonexistent index.md, findings = %+v", r.Findings)
	}
	if !strings.Contains(msg, "sub/index") {
		t.Errorf("error %q does not name the missing target sub/index", msg)
	}
}

func TestValidateLinks_LinkToExistingLogIsValid(t *testing.T) {
	// log.md is reserved the same way as index.md; a link to an existing
	// one must not be reported as broken.
	b := testBundle(t, map[string]string{
		"a.md":   "---\ntype: T\ntitle: A\n---\n\nSee [Log](/log.md).",
		"log.md": "# Log\n",
	})

	r := &Report{}
	validateLinks(r, b)

	if len(r.Findings) != 0 {
		t.Fatalf("expected no findings for a link to an existing log.md, got %+v", r.Findings)
	}
}

// --- issue #48: link syntax inside code is literal text ---

func TestExtractLinks_IgnoresCode(t *testing.T) {
	body := "Real: [real](a.md).\n" +
		"Inline: `errors.AsType[*MyErr](err)` returns the match.\n" +
		"```go\n" +
		"if e, ok := errors.AsType[*MyErr](err); ok {\n" +
		"\thandle(e)\n" +
		"}\n" +
		"```\n" +
		"Code in text: [`cfg`](cfg.md).\n"

	links := extractLinks(body)
	want := []Link{
		{Text: "real", Target: "a.md"},
		{Text: "`cfg`", Target: "cfg.md"},
	}
	if len(links) != len(want) {
		t.Fatalf("got %d links, want %d: %+v", len(links), len(want), links)
	}
	for i := range want {
		if links[i] != want[i] {
			t.Errorf("link[%d] = %+v, want %+v", i, links[i], want[i])
		}
	}
}

func TestValidate_LinkInCodeIgnored(t *testing.T) {
	b := testBundle(t, map[string]string{
		"a.md": "---\ntype: T\ntitle: A\ndescription: d\ntags: [x]\n---\n\n" +
			"Inline: `errors.AsType[*MyErr](err)`.\n\n" +
			"```go\nif e, ok := errors.AsType[*MyErr](err); ok {\n\thandle(e)\n}\n```\n",
	})
	r := Validate(b)
	mustNotFinding(t, r, "broken link")
}

func TestExtractLinks_EscapedBackticksAreLiteral(t *testing.T) {
	body := "\\` [real](real.md) [missing](missing.md) \\`\n"

	links := extractLinks(body)
	want := []Link{
		{Text: "real", Target: "real.md"},
		{Text: "missing", Target: "missing.md"},
	}
	if len(links) != len(want) {
		t.Fatalf("got %d links, want %d: %+v", len(links), len(want), links)
	}
	for i := range want {
		if links[i] != want[i] {
			t.Errorf("link[%d] = %+v, want %+v", i, links[i], want[i])
		}
	}
}

func TestExtractLinks_SingleLineTripleBacktickSpanIsNotFence(t *testing.T) {
	body := "```example```\n\n[real](real.md) [missing](missing.md)\n"

	links := extractLinks(body)
	want := []Link{
		{Text: "real", Target: "real.md"},
		{Text: "missing", Target: "missing.md"},
	}
	if len(links) != len(want) {
		t.Fatalf("got %d links, want %d: %+v", len(links), len(want), links)
	}
	for i := range want {
		if links[i] != want[i] {
			t.Errorf("link[%d] = %+v, want %+v", i, links[i], want[i])
		}
	}
}

func TestValidate_BrokenLinkAfterEscapedBacktick(t *testing.T) {
	b := testBundle(t, map[string]string{
		"a.md": "---\ntype: T\ntitle: A\ndescription: d\ntags: [x]\n---\n\n" +
			"\\` [real](real.md) [missing](missing.md) \\`\n",
		"real.md": "---\ntype: T\ntitle: R\ndescription: d\ntags: [x]\n---\n\nbody",
	})
	r := Validate(b)
	mustFinding(t, r, SeverityWarning, "broken link: [missing]")
	mustNotFinding(t, r, "broken link: [real]")
}

func TestValidate_BrokenLinkAfterSingleLineTripleBacktickSpan(t *testing.T) {
	b := testBundle(t, map[string]string{
		"a.md": "---\ntype: T\ntitle: A\ndescription: d\ntags: [x]\n---\n\n" +
			"```example```\n\n[real](real.md) [missing](missing.md)\n",
		"real.md": "---\ntype: T\ntitle: R\ndescription: d\ntags: [x]\n---\n\nbody",
	})
	r := Validate(b)
	mustFinding(t, r, SeverityWarning, "broken link: [missing]")
	mustNotFinding(t, r, "broken link: [real]")
}

// --- helpers ---

func testBundle(t *testing.T, files map[string]string) *bundle.Bundle {
	t.Helper()
	dir := t.TempDir()
	for path, content := range files {
		full := filepath.Join(dir, path)
		if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.WriteFile(full, []byte(content), 0644); err != nil {
			t.Fatalf("write: %v", err)
		}
	}
	b, err := bundle.Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	return b
}
