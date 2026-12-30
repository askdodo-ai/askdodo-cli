// Package version provides the release identity for CLI output and HTTP clients.
package version

// Version is overridden by GoReleaser through -ldflags -X at build time.
var Version = "0.2.0"

// UserAgent identifies both anonymous catalog reads and authorized quote requests.
func UserAgent() string { return "askdodo-cli/" + Version }
