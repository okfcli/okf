package mask

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"go.yaml.in/yaml/v4"
)

// fake returns a made-up credential. It is put together at run time to keep
// secret scanners from flagging this file.
func fake(prefix string, n int) string {
	return prefix + strings.Repeat("4b1d9f7a3c", 10)[:n]
}

// check masks text, then makes sure that there is nothing left to mask.
func check(t *testing.T, text, want string) {
	t.Helper()
	got := Text(text)
	if got != want {
		t.Errorf("Text(%q)\n got %q\nwant %q", text, got, want)
	}
	if again, found := mask(got); again != got || len(found) != 0 {
		t.Errorf("second pass found %d in %q and returned %q", len(found), got, again)
	}
}

func TestText(t *testing.T) {
	token, aws, key := fake("glpat-", 20), fake("", 40), fake("", 64)+"\n"+fake("", 48)
	for _, tc := range []struct{ name, text, secret string }{
		{"no credential", "Tokens expire after 30 days.", token},
		{"prose", "Call it with $, then wait.", token},
		{"text before and after", "Schlüssel für Zoë 🔑 $ läuft ab.", token},
		{"longer than the pattern", "_$_ expired.", token + "9x-4b_1d"},
		{"longer than the pattern in base64", "FLY_API_TOKEN=$", fake("FlyV1 fm2_", 60) + "/" + fake("", 60) + "+4b1d"},
		{"name and value in a Markdown table", "| AWS_SECRET_ACCESS_KEY | $ |", aws},
		{"name and value in Markdown emphasis", "**AWS_SECRET_ACCESS_KEY**: `$`", aws},
		{"name and value in a JSON string", `"{\"aws_secret_access_key\": \"$\"}"`, aws},
		{"Windows line ends", "a\r\n$\r\nb\r\n", token},
		{"database URL", "postgres://app:$@db.example/orders", "it's/a\"p@ssword"},
		{"database URL with a driver", "postgresql+asyncpg://app:$@db.example", "%40hunter2"},
		{"database URL with a default value", "postgres://app:$@db:5432/orders", "${DB_PASSWORD:-hunter2}"},
		{"web address", `{"url":"https://me:$@example.org/a?b=c@d","mail":"ops@example.org"}`, "p@ss-w0rd@1#"},
		{"web address with a long token", "https://aws:$@registry.example/npm/", strings.Repeat(fake("", 100), 20)},
		{"URL as link text", "[ftp://me:$@files.example](mailto:ops@example.org)", "hunter2"},
		{"URL with an e-mail address as user", "smtp://ops@example.org:$@smtp.example:587", "hunter2"},
		{"URL with escaped slashes", `{"url":"redis:\/\/:$@cache.example"}`, "hunter2"},
		{"URL after one without a password", `{"api":"http://localhost:8080/v1","db":"mysql://app:$@db","mail":"ops@example.org"}`, "hunter2"},
		{"token as user name", "https://$@git.example/repo.git", token},
		{"token in text that looks like a password", `{"db":"mysql://db.example:3306/x","token":"$","mail":"ops@example.org"}`, token},
		{"quoted value of a named token", "dropbox_token = \"$\"", fake("", 15)},
		{"token that needs quotes, in Markdown", "Use `$`.", fake("live_", 40)},
		{"private key", "-----BEGIN RSA PRIVATE KEY-----\n$\n-----END RSA PRIVATE KEY-----\n", key},
		{"encrypted private key", "-----BEGIN RSA PRIVATE KEY-----\n$\n-----END RSA PRIVATE KEY-----\n", "Proc-Type: 4,ENCRYPTED\n\n" + key},
		{"PGP private key", "-----BEGIN PGP PRIVATE KEY BLOCK-----\r\n$\r\n-----END PGP PRIVATE KEY BLOCK-----", "Version: GnuPG v2\r\n\r\n" + key + "\r\n=4b1d"},
		{"private key in a quote", "> -----BEGIN PRIVATE KEY-----\n> $\n> -----END PRIVATE KEY-----", strings.ReplaceAll(key, "\n", "\n> ")},
		{"private key in several strings", `k := "-----BEGIN PRIVATE KEY-----$-----END PRIVATE KEY-----"`, "\\n\" +\n\t\"" + strings.ReplaceAll(key, "\n", "\\n\" +\n\t\"") + "\\n\" +\n\t\""},
		{"encrypted private key in JSON", `{"key": "-----BEGIN RSA PRIVATE KEY-----$-----END RSA PRIVATE KEY-----", "sha256": "` + fake("", 64) + `"}`, strings.ReplaceAll("\nProc-Type: 4,ENCRYPTED\n\n"+key+"\n", "\n", `\n`)},
		{"private key in a table", "|-----BEGIN PRIVATE KEY-----$>-----END PRIVATE KEY-----|", "<br>" + strings.ReplaceAll(key, "\n", "<br>") + "<br"},
		{"private key in a list", `["-----BEGIN PRIVATE KEY-----$-----END PRIVATE KEY-----"]`, `", "` + strings.ReplaceAll(key, "\n", `", "`) + `", "4b1d==", "`},
		{"cut off private key", "-----BEGIN PRIVATE KEY-----\n$\n\n# Lost\n\nThe rest.", key},
		{"cut off private key in YAML", "key: |\n  -----BEGIN PRIVATE KEY-----\n  $\nname: demo", strings.ReplaceAll(key, "\n", "\n  ") + "\n  4b1d"},
		{"private key after a mention", "It starts with `-----BEGIN PRIVATE KEY-----`:\n\n-----BEGIN PRIVATE KEY-----\n$\n-----END PRIVATE KEY-----", key},
		{"payment card", "Paid with $ in May.", "4242 4242 4242 4242"},
		{"payment card in a list", "1. $\n2. Next", "4621 6332 6726 0478"},
		{"payment card in a column", "$\t2", "4621 6332 6726 0478"},
		{"social security number", "ID on file: $", "219-09-9999"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			check(t, strings.ReplaceAll(tc.text, "$", tc.secret), strings.ReplaceAll(tc.text, "$", Marker))
		})
	}
}

