package main

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/okfcli/okf/internal/cerr"
	"github.com/okfcli/okf/internal/concept"
	"github.com/okfcli/okf/internal/validate"
)

func statuses() []string { return slices.Sorted(maps.Keys(concept.ValidStatuses)) }

func conceptSchema() map[string]any {
	event := map[string]string{"by": "human:<id>, process:<id> or <producer>/<version>", "at": "ISO 8601 datetime with explicit offset"}
	return map[string]any{
		"okf_version":    "0.2",
		"spec":           "https://github.com/GoogleCloudPlatform/knowledge-catalog/blob/main/okf/SPEC.md",
		"required":       []string{"type"},
		"recommended":    []string{"title", "description", "resource", "tags"},
		"reserved_files": []string{"index.md", "log.md"},
		"extensions":     "Preserve unknown frontmatter fields. show and list expose them under extra when present.",
		"fields": map[string]any{
			"type":         map[string]string{"type": "string", "description": "Nonempty, open vocabulary. Reuse types from okf describe."},
			"title":        "string",
			"description":  "one sentence",
			"tags":         "list of strings",
			"resource":     "canonical URI for a concrete asset, omit for abstract ideas",
			"status":       map[string]any{"enum": statuses(), "default": "stable"},
			"stale_after":  map[string]string{"format": "ISO 8601 datetime with explicit offset", "example": "2027-03-04T17:30:00Z", "cli_extension": "YYYY-MM-DD means midnight UTC"},
			"sources":      map[string]any{"type": "array", "required": []string{"resource"}, "optional": []string{"id", "title", "author", "usage_count", "last_modified", "usage_window"}},
			"usage_window": map[string]string{"from": "datetime with offset", "to": "datetime with offset"},
			"generated":    map[string]any{"fields": event, "required": []string{"by"}},
			"verified":     map[string]any{"event": event, "shape": "one event or a list", "guidance": "Record only confirmed reviews. A human: verifier establishes human-reviewed trust."},
		},
		"attested_computation": map[string]any{"type": concept.TypeAttestedComputation, "required": []string{"runtime"}, "optional": []string{"parameters", "computation", "executor", "attester"}, "guidance": "Use an approved computation path or inline Computation section. Supply only declared parameter values."},
		"links":                "Use [title](/folder/name.md) from the bundle root or a path relative to the current concept.",
		"citation":             map[string]string{"join": "Match each claim footnote label to sources[].id", "example": "---\ntype: Reference\nsources: [{id: policy, resource: https://example.org/policy}]\n---\nClaim.[^policy]\n\n[^policy]: Policy", "check": "okf validate <bundle> --strict-citations"},
	}
}

func ruleCatalog() []validate.RuleInfo {
	ids := validate.RuleIDs()
	rules := make([]validate.RuleInfo, 0, len(ids))
	for _, id := range ids {
		rules = append(rules, validate.Rule(id))
	}
	return rules
}

func runDescribe(args []string) {
	if len(args) != 1 {
		exitErr(cerr.Usage("usage: okf describe <bundle>"))
	}
	b := mustBundle("describe", args)
	types, tags, status, trust := map[string]int{}, map[string]int{}, map[string]int{}, map[string]int{}
	for _, c := range b.Concepts {
		fm := &c.Frontmatter
		types[fm.Type]++
		trust[fm.TrustTier()]++
		status[fm.EffectiveStatus()]++
		seen := map[string]bool{}
		for _, tag := range fm.Tags {
			if !seen[tag] {
				tags[tag]++
				seen[tag] = true
			}
		}
	}
	outputJSON(map[string]any{"command": "describe", "bundle": b.Root, "concepts": len(b.Concepts), "types": types, "tags": tags, "status": status, "trust": trust})
}

func runTemplate(args []string) {
	typ := "Reference"
	if len(args) > 0 {
		if len(args) != 2 || args[0] != "--type" || strings.TrimSpace(args[1]) == "" || strings.ContainsAny(args[1], "\r\n") {
			exitErr(cerr.Usage("usage: okf template [--type <name>]"))
		}
		typ = args[1]
	}
	extra, body := "", "# Context\n\nDescribe the concept.\n\n# Details"
	switch typ {
	case "Table":
		body = "# Schema\n\n| Column | Type | Description |\n|---|---|---|\n| example | string | Replace me |\n\n# Examples"
	case "Playbook":
		body = "# Trigger\n\nDescribe the trigger.\n\n# Steps\n\n1. Replace with the first step."
	case "Meeting Note":
		body = "# Context\n\n# Decisions\n\n# Next steps"
	case concept.TypeAttestedComputation:
		extra = "runtime: REPLACE_WITH_APPROVED_RUNTIME\n"
		body = "# Computation\n\nInsert the approved computation here before use."
	}
	md := fmt.Sprintf("---\ntype: %s\ntitle: Replace with a title\ndescription: Summarize in one sentence.\ntags: [topic]\nstatus: draft\n%s---\n\n%s\n", strconv.Quote(typ), extra, body)
	outputJSON(map[string]string{"command": "template", "markdown": md})
}
