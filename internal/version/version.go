// Package version provides the release identity for CLI output and HTTP clients.
package version

// Version is overridden by GoReleaser through -ldflags -X at build time.
var Version = "0.3.0"

// UserAgent identifies anonymous catalog reads and authorized video requests.
func UserAgent() string { return "askdodo-cli/" + Version }