// Where matches overlap, portcullis.Find reports only the longest one, which
// would leave the start of the first token here.
func TestTextOverlappingCredentials(t *testing.T) {
	a, b := fake("xoxb-1234567890123-1234567890123-", 24), fake("hvs.", 95)
	check(t, a+b, Marker)
	check(t, b+a, Marker)
	check(t, a+b+a+b, Marker)
	check(t, a+" "+b+","+b, Marker+" "+Marker+","+Marker)
}

// portcullis.Marker, "[REDACTED]", would turn an unquoted string into a list.
func TestTextKeepsYAMLNodes(t *testing.T) {
	token := fake("glpat-", 20)
	for _, doc := range []string{
		"title: $",
		"title: \"$\"",
		"title: '$'",
		"tags: [$, demo]",
		"tags:\n  - $\n  - demo",
		"x_service: {token: $, name: demo}",
		"x_service: {dsn: redis://:$@cache.example/0, name: demo}",
		"x_note: |\n  Call it with $\n  every day.",
	} {
		before := strings.ReplaceAll(doc, "$", token)
		check(t, before, strings.ReplaceAll(doc, "$", Marker))
		if got, want := nodes(t, Text(before)), nodes(t, before); got != want {
			t.Errorf("%q: nodes changed\nfrom %s\n  to %s", doc, want, got)
		}
	}
}

// nodes returns the kinds and tags of the nodes in a YAML document.
func nodes(t *testing.T, doc string) string {
	t.Helper()
	var root yaml.Node
	if err := yaml.Unmarshal([]byte(doc), &root); err != nil {
		t.Fatalf("%q: %v", doc, err)
	}
	var describe func(n *yaml.Node) string
	describe = func(n *yaml.Node) string {
		s := fmt.Sprint(n.Kind, n.ShortTag())
		for _, c := range n.Content {
			s += "(" + describe(c) + ")"
		}
		return s
	}
	return describe(&root)
}

// Some patterns include the quotes around a token.
func TestTextKeepsJSONStrings(t *testing.T) {
	for _, tc := range []struct{ secret, want string }{
		{fake("glpat-", 20), Marker},
		{fake("duffel_test_", 43), Marker},
		{fake("live_", 40), Marker},
		{fake("eyJrIjoi", 80), Marker},
		{"-----BEGIN PRIVATE KEY-----\n" + fake("", 64) + "\n-----END PRIVATE KEY-----\n", "-----BEGIN PRIVATE KEY-----" + Marker + "-----END PRIVATE KEY-----\n"},
	} {
		type record struct{ Name, Value string }
		line, err := json.Marshal(record{"a", tc.secret})
		if err != nil {
			t.Fatal(err)
		}
		jsonl := string(line) + "\n" + string(line) + "\n"
		masked := Text(jsonl)
		check(t, masked, masked)
		for l := range strings.Lines(masked) {
			var got record
			if err := json.Unmarshal([]byte(l), &got); err != nil {
				t.Errorf("%q: %v", l, err)
			} else if want := (record{"a", tc.want}); got != want {
				t.Errorf("got %q, want %q", got, want)
			}
		}
	}
}

