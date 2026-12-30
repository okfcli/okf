// Package mask finds credentials in the text files of a bundle and writes a
// copy of the bundle without them.
package mask

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/docker/portcullis"
)

// Marker replaces every credential. It is a plain word because
// portcullis.Marker, "[REDACTED]", is a list when it stands alone in YAML.
const Marker = "REDACTED"

// Finding tells where a credential is. It never carries any part of it, so a
// report is safe to log. Without a line, the credential is in the path itself.
type Finding struct {
	Path   string `json:"path"`
	Line   int    `json:"line,omitempty"`
	Column int    `json:"column,omitempty"` // counted in characters
}

// Skipped names a file or directory that was not checked and that a copy
// leaves out.
type Skipped struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

// Report is the result of a scan.
type Report struct {
	Findings []Finding
	Skipped  []Skipped
	Files    int // files checked

	root   fs.FileInfo
	copies []file
}

// file is the masked version of a file.
type file struct {
	path string
	mode fs.FileMode
	text string
}

// Scan checks every text file below root without changing anything. It reads
// files as plain text, so the bundle doesn't have to be valid.
func Scan(root string) (*Report, error) {
	info, err := os.Stat(root)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%s is not a directory", root)
	}
	r := &Report{Findings: []Finding{}, Skipped: []Skipped{}, root: info}
	fsys := os.DirFS(root)
	err = fs.WalkDir(fsys, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || path == "." {
			return err
		}
		reason, name := "", Text(path)
		switch {
		case strings.HasPrefix(d.Name(), "."):
			reason = "hidden"
		case name != path:
			reason = "credential in the name"
			r.Findings = append(r.Findings, Finding{Path: name})
		case d.IsDir():
			return nil
		case !d.Type().IsRegular():
			reason = "not a regular file"
		default:
			if reason, err = r.scanFile(fsys, path, d); err != nil {
				return err
			}
		}
		if reason != "" {
			r.Skipped = append(r.Skipped, Skipped{name, reason})
			if d.IsDir() {
				return fs.SkipDir
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return r, nil
}

// scanFile adds the findings in a file and its masked text to the report, or
// returns the reason to skip the file.
func (r *Report) scanFile(fsys fs.FS, path string, d fs.DirEntry) (skip string, err error) {
	info, err := d.Info()
	if err != nil {
		return "", err
	}
	data, err := fs.ReadFile(fsys, path)
	if err != nil {
		return "", err
	}
	if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return "not UTF-8 text", nil
	}
	text := string(data)
	masked, starts := mask(text)
	line, column, end := 1, 1, 0
	for _, start := range starts {
		gap := text[end:start]
		if i := strings.LastIndexByte(gap, '\n'); i >= 0 {
			line += strings.Count(gap, "\n")
			column = 1
			gap = gap[i+1:]
		}
		column += utf8.RuneCountInString(gap)
		r.Findings = append(r.Findings, Finding{path, line, column})
		end = start
	}
	r.Files++
	r.copies = append(r.copies, file{path, info.Mode().Perm(), masked})
	return "", nil
}

// Write saves the masked files in dir, which must not exist yet and must not
// be inside the bundle.
func (r *Report) Write(dir string) error {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	if inside(abs, r.root) {
		return errors.New("directory is inside the bundle")
	}
	dir = filepath.Clean(dir)
	if err := os.MkdirAll(filepath.Dir(dir), 0750); err != nil {
		return err
	}
	if err := os.Mkdir(dir, 0750); err != nil {
		return err
	}
	for _, f := range r.copies {
		path := filepath.Join(dir, filepath.FromSlash(f.path))
		if err := os.MkdirAll(filepath.Dir(path), 0750); err != nil {
			return err
		}
		if err := os.WriteFile(path, []byte(f.text), f.mode); err != nil {
			return err
		}
	}
	return nil
}

// inside reports whether an absolute path, which need not exist yet, is below
// root.
func inside(path string, root fs.FileInfo) bool {
	for {
		if resolved, err := filepath.EvalSymlinks(path); err == nil {
			path = resolved
		}
		if info, err := os.Stat(path); err == nil && os.SameFile(info, root) {
			return true
		}
		parent := filepath.Dir(path)
		if parent == path {
			return false
		}
		path = parent
	}
}

// Text returns text with every credential replaced by Marker.
func Text(text string) string {
	masked, _ := mask(text)
	return masked
}

// mask replaces the credentials in text and returns where each one started.
func mask(text string) (masked string, starts []int) {
	var b strings.Builder
	end := 0
	read, named := 0, false // whether the text since the last heading names a credential
	inJSON := false         // whether the last credential was a number in JSON
	for _, s := range find(text) {
		if s.number {
			// In YAML and code, "#" starts a comment, without an empty line.
			section := text[read:s.start]
			if i := max(strings.LastIndex(section, "\n\n#"), strings.LastIndex(section, "\n\r\n#")); i >= 0 {
				section, named = section[i:], false
			}
			read, named = s.start, named || namesCredential(section)
			isCredential := named
			if l := label(text[:s.start]); l != "" {
				isCredential = namesCredential(l)
			}
			if !isCredential || intPart.MatchString(text[max(0, s.start-2):s.start]) || fraction.MatchString(text[s.end:]) {
				continue
			}
		}
		before, marker := text[end:s.start], Marker
		inJSON = s.number && jsonAfter.MatchString(text[s.end:]) &&
			(jsonBefore.MatchString(before) || inJSON && jsonBetween.MatchString(before))
		if inJSON {
			// The number becomes a string, which can't have a sign.
			before, marker = strings.TrimSuffix(before, "-"), `"`+Marker+`"`
		}
		b.WriteString(before)
		b.WriteString(marker)
		starts = append(starts, s.start)
		end = s.end
	}
	b.WriteString(text[end:])
	return b.String(), starts
}

// label returns the label directly in front of a value, as in "Order ID: 5".
func label(before string) string {
	const quotes = "\"'*`"
	before = strings.TrimRight(before, quotes+" \t-")
	name := strings.TrimRight(before, ":=")
	if name == before {
		return ""
	}
	name = strings.TrimRight(name, quotes+" \t\r\n")
	return name[strings.LastIndexAny(name, quotes+"\n:=|,;()[]{}")+1:]
}

// namesCredential reports whether text mentions a password, a card or the like,
// which makes a number a credential.
func namesCredential(text string) bool {
	// The expression is slow, so look for a part of each word first.
	lower := strings.ToLower(text)
	for _, part := range []string{"pass", "pwd", "secret", "credential", "api", "access", "auth", "security", "recovery", "backup", "card", "pin", "ssn", "visa", "amex"} {
		if strings.Contains(lower, part) {
			return credentialWord.MatchString(text)
		}
	}
	return false
}

// span is the byte range of a match.
type span struct {
	start, end int
	number     bool // could also be an ID or a quantity
}

// find returns the matches in text in order, without overlaps.
func find(text string) []span {
	found := append(findKeys(text), findURLPasswords(text)...)

	// Where matches overlap, portcullis.Find reports only the longest one.
	// Blanking the start of a match uncovers what it was hiding, so search
	// again until nothing new turns up. No pattern can start with "<".
	const blank = '<'
	rest := []byte(markup.Replace(text))
	for more := true; more; {
		more = false
		for _, m := range portcullis.Find(string(rest)) {
			if rest[m.Start] == blank {
				continue
			}
			rest[m.Start] = blank
			more = true
			if s, ok := trim(text, m.Start, m.End); ok {
				found = append(found, s)
			}
		}
	}

	slices.SortFunc(found, func(a, b span) int { return a.start - b.start })
	merged := found[:0]
	for _, s := range found {
		if last := len(merged) - 1; last >= 0 && s.start <= merged[last].end {
			merged[last].end = max(merged[last].end, s.end)
			merged[last].number = merged[last].number && s.number
		} else {
			merged = append(merged, s)
		}
	}
	return merged
}

// findKeys returns private keys, including those that portcullis misses: with
// header lines, in a Markdown quote, split into several strings or cut off.
func findKeys(text string) []span {
	var found []span
	for _, m := range privateKey.FindAllStringSubmatchIndex(text, -1) {
		start, end := m[2], m[3]
		if body, rest, _ := strings.Cut(text[end:], "-----"); strings.HasPrefix(rest, "END ") {
			end += len(body)
		}
		start, end = trimSpace(text, start, end)
		found = append(found, span{start: start, end: end})
	}
	return found
}

// findURLPasswords returns the passwords in URLs with any scheme.
func findURLPasswords(text string) []span {
	var found []span
	for _, m := range urlUser.FindAllStringIndex(text, -1) {
		rest := text[m[1]:min(len(text), m[1]+maxContext)]
		end := strings.IndexAny(rest, "@ \t\r\n")
		if end <= 0 || rest[end] != '@' || rest[:end] == Marker || notPassword.MatchString(rest[:end]) || strings.HasPrefix(rest[end:], "@sha256:") {
			continue
		}
		// The password itself can contain an "@".
		for !host.MatchString(rest[end:]) {
			next := strings.IndexAny(rest[end+1:], "@ \t\r\n\"'`,<>]|\\") + 1
			if next == 0 || rest[end+next] != '@' {
				break
			}
			end += next
		}
		found = append(found, span{start: m[1], end: m[1] + end})
	}
	return found
}

// trim narrows a match to the credential itself, or widens it to all of it. It
// returns false if the match is not a credential.
func trim(text string, start, end int) (s span, ok bool) {
	value := text[start:end]
	if strings.Trim(value, "0123456789 \t\r\n-") == "" {
		// The pattern for cards also joins numbers in different lines or
		// columns. The shortest number that can be a credential has 9 digits.
		value, _, _ = strings.Cut(value, "\n")
		value, _, _ = strings.Cut(value, "\t")
		return span{start, start + len(value), !grouped.MatchString(value)}, len(value) >= 9
	}
	isToken := func(m portcullis.Match) bool { return m.Value == value }
	if strings.HasPrefix(text[end:], "@") && !slices.ContainsFunc(portcullis.Find(value), isToken) {
		// The password in a database URL. These patterns also match a port and
		// the text up to an e-mail address, so leave it to findURLPasswords.
		return span{}, false
	}
	// Some patterns include line breaks, quotes or the name in front of a
	// quoted value.
	const quotes = "\"'`"
	start, end = trimSpace(text, start, end)
	end = start + len(strings.TrimRight(text[start:end], quotes))
	start += strings.LastIndexAny(text[start:end], quotes) + 1
	// Patterns with a fixed length leave the tail of a longer credential.
	end += len(tail.FindString(text[end:min(len(text), end+maxContext)]))
	value = text[start:end]
	return span{start: start, end: end}, value != Marker && !word.MatchString(value)
}

// trimSpace leaves out white space and Markdown quote marks at both ends.
func trimSpace(text string, start, end int) (int, int) {
	const space = " \t\r\n>"
	end = start + len(strings.TrimRight(text[start:end], space))
	return end - len(strings.TrimLeft(text[start:end], space)), end
}

// maxContext limits how many bytes after a match are looked at.
const maxContext = 5000

var (
	// privateKey matches the first line of a private key and the lines of key
	// data that follow it. Without them, the first line is only mentioned.
	privateKey = regexp.MustCompile(`-----BEGIN [A-Z0-9 ]*PRIVATE KEY(?: BLOCK)?-----(` +
		`(?:` + keyGap + `*(?:Proc-Type|DEK-Info|Version|Comment|Hash|Charset|MessageID): .*?)*` +
		`(?:` + keyGap + `*[A-Za-z0-9+/]{40,}={0,2})+` +
		`(?:(?:\r?\n|\\[nr])[ \t"'>]*[A-Za-z0-9+/]+(?:={1,2}|\s*(?m:$)))?)`)

	// urlUser matches a URL up to its password or port.
	urlUser = regexp.MustCompile(":(?:\\\\?/){2}[^\\s:/?#\"'`,;()\\[\\]]*:")
	// notPassword matches a port and the text after it, a placeholder, or text
	// that goes on after the end of a JSON string.
	notPassword = regexp.MustCompile(`^(?:\d{2,5}` + urlEnd +
		`|(?:\$[A-Z_][A-Z0-9_]*|[$#]?\{+\$?[\w.]*\}+|<[^>]*>|%[A-Z_]+%|%s|[*.xX]+)(?:` + urlEnd + `|$)` +
		`|.*"[]},:])`)
	// host matches a host name that nothing but a port or path follows.
	host = regexp.MustCompile(`^@(?:localhost|(?:[\w-]+\.)+[\w-]+)(?:[^\w.~!$&*+=%^@-]|$)`)

	// markup replaces formatting between a name and its value, which the
	// patterns don't expect, by something of the same length.
	markup = strings.NewReplacer("`", `"`, "*", " ", "|", ":", `\"`, "  ")

	// word matches an ordinary word. Some patterns accept any 16 letters in
	// the right place.
	word = regexp.MustCompile(`^[A-Za-z][a-z]*$`)

	tail = regexp.MustCompile(`^(?:[-_+=]?[A-Za-z0-9]|/[A-Za-z0-9+/_-]{20})*`)

	// grouped matches social security and payment card numbers in their usual
	// notation, which hardly anything else has.
	grouped = regexp.MustCompile(`^(?:\d{3}-\d{2}-\d{4}|\d{4}(?:[ -]\d{4}){3}(?:[ -]\d{1,3})?|\d{4}[ -]\d{6}[ -]\d{4,5})$`)

	// These match what surrounds a number that is part of a decimal.
	intPart  = regexp.MustCompile(`\d\.$`)
	fraction = regexp.MustCompile(`^\.\d`)

	// credentialWord belongs to namesCredential.
	credentialWord = regexp.MustCompile(`(?i)pass(?:word|wort|code|phrase|wd)|pwd|secret|credential|` +
		`(?:api|access|auth|security|recovery|backup)[ _-]?(?:code|key|token)|` +
		`social.?security|(?:credit|debit|bank).?card|card.?n(?:o|um)|` +
		`(?:(?:\b|_)(?:pin|card|ssn|visa|mastercard|amex)|(?-i:[a-z](?:P(?:in|IN)|Card|S(?:sn|SN))))s?(?:\b|_|(?-i:[A-Z]))`)

	// These match the text around a number in JSON. Only values that are not
	// strings may come between it and the last quote.
	jsonBefore  = regexp.MustCompile(`(?:^|[^\\])"[]}\s]*[:,]` + jsonValues + `$`)
	jsonBetween = regexp.MustCompile(`^` + jsonValues + `$`)
	jsonAfter   = regexp.MustCompile(`^\s*(?:[],}]|$)`)
)

const (
	keyGap     = `(?:\\[nrt]|<br ?/?>|[\s"'\\+>#*,/])`
	urlEnd     = "[/?#\"'`,;)\\]}<>|\\\\]"
	jsonValues = `(?:[][{}\s\d.,eE+-]|null|true|false)*`
)
