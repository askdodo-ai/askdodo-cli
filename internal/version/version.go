// Package version provides the release identity for CLI output and HTTP clients.
package version

// Version is overridden by GoReleaser through -ldflags -X at build time.
var Version = "0.5.0-dev"

// UserAgent identifies anonymous catalog reads and authorized API requests.
func UserAgent() string { return "askdodo-cli/" + Version }
