package video

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const defaultMaxDownloadBytes int64 = 1024 * 1024 * 1024

var capabilityPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)

// validOutputURL accepts the official gateway's private delivery route only.
// Other deployment hosts require independent verification before being supported.
func validOutputURL(raw, id, route string) bool {
	if len(raw) > 2048 || !uuidPattern.MatchString(id) {
		return false
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "https" || parsed.Host != "gateway.askdodo.com" || parsed.User != nil || parsed.Fragment != "" || parsed.Opaque != "" {
		return false
	}
	expected := "/v1/videos/" + id + "/" + route
	if parsed.Path != expected || parsed.EscapedPath() != expected {
		return false
	}
	query, err := url.ParseQuery(parsed.RawQuery)
	if err != nil || len(query) != 1 || len(query["capability"]) != 1 || !capabilityPattern.MatchString(query.Get("capability")) {
		return false
	}
	// Require canonical bytes: no encoded separators, token escapes or empty extras.
	return parsed.RawQuery == "capability="+query.Get("capability")
}

// Download fetches the existing output without an API key and publishes a private
// file without overwriting an existing path. A failed download never queues a job.
func (client *Client) Download(ctx context.Context, identity Identity, job JobResponse, target string) (DownloadResponse, error) {
	if err := ValidateIdentity(identity); err != nil {
		return DownloadResponse{}, err
	}
	if job.Status != "COMPLETED" || !validOutputURL(job.DownloadURL, identity.QueueID, "download") {
		return DownloadResponse{}, downloadError("invalid_output_url")
	}
	expires, err := time.Parse(time.RFC3339Nano, job.ExpiresAt)
	if err != nil || !expires.After(time.Now()) {
		return DownloadResponse{}, &Error{Kind: "expired", Code: "output_expired", Operation: "download", JobID: identity.QueueID}
	}
	absolute, root, err := downloadTarget(target)
	if err != nil {
		return DownloadResponse{}, err
	}
	defer root.Close()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, job.DownloadURL, nil)
	if err != nil {
		return DownloadResponse{}, downloadError("invalid_output_url")
	}
	request.Close = true
	request.Header.Set("Accept", "video/*, application/octet-stream")
	// A separate client has no Authorization, cookies, proxy or redirect handling.
	httpClient := client.singleRequestClient()
	httpClient.Timeout = 10 * time.Minute
	response, err := httpClient.Do(request)
	if err != nil {
		return DownloadResponse{}, downloadError("download_failed")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return DownloadResponse{}, downloadHTTPError(response.StatusCode, response.Header)
	}
	if response.ContentLength > defaultMaxDownloadBytes {
		return DownloadResponse{}, downloadError("output_too_large")
	}
	contentType := strings.ToLower(strings.TrimSpace(strings.Split(response.Header.Get("Content-Type"), ";")[0]))
	if !strings.HasPrefix(contentType, "video/") && contentType != "application/octet-stream" {
		return DownloadResponse{}, downloadError("invalid_media_type")
	}
	token, err := NewIdempotencyKey()
	if err != nil {
		return DownloadResponse{}, downloadError("destination_unavailable")
	}
	tempName := ".askdodo-video-" + token
	temp, err := root.OpenFile(tempName, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return DownloadResponse{}, downloadError("destination_unavailable")
	}
	defer root.Remove(tempName)
	defer temp.Close()
	size, err := io.Copy(temp, io.LimitReader(response.Body, defaultMaxDownloadBytes+1))
	if err != nil {
		return DownloadResponse{}, downloadError("download_failed")
	}
	if size > defaultMaxDownloadBytes {
		return DownloadResponse{}, downloadError("output_too_large")
	}
	if size == 0 || (response.ContentLength >= 0 && response.ContentLength != size) {
		return DownloadResponse{}, downloadError("incomplete_download")
	}
	if err := temp.Sync(); err != nil {
		return DownloadResponse{}, downloadError("destination_unavailable")
	}
	original, err := temp.Stat()
	if err != nil {
		return DownloadResponse{}, downloadError("destination_unavailable")
	}
	if err := temp.Close(); err != nil {
		return DownloadResponse{}, downloadError("destination_unavailable")
	}
	staged, err := root.Lstat(tempName)
	if err != nil || !staged.Mode().IsRegular() || !os.SameFile(original, staged) || ctx.Err() != nil {
		return DownloadResponse{}, downloadError("destination_changed")
	}
	// A same-directory hard link is atomic and fails if target now exists, unlike
	// Rename on Unix. Filesystems without hard-link support fail safely as well.
	if err := root.Link(tempName, filepath.Base(absolute)); err != nil {
		return DownloadResponse{}, downloadError("destination_unavailable")
	}
	published, err := root.Lstat(filepath.Base(absolute))
	if err != nil || !os.SameFile(original, published) {
		return DownloadResponse{}, downloadError("destination_changed")
	}
	return DownloadResponse{Path: absolute, Bytes: size}, nil
}

func downloadTarget(target string) (string, *os.Root, error) {
	if target == "" {
		return "", nil, downloadError("destination_unavailable")
	}
	absolute, err := filepath.Abs(target)
	if err != nil {
		return "", nil, downloadError("destination_unavailable")
	}
	resolved, err := filepath.EvalSymlinks(filepath.Dir(absolute))
	if err != nil {
		return "", nil, downloadError("unsafe_destination")
	}
	before, err := os.Stat(resolved)
	if err != nil || !before.IsDir() {
		return "", nil, downloadError("unsafe_destination")
	}
	root, err := os.OpenRoot(resolved)
	if err != nil {
		return "", nil, downloadError("unsafe_destination")
	}
	anchored, err := root.Stat(".")
	if err != nil || !os.SameFile(before, anchored) {
		root.Close()
		return "", nil, downloadError("unsafe_destination")
	}
	if _, err := root.Lstat(filepath.Base(absolute)); !os.IsNotExist(err) {
		root.Close()
		return "", nil, downloadError("destination_exists")
	}
	return absolute, root, nil
}

func downloadError(code string) *Error {
	return &Error{Kind: "local", Code: code, Operation: "download"}
}
func downloadHTTPError(status int, header http.Header) *Error {
	result := downloadError("download_http_error")
	result.HTTPStatus = status
	result.RetryAfterSeconds = retryAfter(header.Get("Retry-After"), time.Now().UTC())
	return result
}
