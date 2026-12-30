# okf

A Go CLI toolkit for the [Open Knowledge Format (OKF)](https://github.com/GoogleCloudPlatform/knowledge-catalog/blob/main/okf/SPEC.md) - a vendor-neutral format for representing data catalog knowledge as plain markdown files with YAML frontmatter.

`okf` creates, validates, lints, indexes, searches, and inspects OKF knowledge bundles. One static binary, no runtime dependencies, fast enough to validate millions of concepts.

## Why okf?

Google's reference OKF implementation is Python + Gemini + BigQuery - vendor-locked to Google's cloud. `okf` is the vendor-neutral alternative: a single Go binary that works anywhere, speaks JSON natively, and is designed to be driven by any AI agent on any provider.

**Agentic-first** means an AI agent can discover, understand, and drive the entire CLI without reading documentation or scraping text output. Three mechanisms make this work:

1. **`okf schema`** - emits a complete machine-readable description of every command: name, description, flags, arguments, output format, exit codes. One call and the agent knows the full CLI surface.

2. **JSON by default** - every command outputs structured JSON on stdout. No `--json` flag, no screen-scraping. Diagnostics go to stderr.

3. **Structured error envelopes** - all errors emit `{"error": {"kind":..., "code":..., "reason":..., "message":...}}` on stdout with a stable exit code. An agent can branch on the `kind` field to decide what to do next.

## Quick start

```bash
# Install with Homebrew (macOS/Linux)
brew install --cask okfcli/okf/okf

# Or with go install
go install github.com/okfcli/okf/cmd/okf@latest

# Or build from source
git clone https://github.com/okfcli/okf.git && cd okf && make build

# Create a bundle, add concepts, validate
okf init ./my-bundle
# ... write .md files into tables/, datasets/, playbooks/ ...
okf validate ./my-bundle
okf index ./my-bundle
okf graph ./my-bundle
```

## Use cases

### 1. AI-driven documentation pipeline

An AI agent creates a bundle, writes concept documents from a database schema or API spec, validates them, and generates navigation - all autonomously.

```bash
okf init ./bundles/mydb                              # start from scratch
# AI writes tables/users.md, tables/orders.md, datasets/ga4.md, ...
okf validate ./bundles/mydb                           # catch spec violations
okf lint ./bundles/mydb                               # flag missing recommended fields
okf index ./bundles/mydb                              # generate index.md files
okf graph ./bundles/mydb                              # verify cross-link structure
```

The CLI is the quality gate. The AI reads validation findings as JSON, fixes each one, re-validates. No human in the loop unless something needs a judgment call.

### 2. Knowledge catalog audit

A company inherits a large OKF bundle from a migration or acquisition. An AI agent inspects it for health and quality without reading a single file:

```bash
okf list ./bundles/catalog                            # what's in here?
okf lint ./bundles/catalog                            # what's missing recommended fields?
okf graph ./bundles/catalog                           # find orphan concepts (isolated nodes)
okf search ./bundles/catalog --type Table             # filter by type
okf search ./bundles/catalog --status deprecated      # find retired concepts
okf search ./bundles/catalog --stale                  # find expired concepts
okf backlinks ./bundles/catalog tables/users           # who depends on this concept?
okf show ./bundles/catalog tables/users               # read the full concept content
```

The agent produces a health report: orphans to fix, missing metadata to add, broken links to repair, dependency hotspots to document.

### 3. CI quality gate

Every PR that touches an OKF bundle runs `okf validate`. If it exits non-zero, the AI reads the findings and either fixes or comments on the PR:

```yaml
# .github/workflows/okf-check.yml
- run: okf validate ./bundles/ga4
# exit 1 -> parse findings -> fix or comment -> re-validate
```

The JSON error envelope makes this trivial to automate:

```json
{
  "error": {
    "kind": "validation",
    "code": 400,
    "reason": "validationError",
    "message": "load bundle ./bundles/ga4: parse notes/README.md: no YAML frontmatter block found"
  }
}
```

Broken cross-links are reported as warnings, never errors: OKF §6.1 says consumers must tolerate them because a link may point at not-yet-written knowledge, so they do not flip `valid` or the default exit code.

Every finding also carries a stable rule ID (`okf/<family>/<check>`, e.g. `okf/links/broken`, `okf/frontmatter/type-required`), so automation can suppress or route specific rules instead of matching message text.

#### Fail CI on selected warnings

Both `validate` and `lint` accept `--promote <rule-id>`. Each occurrence adds a rule to an initially empty set. A matching warning makes the command exit 1. For example, a commit hook can enforce footnotes while a scheduled job checks expiry even when nobody commits.

```sh
# On every commit
okf validate ./bundles/ga4 \
  --promote okf/sources/footnote-undefined \
  --promote okf/sources/footnote-unreferenced \
  --promote okf/sources/footnote-unmatched

# Weekly
okf validate ./bundles/ga4 --promote okf/lifecycle/stale
```

Promotion changes only the exit status. JSON counts, `valid`, and JSON and SARIF severities still describe the bundle under the spec. Ordinary errors still fail `validate` and are suppressed by `lint`. On `validate`, `--exit-zero` overrides failures from findings. Unknown IDs are usage errors (exit 4), even with `--exit-zero`. See the `promote` flag’s `values` in `okf schema validate` or `okf schema lint` for the IDs this binary recognizes.

#### CI code scanning

`validate` can emit [SARIF 2.1.0](https://docs.oasis-open.org/sarif/sarif/v2.1.0/sarif-v2.1.0.html) instead of JSON, which GitHub ingests natively: findings show up as annotations on pull requests and in the repository's Security tab. `--exit-zero` reports findings without failing the step, so the upload always runs:

```yaml
# .github/workflows/okf-scan.yml
- run: okf validate --format sarif --exit-zero ./bundles/ga4 > okf.sarif
- uses: github/codeql-action/upload-sarif@v3
  with:
    sarif_file: okf.sarif
```

### 4. Onboarding assistant

A new engineer joins a team. An AI agent walks them through the team's knowledge map:

```bash
okf list ./bundles/team                               # inventory
okf graph ./bundles/team                              # structure overview
okf show ./bundles/team tables/users                  # read a key concept
okf backlinks ./bundles/team tables/users             # what depends on it?
okf search ./bundles/team --tag auth                  # find related concepts
```

Progressive disclosure (index.md) lets the agent navigate level by level instead of loading the entire bundle.

## Authoring and checking a bundle

Run `okf describe ./bundle` to find local type and tag names. Use
`okf schema concept` for field conventions and `okf template --type Table`
for a draft. The template command returns JSON and writes no files. Replace
placeholders with verified facts. Keep unknown fields when editing and only
record a human verification after review.

For per-claim citations, match the Markdown footnote label to a stable
`sources[].id`. By default, concepts without source IDs can use ordinary
Markdown footnotes. To check every footnote and fail CI on unmatched labels,
run the following command.

```bash
okf validate ./bundle --strict-citations --promote okf/sources/footnote-unmatched
```

The same flags work with `lint`. Strict citations alone add warnings. The
rule catalog and JSON findings include suggestions where available.

Before regenerating navigation, run `okf index ./bundle --dry-run`. Each
entry reports `create`, `overwrite` or `unchanged`. Review every overwrite
for hand-written content. Running without the flag replaces those files.

## Masking credentials before sharing

`okf mask` finds credentials in known formats, such as cloud and API tokens,
private keys and passwords in URLs. It works offline and never changes the
bundle.

```bash
okf mask ./bundle                           # report where credentials are
okf mask ./bundle --output ./bundle-masked  # also write a copy without them
okf mask ./bundle | jq -e '.count == 0'     # fail a CI step on any finding
```

The report gives the path, line and column of each finding, never the
credential itself. A finding without a line is in the path. In the copy, the
word `REDACTED` replaces each credential, so YAML and JSON strings stay
strings. The copy leaves out everything the report lists under `skipped`:
hidden files, symbolic links, files that are not UTF-8 text and names that
contain a credential.

A count of 0 does not prove that a bundle is safe to share. Read the copy
first, and keep these limits in mind:

- Passwords without a known format are missed, as in `password: hunter2` or a
  sentence. So are encoded credentials.
- IBANs are masked too, as are payment card and US social security numbers in
  their usual grouping. Without the grouping, such a number can just as well be
  an ID or a quantity. It is then only masked if its label mentions a password,
  a card or the like, or if it has no label and the text since the last heading
  does.
- Some formats are broad, so a harmless name can match as well. For example,
  `rnd_monthly_active_users_by_region` looks like an API key.
- Masking a copy does not revoke anything. Replace every credential that was
  found, because the bundle and its Git history still contain it.

Detection comes from [portcullis](https://github.com/docker/portcullis).

## Commands

| Command | Description |
|---------|-------------|
| `okf schema [command]` | Print machine-readable CLI metadata, including file writes |
| `okf schema concept` | Inspect OKF 0.2 authoring fields and a citation example |
| `okf schema rules` | List validation rules, severities and available suggestions |
| `okf describe <bundle>` | Count concepts by type, tag, status and trust tier |
| `okf template [--type <name>]` | Return a draft in the JSON `markdown` field |
| `okf init <bundle>` | Create a new empty OKF bundle |
| `okf validate <bundle> [--strict-citations] [--promote <rule-id>]... [--format json\|sarif] [--exit-zero]` | Validate a bundle against the OKF spec (exit 1 on errors or promoted warnings) |
| `okf lint <bundle> [--strict-citations] [--promote <rule-id>]... [--format json\|sarif]` | Check recommended fields and style (warnings only) |
| `okf index <bundle> [--dry-run]` | Generate or preview index.md files |
| `okf list <bundle>` | List all concepts with ID, type, title, status, trust tier |
| `okf show <bundle> <concept-id>` | Show a single concept's full content as JSON |
| `okf search <bundle> [--tag] [--type] [--text] [--status] [--stale]` | Combine content and lifecycle filters |
| `okf backlinks <bundle> <concept-id>` | List concepts that link to a given concept |
| `okf graph <bundle>` | Print cross-link graph with nodes, edges, and stats |
| `okf mask <bundle> [--output <dir>]` | Report where credentials are and optionally write a masked copy |
| `okf version` | Print version |

## Exit codes

| Code | Meaning |
|------|---------|
| 0 | success |
| 1 | validation error (spec violation, non-concept markdown file, concept not found) or promoted warning |
| 2 | filesystem or I/O error |
| 3 | internal error (unexpected) |
| 4 | usage error (missing args, unknown command) |

## What is OKF?

OKF is an open format from Google for representing knowledge - the metadata, context, and curated insight that surrounds data and systems. A bundle is a directory of markdown files with YAML frontmatter:

```
my-bundle/
├── index.md                  # directory listing (auto-generated)
├── tables/
│   ├── index.md
│   ├── users.md              # a concept
│   └── orders.md             # a concept
├── datasets/
│   └── ga4.md                # a concept
└── playbooks/
    └── freshness.md          # a concept
```

Each concept has YAML frontmatter and a markdown body with cross-links:

```markdown
---
type: Table
title: Customer Orders
description: One row per completed customer order.
tags: [sales, orders, revenue]
---

# Schema

| Column | Type | Description |
|--------|------|-------------|
| order_id | UUID | Primary key |
| user_id | UUID | FK to [Users](/tables/users.md) |

# Joins

Joined with [users](/tables/users.md) on user_id.
```

The format is intentionally minimal: no schema registry, no central authority, no required tooling. If you can `cat` a file, you can read OKF; if you can `git clone` a repo, you can ship it.

## OKF v0.2 support

`okf` implements [OKF v0.2](https://github.com/GoogleCloudPlatform/knowledge-catalog/blob/main/okf/SPEC.md), which makes provenance, trust, lifecycle, and attestation first-class:

- **Provenance (§5.1)** - the `sources` family with per-source credibility signals (`author`, `usage_count`, `last_modified`) and `usage_window`; footnote labels are validated as join keys into `sources[].id` for per-claim attribution.
- **Trust (§5.2–5.3)** - `generated` and `verified` are parsed (a bare `verified` mapping is treated as a one-element list, as the spec requires) and every concept gets a derived trust tier: `unverified`, `machine-confirmed`, or `human-reviewed`.
- **Lifecycle (§5.4–5.5)** - `status` (draft/stable/deprecated, default stable) and `stale_after` (an RFC 3339 instant such as `2026-09-23T00:00:00Z`, or a `YYYY-MM-DD` date meaning midnight UTC); `validate` flags stale concepts and invalid values, and `show`/`list` expose the effective state.
- **Attested Computations (§10)** - the full contract (`runtime`, `parameters`, `computation`, `executor`, `attester`) is parsed and validated: `runtime` is required, the computation must exist inline or as a file, and contract paths that point at missing files are flagged.
- **Actor convention (§7)** - `generated.by` and `verified[].by` are checked against `human:<id>`, `process:<id>`, and `<producer>/<version>` forms.
- **Versioning (§12)** - `okf init` declares `okf_version: "0.2"` in the root `index.md`; `okf index` preserves an existing declaration when regenerating.
- **v0.1 compatibility (§13)** - legacy `timestamp` and `# Citations` are still consumed (with migration warnings), and `generated.at` falls back to `timestamp`.

Graph and backlinks also follow §6.2 path-valued references: `sources[].resource`, `computation`, `executor.resource`, and `attester.resource` that resolve to concepts become derivation edges.

All four reference bundles in the upstream repository (acme_retail, crypto_bitcoin, ga4, stackoverflow) load and validate with zero errors.

## Project status

Early development. The CLI surface is functional:

- `schema`, `describe`, `template`, `init`, `validate`, `lint`, `index`, `list`, `show`, `search`, `backlinks`, `graph`, `mask`, `version`

Planned:

- `okf serve` - local HTTP server to browse a bundle interactively
- `okf render` - export a bundle as a self-contained HTML file
- `okf-go` - Go library package for embedding in applications

## License

Apache 2.0 - matching the upstream [Google knowledge-catalog](https://github.com/GoogleCloudPlatform/knowledge-catalog) repository.