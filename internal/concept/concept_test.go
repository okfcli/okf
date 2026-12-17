package concept

import (
	"reflect"
	"testing"
	"time"
)

func TestParse_LinksScalar(t *testing.T) {
	raw := []byte("---\ntype: T\ntitle: A\nlinks: /b\n---\n\nbody")
	c, err := ParseBytes(raw, "a.md", "/tmp/a.md")
	if err != nil {
		t.Fatalf("ParseBytes: %v", err)
	}
	want := StringList{"/b"}
	if !reflect.DeepEqual(c.Frontmatter.Links, want) {
		t.Errorf("Links = %v, want %v", c.Frontmatter.Links, want)
	}
}

func TestParse_LinksSequence(t *testing.T) {
	raw := []byte("---\ntype: T\ntitle: A\nlinks:\n  - /b\n  - /c\n---\n\nbody")
	c, err := ParseBytes(raw, "a.md", "/tmp/a.md")
	if err != nil {
		t.Fatalf("ParseBytes: %v", err)
	}
	want := StringList{"/b", "/c"}
	if !reflect.DeepEqual(c.Frontmatter.Links, want) {
		t.Errorf("Links = %v, want %v", c.Frontmatter.Links, want)
	}
}

func TestParse_LinksMissing(t *testing.T) {
	raw := []byte("---\ntype: T\ntitle: A\n---\n\nbody")
	c, err := ParseBytes(raw, "a.md", "/tmp/a.md")
	if err != nil {
		t.Fatalf("ParseBytes: %v", err)
	}
	if len(c.Frontmatter.Links) != 0 {
		t.Errorf("Links = %v, want empty", c.Frontmatter.Links)
	}
}

func TestParse_LinksMalformedShapeTolerated(t *testing.T) {
	// A mapping (or otherwise unexpected) shape must not fail the parse - it is
	// tolerated as an empty list so one bad concept cannot kill a bundle load.
	raw := []byte("---\ntype: T\ntitle: A\nlinks:\n  target: /b\n---\n\nbody")
	c, err := ParseBytes(raw, "a.md", "/tmp/a.md")
	if err != nil {
		t.Fatalf("ParseBytes should tolerate malformed links, got error: %v", err)
	}
	if len(c.Frontmatter.Links) != 0 {
		t.Errorf("Links = %v, want empty for malformed shape", c.Frontmatter.Links)
	}
}

func TestParse_ExtensionsPreserveVerbatimDatesAndLegacyTimestamp(t *testing.T) {
	raw := []byte(`---
type: Policy
title: Data Retention
timestamp: 2025-01-02T03:04:05Z
domain: compliance
handbook_reviewed: 2026-08-15
reviewed_at: 2026-08-15T14:30:00Z
milestones:
  - 2026-01-01
  - 2026-06-30
decision:
  id: ADR-042
  decided_on: 2026-08-10
  superseded_by: null
  governs:
    - /tables/users.md
---

body`)
	c, err := ParseBytes(raw, "policy.md", "/tmp/policy.md")
	if err != nil {
		t.Fatalf("ParseBytes: %v", err)
	}

	wantTS := time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC)
	if !c.Frontmatter.Timestamp.Equal(wantTS) {
		t.Errorf("Timestamp = %v, want %v", c.Frontmatter.Timestamp, wantTS)
	}
	if _, leaked := c.Frontmatter.Extensions["timestamp"]; leaked {
		t.Error("timestamp leaked into Extensions")
	}

	wantExt := map[string]any{
		"domain":            "compliance",
		"handbook_reviewed": "2026-08-15",
		"reviewed_at":       "2026-08-15T14:30:00Z",
		"milestones":        []any{"2026-01-01", "2026-06-30"},
		"decision": map[string]any{
			"id":            "ADR-042",
			"decided_on":    "2026-08-10",
			"superseded_by": nil,
			"governs":       []any{"/tables/users.md"},
		},
	}
	if !reflect.DeepEqual(c.Frontmatter.Extensions, wantExt) {
		t.Errorf("Extensions = %#v, want %#v", c.Frontmatter.Extensions, wantExt)
	}
}

func TestParse_ExtensionsEmptyWhenOnlySpecKeys(t *testing.T) {
	raw := []byte("---\ntype: Table\ntitle: Users\ntags: [auth]\nstatus: stable\n---\n\nbody")
	c, err := ParseBytes(raw, "users.md", "/tmp/users.md")
	if err != nil {
		t.Fatalf("ParseBytes: %v", err)
	}
	if len(c.Frontmatter.Extensions) != 0 {
		t.Errorf("Extensions = %#v, want empty", c.Frontmatter.Extensions)
	}
}

func TestParse_ExtensionsMergeKeyWithDate(t *testing.T) {
	raw := []byte(`---
type: Policy
_defaults: &defaults
  reviewed: 2026-08-15
  cadence: monthly
decision:
  <<: *defaults
  id: ADR-001
---

body`)
	c, err := ParseBytes(raw, "policy.md", "/tmp/policy.md")
	if err != nil {
		t.Fatalf("ParseBytes: %v", err)
	}
	decision, ok := c.Frontmatter.Extensions["decision"].(map[string]any)
	if !ok {
		t.Fatalf("decision = %#v, want map[string]any", c.Frontmatter.Extensions["decision"])
	}
	if decision["reviewed"] != "2026-08-15" || decision["cadence"] != "monthly" || decision["id"] != "ADR-001" {
		t.Errorf("decision = %#v", decision)
	}
}
