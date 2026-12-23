package version

import "fmt"

// Build-time metadata injected via -ldflags.
var (
	Version   = "dev"
	Commit    = "none"
	BuildTime = "unknown"
)

func String() string {
	return fmt.Sprintf("wimotek-hub %s (commit %s, built %s)", Version, Commit, BuildTime)
}
