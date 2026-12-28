// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

// Package syncthing is a client for one selected Syncthing daemon: discovery,
// authenticated transport, state hydration, and configuration writes.
package syncthing

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

const maxResponseBytes = 32 << 20

// Deadlines: callers bound long operations through ctx; requests without a
// deadline get defaultRequestTimeout. There is no response-header limit:
// Syncthing answers db/scan only once the scan finishes, so the request
// deadline alone bounds the wait. Dial and handshake limits fail fast on
// unreachable targets.
const (
	defaultRequestTimeout = 20 * time.Second
	dialTimeout           = 3 * time.Second
	tlsHandshakeTimeout   = 5 * time.Second
)

// ErrReadOnly says that nothing was sent.
var ErrReadOnly = errors.New("read only: nothing was changed")

// withDeadline applies defaultRequestTimeout unless the caller set a deadline.
func withDeadline(request *http.Request) (*http.Request, context.CancelFunc) {
	if _, set := request.Context().Deadline(); set {
		return request, func() {}
	}
	ctx, cancel := context.WithTimeout(request.Context(), defaultRequestTimeout)
	return request.WithContext(ctx), cancel
}

// Client owns authenticated transport to one selected Syncthing instance.
type Client struct {
	target Target
	http   *http.Client // plain reads, which share one connection
	alone  *http.Client // one fresh connection for each request, see doRequest
	slow   *http.Client // a connection for DeviceProgress, which takes long
	base   string
}

// String returns only nonsecret client identity.
func (c *Client) String() string { return c.target.String() }

// GoString prevents diagnostic formatting from exposing transport secrets.
func (c *Client) GoString() string { return c.String() }

// NewClient creates a bounded long-lived transport for target.
func NewClient(target Target) (*Client, error) {
	transport, base, err := newTransport(target)
	if err != nil {
		return nil, err
	}
	aloneTransport := transport.Clone()
	aloneTransport.MaxConnsPerHost, aloneTransport.DisableKeepAlives = 0, true
	origin, err := url.Parse(base)
	if err != nil {
		return nil, failure("Syncthing endpoint is invalid", err)
	}
	return &Client{
		target: target,
		http:   &http.Client{Transport: transport, CheckRedirect: sameOriginRedirects(origin)},
		alone:  &http.Client{Transport: aloneTransport, CheckRedirect: sameOriginRedirects(origin)},
		slow:   &http.Client{Transport: transport.Clone(), CheckRedirect: sameOriginRedirects(origin)},
		base:   strings.TrimRight(base, "/"),
	}, nil
}

func newTransport(target Target) (*http.Transport, string, error) {
	dialer := &net.Dialer{Timeout: dialTimeout, KeepAlive: 30 * time.Second}
	transport := &http.Transport{
		Proxy:             http.ProxyFromEnvironment,
		DialContext:       dialer.DialContext,
		ForceAttemptHTTP2: true,
		// One connection: Syncthing's API listener accepts connections one
		// after the other and waits up to 1 s for the first byte of each. A
		// second connection that Go dials for a waiting request, and then
		// leaves unused because the first got free, stalls every request
		// behind it by 1 s. Requests queue for the one connection instead.
		MaxConnsPerHost:     1,
		IdleConnTimeout:     45 * time.Second,
		TLSHandshakeTimeout: tlsHandshakeTimeout,
	}
	base := target.Endpoint
	if target.unixSocket != "" {
		transport.Proxy = nil
		transport.DialContext = func(ctx context.Context, _, _ string) (net.Conn, error) {
			return dialer.DialContext(ctx, "unix", target.unixSocket)
		}
		if strings.HasPrefix(target.Endpoint, "unixs://") {
			base = "https://unix"
		} else {
			base = "http://unix"
		}
	}
	tlsConfig, err := targetTLSConfig(target)
	if err != nil {
		return nil, "", err
	}
	transport.TLSClientConfig = tlsConfig
	return transport, base, nil
}

func sameOriginRedirects(origin *url.URL) func(*http.Request, []*http.Request) error {
	return func(request *http.Request, via []*http.Request) error {
		if request.URL.Scheme != origin.Scheme || request.URL.Host != origin.Host {
			return errors.New("cross-origin redirect rejected")
		}
		prefix := strings.TrimRight(origin.EscapedPath(), "/")
		if prefix != "" && request.URL.EscapedPath() != prefix &&
			!strings.HasPrefix(request.URL.EscapedPath(), prefix+"/") {
			return errors.New("redirect outside target prefix rejected")
		}
		if len(via) >= 3 {
			return errors.New("redirect limit exceeded")
		}
		return nil
	}
}