func TestTextWithoutCredentials(t *testing.T) {
	for _, text := range []string{
		"https://me:${TOKEN}@example.org",
		"https://me:$TOKEN@example.org",
		"mysql://me:<password>@db.example",
		"mysql://me:***@db.example",
		"mysql://me:{{.Password}}@db.example",
		"http://localhost:8080/@me",
		"[http://localhost:8080](mailto:ops@example.org)",
		"Open http://localhost:8080 or ask ops@example.org.",
		"http://localhost:8080<br>ops@example.org",
		"docker://alpine:3.19@sha256:" + fake("", 64),
		`{"image":"docker://alpine:latest","mail":"ops@example.org"}`,
		`{"db":"mysql://db.example:3306/x","rows":[1,2],"mail":"ops@example.org"}`,
		`{"redis://cache.example":"ops@example.org"}`,
		"It starts with `-----BEGIN PRIVATE KEY-----` since commit " + fake("", 40) + ".",
		"-----BEGIN PRIVATE KEY-----\n\n\n-----END PRIVATE KEY-----",
		"At Confluent, responsibilities are split.",
		"Send it to ZIP code 10001-1234.",
		"GET /orders 200 12 1534",
		"Index cards per box:\n4111\n1111\n1111\n1111\n",
	} {
		check(t, text, text)
	}
}

// A plain number can be an ID as well as a credential. The first one here has
// the shape of a US social security number, the second of a payment card.
func TestTextNumbers(t *testing.T) {
	for _, number := range []string{"234567890", "4242424242424242"} {
		for _, text := range []string{
			"$",
			"usage_count: $",
			"{\"orderId\": $, \"rows\": \"$\"}",
			"order_ids:\n  - $\n  - $",
			"cardinality: $",
			"spin: $",
			"| Orders | $ |",
			"See https://shop.example/orders/$?tab=1",
			"# Password rotation\n\nLogins today: $",
			"# Password rotation\n\nDone monthly.\n\n# Size\n\nThe table has $ rows.",
			"# Password rotation\r\n\r\n# Size\r\n\r\nThe table has $ rows.",
			"password_strength: 0.$",
			"password_age: $.5",
			"{\"pin\": \"none\", \"order_id\": \"$\", \"balance\": -$}",
			"asana_client_id = \"$\"",
		} {
			plain := strings.ReplaceAll(text, "$", number)
			check(t, plain, plain)
		}
		for _, text := range []string{
			"password: $",
			"pin: \"$\"",
			"cardNumber = '$'",
			"creditcard: $",
			"customerSSN: $",
			"userPin: $",
			"recovery_codes:\n  - $\n  # Printed in May\n  - $",
			"recovery_codes:\n# Printed in May\n- $",
			"## Recovery codes\n\nKeep them safe.\n\n- $\n- $",
			"This recovery code is still valid: $",
			"Password: admin/$",
			"SSN (user ID 5): $",
			"| User | PIN |\n|---|---|\n| ann | $ |\n| bob | $ |",
			"name,card\nann,$\nbob,$",
			"redis://userid:$@cache.example/0",
		} {
			check(t, strings.ReplaceAll(text, "$", number), strings.ReplaceAll(text, "$", Marker))
		}
	}
	check(t, "# PINs\n\n234567890\n\n# Orders\n\n234567890", "# PINs\n\nREDACTED\n\n# Orders\n\n234567890")
	// This token contains a number that would pass for a payment card.
	check(t, "id: "+fake("xoxb-4222222222222-4222222222222-", 24), "id: REDACTED")
}

// JSON needs quotes where there was a number, but not inside a string.
func TestTextKeepsJSONNumbersValid(t *testing.T) {
	check(t, `{"pin": 234567890, "cards": ["x", -1.5, -4242424242424242,`+"\n"+`null, 234567890, {"pin": "x"}, 234567890], "note": "card: 234567890", "inner": "{\"pin\": 234567890}", "id": 234567890}`,
		`{"pin": "REDACTED", "cards": ["x", -1.5, "REDACTED",`+"\n"+`null, "REDACTED", {"pin": "x"}, "REDACTED"], "note": "card: REDACTED", "inner": "{\"pin\": REDACTED}", "id": 234567890}`)
	check(t, `"PIN": 234567890 or ask`, `"PIN": REDACTED or ask`)
}

