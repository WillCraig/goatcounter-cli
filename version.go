// Package gcli exposes the checked-in version baseline (see AGENTS.md
// "Versioning (hard rule)"). The VERSION file at the repository root is
// the one checked-in version file; it records MAJOR.MINOR and the
// baseline commit. PATCH is calculated from git at build/run time by
// scripts/version.ts and never hand-edited here.
package gcli

import (
	_ "embed"
	"strings"
)

//go:embed VERSION
var baselineFile string

// MajorMinor returns the MAJOR.MINOR line from the VERSION file,
// for example "0.1". It returns "" when the file is malformed.
func MajorMinor() string {
	for _, line := range strings.Split(baselineFile, "\n") {
		key, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		if ok && strings.TrimSpace(key) == "MAJOR_MINOR" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}