func targetTLSConfig(target Target) (*tls.Config, error) {
	if !strings.HasPrefix(target.Endpoint, "https://") &&
		!strings.HasPrefix(target.Endpoint, "unixs://") {
		return nil, nil
	}
	if target.insecureTLS {
		// The flag is an explicit opt-in for this single selected target.
		return &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS12}, nil
	}
	if target.tlsCertificate == "" {
		return &tls.Config{MinVersion: tls.VersionTLS12}, nil
	}
	return pinnedTLSConfig(target.tlsCertificate)
}

func pinnedTLSConfig(path string) (*tls.Config, error) {
	contents, err := os.ReadFile(path)
	if err != nil {
		return nil, failure("could not read TLS certificate", err)
	}
	block, _ := pem.Decode(contents)
	if block == nil || block.Type != "CERTIFICATE" {
		return nil, failure("TLS certificate is invalid", nil)
	}
	certificate, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil, failure("TLS certificate is invalid", err)
	}
	expected := sha256.Sum256(certificate.Raw)
	return &tls.Config{
		// Trust comes from the pin in VerifyConnection, not from a CA chain.
		InsecureSkipVerify: true,
		MinVersion:         tls.VersionTLS12,
		VerifyConnection: func(state tls.ConnectionState) error {
			if len(state.PeerCertificates) == 0 {
				return fmt.Errorf("%w: peer certificate missing", errPinnedCertificate)
			}
			actual := sha256.Sum256(state.PeerCertificates[0].Raw)
			if subtle.ConstantTimeCompare(actual[:], expected[:]) != 1 {
				return fmt.Errorf("%w: peer certificate mismatch", errPinnedCertificate)
			}
			now := time.Now()
			if now.Before(certificate.NotBefore) || now.After(certificate.NotAfter) {
				return fmt.Errorf("%w: peer certificate is outside its validity period",
					errPinnedCertificate)
			}
			return nil
		},
	}, nil
}

// Close releases idle network connections.
func (c *Client) Close() {
	c.http.CloseIdleConnections()
}

// Endpoint returns the sanitized target URL.
func (c *Client) Endpoint() string { return c.target.Endpoint }

// ConfigPath returns the selected local configuration path, if any.
func (c *Client) ConfigPath() string { return c.target.ConfigPath }

// Local reports whether discovery verified a loopback or Unix endpoint.
func (c *Client) Local() bool { return c.target.Local }

// SystemPaths reads daemon-reported host paths for local verification.
func (c *Client) SystemPaths(ctx context.Context) (SystemPaths, error) {
	var paths SystemPaths
	err := c.get(ctx, "system/paths", nil, &paths)
	return paths, err
}

// runBounded calls work for every index below count, at most limit at a time,
// and returns once all calls have finished.
func runBounded(count, limit int, work func(index int)) {
	jobs := make(chan int)
	var wait sync.WaitGroup
	for range min(limit, count) {
		wait.Go(func() {
			for index := range jobs {
				work(index)
			}
		})
	}
	for index := range count {
		jobs <- index
	}
	close(jobs)
	wait.Wait()
}

// SetFolderPaused changes only one folder's paused field.
func (c *Client) SetFolderPaused(ctx context.Context, folderID string, paused bool) error {
	return c.patch(ctx, "config/folders/"+url.PathEscape(folderID),
		map[string]bool{"paused": paused})
}

// SetDevicePaused changes only one peer's paused field.
func (c *Client) SetDevicePaused(ctx context.Context, deviceID string, paused bool) error {
	return c.patch(ctx, "config/devices/"+url.PathEscape(deviceID),
		map[string]bool{"paused": paused})
}

// Scan requests a folder scan. An empty folderID scans all folders.
func (c *Client) Scan(ctx context.Context, folderID, subdirectory string) error {
	query := url.Values{}
	if folderID != "" {
		query.Set("folder", folderID)
	}
	if subdirectory != "" {
		query.Set("sub", subdirectory)
	}
	return c.request(ctx, http.MethodPost, "db/scan", query, nil, nil)
}

// EventCursor captures the newest event ID without consuming history. Syncthing
// numbers the events of each type filter separately, so types must be the
// filter the cursor is later polled with.
func (c *Client) EventCursor(ctx context.Context, types []string) (int64, error) {
	// With more events buffered than limit, the daemon returns the newest.
	events, err := c.Events(ctx, 0, 1, 0, types)
	if err != nil || len(events) == 0 {
		return 0, err
	}
	return events[len(events)-1].ID, nil
}

