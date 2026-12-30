package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/okfcli/okf/internal/cerr"
	"github.com/okfcli/okf/internal/mask"
)

// maskSecret has the format of an access token. It is put together at run time
// to keep secret scanners from flagging this file.
var maskSecret = "glpat-" + strings.Repeat("4b1d9f7a3c", 2)

// maskCLI runs okf mask and fails when any part of maskSecret shows up on
// stdout or stderr. It returns stdout.
func maskCLI(t *testing.T, code int, args ...string) string {
	t.Helper()
	var stdout, stderr bytes.Buffer
	cmd := exec.Command(okfBin, append([]string{"mask"}, args...)...) //nolint:gosec // test runs the binary built in TestMain
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		t.Fatal(err)
	}
	if got := cmd.ProcessState.ExitCode(); got != code || !json.Valid(stdout.Bytes()) {
		t.Fatalf("%q: exit %d, want %d\n%s%s", args, got, code, &stdout, &stderr)
	}
	for i := 0; i+8 <= len(maskSecret); i++ {
		if part := maskSecret[i : i+8]; strings.Contains(stdout.String()+stderr.String(), part) {
			t.Fatalf("%q leaks %q\n%s%s", args, part, &stdout, &stderr)
		}
	}
	return stdout.String()
}

// maskBundle creates a bundle whose own path contains maskSecret as well.
func maskBundle(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), maskSecret)
	writeFile(t, filepath.Join(dir, "a.md"), "---\ntype: Note\ntitle: "+maskSecret+"\ndescription: Example\ntags: [demo]\n---\n\nSee [the query](/q.sql).\n")
	writeFile(t, filepath.Join(dir, "q.sql"), "-- redis://:"+maskSecret+"@cache.example/0\n")
	writeFile(t, filepath.Join(dir, "data.bin"), "\x00"+maskSecret)
	writeFile(t, filepath.Join(dir, maskSecret+".md"), "---\ntype: Note\n---\n\nBody.\n")
	return dir
}

func TestE2E_Mask(t *testing.T) {
	dir, out := maskBundle(t), filepath.Join(t.TempDir(), maskSecret, "copy")
	type report struct {
		Bundle   string
		Output   string
		Files    int
		Count    int
		Findings []mask.Finding
		Skipped  []mask.Skipped
	}
	want := report{
		Bundle:   mask.Text(dir),
		Files:    2,
		Count:    3,
		Findings: []mask.Finding{{Path: "a.md", Line: 3, Column: 8}, {Path: "REDACTED.md"}, {Path: "q.sql", Line: 1, Column: 13}},
		Skipped:  []mask.Skipped{{Path: "data.bin", Reason: "not UTF-8 text"}, {Path: "REDACTED.md", Reason: "credential in the name"}},
	}
	for _, args := range [][]string{{dir}, {dir, "--output", out}} {
		var got report
		if err := json.Unmarshal([]byte(maskCLI(t, 0, args...)), &got); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%q\n got %+v\nwant %+v", args, got, want)
		}
		want.Output = mask.Text(out) // the first run only reports
	}

	checkCLI(t, 0, "validate", out)
	if list := checkCLI(t, 0, "list", out); !strings.Contains(list, `"title": "REDACTED"`) {
		t.Errorf("the title is no longer a string: %s", list)
	}
	if original, err := os.ReadFile(filepath.Join(dir, "a.md")); err != nil || !strings.Contains(string(original), maskSecret) {
		t.Errorf("the bundle changed: %v", err)
	}
}

func TestE2E_MaskErrors(t *testing.T) {
	dir, parent := maskBundle(t), t.TempDir()
	out := filepath.Join(parent, "copy")
	for _, tc := range []struct {
		code int
		want string
		args []string
	}{
		{cerr.ExitCodeUsage, "bundle path required", nil},
		{cerr.ExitCodeUsage, "unknown mask flag: --REDACTED", []string{dir, "--" + maskSecret}},
		{cerr.ExitCodeUsage, "unexpected argument: REDACTED", []string{dir, maskSecret}},
		{cerr.ExitCodeUsage, "--output requires a directory", []string{dir, "--output"}},
		{cerr.ExitCodeUsage, "--output requires a directory", []string{dir, "--output", ""}},
		{cerr.ExitCodeUsage, "--output requires a directory", []string{"--output", "--dry-run", dir}},
		{cerr.ExitCodeIO, "REDACTED", []string{filepath.Join(dir, maskSecret), "--output", out}},
		{cerr.ExitCodeIO, "not a directory", []string{filepath.Join(dir, "a.md"), "--output", out}},
		{cerr.ExitCodeIO, "exists", []string{dir, "--output", parent}},
		{cerr.ExitCodeIO, "REDACTED", []string{dir, "--output", filepath.Join(dir, "a.md", maskSecret)}},
		{cerr.ExitCodeIO, "REDACTED: ", []string{dir, "--output", filepath.Join(okfBin, maskSecret)}},
		{cerr.ExitCodeIO, "inside the bundle", []string{dir, "--output", filepath.Join(dir, "copy")}},
	} {
		var env envelope
		if err := json.Unmarshal([]byte(maskCLI(t, tc.code, tc.args...)), &env); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(env.Error.Message, tc.want) {
			t.Errorf("%q: message %q does not contain %q", tc.args, env.Error.Message, tc.want)
		}
	}

	if runtime.GOOS != "windows" && os.Geteuid() != 0 {
		locked := filepath.Join(dir, "locked.md")
		writeFile(t, locked, maskSecret)
		if err := os.Chmod(locked, 0); err != nil {
			t.Fatal(err)
		}
		if msg := maskCLI(t, cerr.ExitCodeIO, dir, "--output", out); !strings.Contains(msg, "locked.md") {
			t.Errorf("message does not name the unreadable file: %s", msg)
		}
	}
	if left, err := os.ReadDir(parent); err != nil || len(left) != 0 {
		t.Errorf("a failed run wrote %v (%v)", left, err)
	}
}