func write(t *testing.T, dir, name, text string) {
	t.Helper()
	path := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// tree returns the files below dir and their contents.
func tree(t *testing.T, dir string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := fs.WalkDir(os.DirFS(dir), ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(path)))
		files[path] = string(data)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func scan(t *testing.T, dir string) *Report {
	t.Helper()
	r, err := Scan(dir)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestScanAndWrite(t *testing.T) {
	src, token := t.TempDir(), fake("glpat-", 20)
	write(t, src, "a.md", "---\ntype: T\n---\n\nSchlüssel für Zoë 🔑 "+token+", "+token+"\n\n"+token)
	write(t, src, "queries/top.sql", "-- postgres://app:"+token+"@db.example/orders")
	write(t, src, "queries/clean.sql", "SELECT 2;\r\n")
	write(t, src, ".env", token)
	write(t, src, ".git/config", token)
	write(t, src, "image.png", "\x89PNG\x00"+token)
	write(t, src, "latin1.md", "Stra\xdfe "+token)
	write(t, src, "queries/"+token+".sql", "SELECT 3;")
	write(t, src, token+"/b.md", "Body")
	wantSkipped := []Skipped{
		{".env", "hidden"},
		{".git", "hidden"},
		{Marker, "credential in the name"},
		{"image.png", "not UTF-8 text"},
		{"latin1.md", "not UTF-8 text"},
		{"queries/" + Marker + ".sql", "credential in the name"},
	}
	before := tree(t, src)
	if err := os.Symlink("a.md", filepath.Join(src, "z.md")); err == nil {
		wantSkipped = append(wantSkipped, Skipped{"z.md", "not a regular file"})
	} else if runtime.GOOS != "windows" {
		t.Fatal(err)
	}

	r := scan(t, src)
	if want := []Finding{{"a.md", 5, 21}, {"a.md", 5, 49}, {"a.md", 7, 1}, {Path: Marker}, {Path: "queries/" + Marker + ".sql"}, {"queries/top.sql", 1, 19}}; !reflect.DeepEqual(r.Findings, want) {
		t.Errorf("findings\n got %v\nwant %v", r.Findings, want)
	}
	if !reflect.DeepEqual(r.Skipped, wantSkipped) {
		t.Errorf("skipped\n got %v\nwant %v", r.Skipped, wantSkipped)
	}
	if r.Files != 3 {
		t.Errorf("checked %d files, want 3", r.Files)
	}

	out := filepath.Join(t.TempDir(), "new", "copy")
	if err := r.Write(out); err != nil {
		t.Fatal(err)
	}
	if got, want := tree(t, out), map[string]string{
		"a.md":              "---\ntype: T\n---\n\nSchlüssel für Zoë 🔑 REDACTED, REDACTED\n\nREDACTED",
		"queries/top.sql":   "-- postgres://app:REDACTED@db.example/orders",
		"queries/clean.sql": "SELECT 2;\r\n",
	}; !reflect.DeepEqual(got, want) {
		t.Errorf("copy\n got %q\nwant %q", got, want)
	}
	if info, err := os.Stat(filepath.Join(out, "a.md")); err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("copy has mode %v, want that of the original: %v", info.Mode(), err)
	}
	if again := scan(t, out); len(again.Findings)+len(again.Skipped) != 0 {
		t.Errorf("copy still has %v and skips %v", again.Findings, again.Skipped)
	}

	// None of these may write anything.
	refused := []string{out, src, filepath.Join(src, "copy"), filepath.Join(src, "queries", "new", "copy")}
	if link := filepath.Join(t.TempDir(), "link"); os.Symlink(filepath.Join(src, "queries"), link) == nil {
		refused = append(refused, filepath.Join(link, "copy"))
	}
	copied := tree(t, out)
	for _, dir := range refused {
		if err := r.Write(dir); err == nil {
			t.Errorf("wrote to %s", dir)
		}
	}
	_ = os.Remove(filepath.Join(src, "z.md"))
	if !reflect.DeepEqual(tree(t, src), before) || !reflect.DeepEqual(tree(t, out), copied) {
		t.Error("the bundle or an existing copy changed")
	}
}

func TestScanCleanBundle(t *testing.T) {
	src, out := filepath.Join("..", "..", "testdata", "valid"), filepath.Join(t.TempDir(), "copy")
	r := scan(t, src)
	if len(r.Findings)+len(r.Skipped) != 0 || r.Files == 0 {
		t.Errorf("got %+v", r)
	}
	if err := r.Write(out); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(tree(t, src), tree(t, out)) {
		t.Error("copy differs")
	}
}

func TestScanNeedsDirectory(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "a.md", "Body")
	for _, path := range []string{filepath.Join(dir, "a.md"), filepath.Join(dir, "missing"), ""} {
		if r, err := Scan(path); err == nil {
			t.Errorf("Scan(%q) = %+v, want an error", path, r)
		}
	}
}