// Events performs one bounded long poll.
func (c *Client) Events(
	ctx context.Context,
	since int64,
	limit int,
	timeoutSeconds int,
	types []string,
) ([]Event, error) {
	query := url.Values{
		"since":   {fmt.Sprint(since)},
		"limit":   {fmt.Sprint(limit)},
		"timeout": {fmt.Sprint(timeoutSeconds)},
	}
	if len(types) > 0 {
		query.Set("events", strings.Join(types, ","))
	}
	var events []Event
	err := c.get(ctx, "events", query, &events)
	return events, err
}

func (c *Client) get(ctx context.Context, path string, query url.Values, destination any) error {
	return c.request(ctx, http.MethodGet, path, query, nil, destination)
}

func (c *Client) post(
	ctx context.Context,
	path string,
	query url.Values,
	value any,
	destination any,
) error {
	return c.jsonRequest(ctx, http.MethodPost, path, query, value, destination)
}

func (c *Client) patch(ctx context.Context, path string, value any) error {
	return c.jsonRequest(ctx, http.MethodPatch, path, nil, value, nil)
}

func (c *Client) jsonRequest(
	ctx context.Context,
	method string,
	path string,
	query url.Values,
	value any,
	destination any,
) error {
	var body []byte
	var err error
	if value != nil {
		body, err = json.Marshal(value)
		if err != nil {
			return failure("could not encode Syncthing request", err)
		}
	}
	return c.request(ctx, method, path, query, body, destination)
}

func (c *Client) request(
	ctx context.Context,
	method string,
	path string,
	query url.Values,
	body []byte,
	destination any,
) error {
	request, err := c.newRequest(ctx, method, path, query, body)
	if err != nil {
		return err
	}
	return c.doRequest(request, destination)
}

func (c *Client) doRequest(request *http.Request, destination any) error {
	// Writes, and requests whose caller set a deadline, such as a scan or the
	// event poll, can take long. On the shared connection all reads would wait
	// for them, and a pause for the reads.
	client := c.http
	if _, long := request.Context().Deadline(); long || request.Method != http.MethodGet {
		client = c.alone
	}
	return c.send(client, request, destination)
}

func (c *Client) send(client *http.Client, request *http.Request, destination any) error {
	if c.target.ReadOnly && request.Method != http.MethodGet {
		return ErrReadOnly
	}
	request, cancel := withDeadline(request)
	defer cancel()
	response, err := client.Do(request)
	if err != nil {
		return classifyNetwork(err)
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden {
		return failure("Syncthing authorization failed", nil)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return c.responseError(response)
	}
	if destination == nil || response.StatusCode == http.StatusNoContent {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, maxResponseBytes))
		return nil
	}
	limited := io.LimitReader(response.Body, maxResponseBytes+1)
	contents, err := io.ReadAll(limited)
	if err != nil {
		return classifyNetwork(err)
	}
	if len(contents) > maxResponseBytes {
		return failure("Syncthing response is too large", nil)
	}
	if err := json.Unmarshal(contents, destination); err != nil {
		return failure("Syncthing response is invalid", err)
	}
	return nil
}

func (c *Client) responseError(response *http.Response) error {
	contents, _ := io.ReadAll(io.LimitReader(response.Body, 4097))
	detail := strings.TrimSpace(string(contents))
	if len(detail) > 4096 {
		detail = detail[:4096]
	}
	if c.target.apiKey != "" {
		detail = strings.ReplaceAll(detail, c.target.apiKey, "[redacted]")
	}
	detail = strings.Map(func(character rune) rune {
		if character < 0x20 || character == 0x7f {
			return ' '
		}
		return character
	}, detail)
	message := fmt.Sprintf("Syncthing returned HTTP %d", response.StatusCode)
	if detail != "" {
		message += ": " + detail
	}
	return &Error{Message: message, Status: response.StatusCode}
}

// rawRequest writes a configuration document as it is.
func (c *Client) rawRequest(ctx context.Context, method, path string, body []byte) error {
	if !json.Valid(body) {
		return failure("configuration JSON is invalid", nil)
	}
	return c.request(ctx, method, path, nil, body, nil)
}

func (c *Client) newRequest(
	ctx context.Context,
	method string,
	path string,
	query url.Values,
	body []byte,
) (*http.Request, error) {
	requestURL := c.base + "/rest/" + strings.TrimLeft(path, "/")
	if len(query) > 0 {
		requestURL += "?" + query.Encode()
	}
	return c.newRequestURL(ctx, method, requestURL, body)
}

func (c *Client) newRequestURL(
	ctx context.Context,
	method string,
	requestURL string,
	body []byte,
) (*http.Request, error) {
	request, err := http.NewRequestWithContext(ctx, method, requestURL, bytes.NewReader(body))
	if err != nil {
		return nil, failure("could not create Syncthing request", err)
	}
	request.Header.Set("Accept", "application/json")
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	request.Header.Set("X-API-Key", c.target.apiKey)
	return request, nil
}
