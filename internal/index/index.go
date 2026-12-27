// Package index generates index.md files for OKF bundle directories.
// Per OKF spec §6, index.md provides a directory listing for progressive
// disclosure - agents and humans navigate one level at a time.
package index

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/okfcli/okf/internal/concept"
)

// Generate writes index.md files into every subdirectory of the bundle root
// that contains concept documents. Existing index.md files are overwritten.
// The bundle root itself gets an index.md too.
func Generate(root string) error {
	return walkIndexes(root, func(path string, content []byte) error { return os.WriteFile(path, content, 0644) })
}

// Change describes one index that Generate would write.
type Change struct {
	Path   string `json:"path"`
	Action string `json:"action"`
}

// Preview renders the same indexes as Generate without modifying the bundle.
func Preview(root string) ([]Change, error) {
	changes := []Change{}
	err := walkIndexes(root, func(path string, content []byte) error {
		old, err := os.ReadFile(path)
		action := "overwrite"
		switch {
		case errors.Is(err, fs.ErrNotExist):
			action = "create"
		case err != nil:
			return err
		case bytes.Equal(content, old):
			action = "unchanged"
		}
		changes = append(changes, Change{path, action})
		return nil
	})
	return changes, err
}

type indexVisitor func(string, []byte) error

func walkIndexes(root string, visit indexVisitor) error {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	return filepath.WalkDir(absRoot, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			return nil
		}
		// Skip hidden directories.
		if d.Name() != filepath.Base(absRoot) && strings.HasPrefix(d.Name(), ".") {
			return filepath.SkipDir
		}
		return generateForDir(absRoot, path, visit)
	})
}

func generateForDir(root, dir string, visit indexVisitor) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}

	var concepts []conceptInfo
	var subdirs []string
	for _, e := range entries {
		if e.IsDir() {
			if strings.HasPrefix(e.Name(), ".") {
				continue
			}
			// Only include subdirs that contain .md files (recursively).
			if hasMarkdownFiles(filepath.Join(dir, e.Name())) {
				subdirs = append(subdirs, e.Name())
			}
			continue
		}
		if !strings.HasSuffix(e.Name(), ".md") {
			continue
		}
		if concept.ReservedNames[strings.ToLower(e.Name())] {
			continue // don't list index.md/log.md in themselves
		}
		info, err := parseConceptInfo(filepath.Join(dir, e.Name()))
		if err != nil {
			return fmt.Errorf("parse %s: %w", e.Name(), err)
		}
		concepts = append(concepts, info)
	}

	if len(concepts) == 0 && len(subdirs) == 0 {
		return nil // nothing to index
	}

	sort.Slice(concepts, func(i, j int) bool { return concepts[i].title < concepts[j].title })
	sort.Strings(subdirs)

	var sb strings.Builder
	relDir, _ := filepath.Rel(root, dir)
	relDir = filepath.ToSlash(relDir)
	// A bundle-root index.md may declare okf_version in a frontmatter block -
	// the only frontmatter an index file is permitted to carry (OKF §8, §12).
	// Regeneration preserves an existing declaration; it never adds one, since
	// the bundle may deliberately target an older revision.
	if relDir == "." {
		if ver := rootOKFVersion(filepath.Join(dir, "index.md")); ver != "" {
			fmt.Fprintf(&sb, "---\nokf_version: %q\n---\n\n", ver)
		}
	}
	sb.WriteString("# Index\n\n")
	if relDir == "." {
		sb.WriteString("Bundle root.\n\n")
	} else {
		fmt.Fprintf(&sb, "Directory: `%s/`\n\n", relDir)
	}

	if len(concepts) > 0 {
		sb.WriteString("## Concepts\n\n")
		sb.WriteString("| Title | Type | Description |\n")
		sb.WriteString("|-------|------|-------------|\n")
		for _, c := range concepts {
			desc := c.description
			// Truncate by rune, not byte: byte slicing splits multi-byte
			// characters (e.g. Chinese) into invalid UTF-8.
			if runes := []rune(desc); len(runes) > 80 {
				desc = string(runes[:77]) + "..."
			}
			fmt.Fprintf(&sb, "| [%s](%s) | %s | %s |\n", c.title, c.filename, c.typeName, desc)
		}
		sb.WriteString("\n")
	}

	if len(subdirs) > 0 {
		sb.WriteString("## Subdirectories\n\n")
		for _, s := range subdirs {
			fmt.Fprintf(&sb, "- [%s/](%s/index.md)\n", s, s)
		}
		sb.WriteString("\n")
	}

	indexPath := filepath.Join(dir, "index.md")
	return visit(indexPath, []byte(sb.String()))
}

// rootOKFVersion reads an existing root index.md and returns its declared
// okf_version, or "" when the file or declaration is absent.
func rootOKFVersion(path string) string {
	c, err := concept.ParseReserved(path, "index.md")
	if err != nil {
		return ""
	}
	if v, ok := c.Frontmatter.Extensions["okf_version"]; ok {
		return fmt.Sprintf("%v", v)
	}
	return ""
}

type conceptInfo struct {
	filename    string
	title       string
	typeName    string
	description string
}

func parseConceptInfo(path string) (conceptInfo, error) {
	c, err := concept.Parse(path, filepath.Base(path))
	if err != nil {
		return conceptInfo{filename: filepath.Base(path), title: filepath.Base(path)}, nil
	}
	title := c.Frontmatter.Title
	if title == "" {
		title = strings.TrimSuffix(filepath.Base(path), ".md")
	}
	return conceptInfo{
		filename:    filepath.Base(path),
		title:       title,
		typeName:    c.Frontmatter.Type,
		description: c.Frontmatter.Description,
	}, nil
}

// hasMarkdownFiles reports whether dir (recursively) contains any .md files
// other than reserved ones.
func hasMarkdownFiles(dir string) bool {
	found := false
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if !d.IsDir() && strings.HasSuffix(d.Name(), ".md") && !concept.ReservedNames[strings.ToLower(d.Name())] {
			found = true
			return filepath.SkipAll
		}
		return nil
	})
	return found
}
