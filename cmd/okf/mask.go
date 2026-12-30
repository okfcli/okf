package main

import (
	"strings"

	"github.com/okfcli/okf/internal/cerr"
	"github.com/okfcli/okf/internal/mask"
)

func runMask(args []string) {
	// A path or a mistyped argument can hold a credential as well.
	fail := func(err *cerr.Error) {
		err.Message = mask.Text(err.Message)
		exitErr(err)
	}
	root, output := "", ""
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--output":
			if i+1 >= len(args) || args[i+1] == "" || strings.HasPrefix(args[i+1], "-") {
				fail(cerr.Usage("--output requires a directory"))
			}
			i++
			output = args[i]
		case strings.HasPrefix(args[i], "-"):
			fail(cerr.Usage("unknown mask flag: %s", args[i]))
		case root != "":
			fail(cerr.Usage("unexpected argument: %s", args[i]))
		default:
			root = args[i]
		}
	}
	if root == "" {
		fail(cerr.Usage("bundle path required"))
	}

	r, err := mask.Scan(root)
	if err != nil {
		fail(cerr.IO(err, "scan bundle %s", root))
	}
	result := map[string]any{
		"command":  "mask",
		"bundle":   mask.Text(root),
		"files":    r.Files,
		"findings": r.Findings,
		"count":    len(r.Findings),
		"skipped":  r.Skipped,
	}
	if output != "" {
		if err := r.Write(output); err != nil {
			fail(cerr.IO(err, "write masked copy %s", output))
		}
		result["output"] = mask.Text(output)
	}
	outputJSON(result)
}
