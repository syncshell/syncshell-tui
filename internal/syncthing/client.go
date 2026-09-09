// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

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
	"sort"
	"strings"
	"sync"
	"time"
)

const maxResponseBytes = 32 << 20

// Client owns authenticated transport to one selected Syncthing instance.
type Client struct {
	target              Target
	http                *http.Client
	eventHTTP           *http.Client
	longHTTP            *http.Client
	base                string
	rateMu              sync.Mutex
	previousTotals      ConnectionTotals
	previousConnections map[string]Connection
}

// String returns only nonsecret client identity.
func (c *Client) String() string { return c.target.String() }

// GoString prevents diagnostic formatting from exposing transport secrets.
func (c *Client) GoString() string { return c.String() }

// NewClient creates a bounded long-lived transport for target.
func NewClient(target Target) (*Client, error) {
	dialer := &net.Dialer{Timeout: 3 * time.Second, KeepAlive: 30 * time.Second}
	transport := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           dialer.DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          8,
		MaxIdleConnsPerHost:   4,
		IdleConnTimeout:       45 * time.Second,
		TLSHandshakeTimeout:   5 * time.Second,
		ResponseHeaderTimeout: 12 * time.Second,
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
		return nil, err
	}
	transport.TLSClientConfig = tlsConfig
	origin, err := url.Parse(base)
	if err != nil {
		return nil, failure(ErrorConfig, "client", "Syncthing endpoint is invalid", err)
	}
	checkRedirect := func(request *http.Request, via []*http.Request) error {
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
	return &Client{
		target: target,
		http: &http.Client{
			Transport:     transport,
			Timeout:       20 * time.Second,
			CheckRedirect: checkRedirect,
		},
		eventHTTP: &http.Client{
			Transport:     transport,
			Timeout:       70 * time.Second,
			CheckRedirect: checkRedirect,
		},
		longHTTP: &http.Client{
			Transport:     transport,
			Timeout:       5 * time.Minute,
			CheckRedirect: checkRedirect,
		},
		base: strings.TrimRight(base, "/"),
	}, nil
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
	contents, err := os.ReadFile(target.tlsCertificate)
	if err != nil {
		return nil, failure(ErrorTLS, "tls", "could not read TLS certificate", err)
	}
	block, _ := pem.Decode(contents)
	if block == nil || block.Type != "CERTIFICATE" {
		return nil, failure(ErrorTLS, "tls", "TLS certificate is invalid", nil)
	}
	certificate, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil, failure(ErrorTLS, "tls", "TLS certificate is invalid", err)
	}
	expected := sha256.Sum256(certificate.Raw)
	return &tls.Config{
		InsecureSkipVerify: true,
		MinVersion:         tls.VersionTLS12,
		VerifyConnection: func(state tls.ConnectionState) error {
			if len(state.PeerCertificates) == 0 {
				return errors.New("peer certificate missing")
			}
			actual := sha256.Sum256(state.PeerCertificates[0].Raw)
			if subtle.ConstantTimeCompare(actual[:], expected[:]) != 1 {
				return errors.New("peer certificate mismatch")
			}
			now := time.Now()
			if now.Before(certificate.NotBefore) || now.After(certificate.NotAfter) {
				return errors.New("peer certificate is outside its validity period")
			}
			return nil
		},
	}, nil
}

// Close releases idle network connections.
func (c *Client) Close() {
	c.http.CloseIdleConnections()
	c.eventHTTP.CloseIdleConnections()
	c.longHTTP.CloseIdleConnections()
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

// Hydrate reads the complete state needed for the overview and notices.
func (c *Client) Hydrate(ctx context.Context) (Snapshot, error) {
	var snapshot Snapshot
	cursor, err := c.EventCursor(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	snapshot.Cursor = cursor
	if err := c.hydrateBase(ctx, &snapshot); err != nil {
		return Snapshot{}, err
	}
	c.hydrateFolderStatus(ctx, &snapshot)
	c.hydrateCompletions(ctx, &snapshot)
	snapshot.Rates, snapshot.ConnectionRates = c.transferRates(snapshot.Connections)
	sort.Strings(snapshot.Warnings)
	return snapshot, nil
}

func runRequests(requests []func() error, limit int) []error {
	errorsByRequest := make([]error, len(requests))
	jobs := make(chan int)
	var wait sync.WaitGroup
	workers := min(limit, len(requests))
	wait.Add(workers)
	for range workers {
		go func() {
			defer wait.Done()
			for index := range jobs {
				errorsByRequest[index] = requests[index]()
			}
		}()
	}
	for index := range requests {
		jobs <- index
	}
	close(jobs)
	wait.Wait()
	return errorsByRequest
}

func firstRequiredError(errs []error) error {
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

// SetFolderPaused changes only one folder's paused field.
func (c *Client) SetFolderPaused(ctx context.Context, folderID string, paused bool) error {
	return c.patch(ctx, "config/folders/"+url.PathEscape(folderID),
		map[string]bool{"paused": paused}, nil)
}

// SetDevicePaused changes only one peer's paused field.
func (c *Client) SetDevicePaused(ctx context.Context, deviceID string, paused bool) error {
	return c.patch(ctx, "config/devices/"+url.PathEscape(deviceID),
		map[string]bool{"paused": paused}, nil)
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
	return c.request(c.longHTTP, ctx, http.MethodPost, "db/scan", query, nil, true, nil)
}

// EventCursor captures the newest event ID without consuming history.
func (c *Client) EventCursor(ctx context.Context) (int64, error) {
	events, err := c.Events(ctx, -1, 1, 0, nil)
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
	err := c.request(c.eventHTTP, ctx, http.MethodGet, "events", query, nil, true, &events)
	return events, err
}

func (c *Client) get(ctx context.Context, path string, query url.Values, destination any) error {
	return c.request(c.http, ctx, http.MethodGet, path, query, nil, true, destination)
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

func (c *Client) patch(ctx context.Context, path string, value any, destination any) error {
	return c.jsonRequest(ctx, http.MethodPatch, path, nil, value, destination)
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
			return failure(ErrorSchema, "request", "could not encode Syncthing request", err)
		}
	}
	return c.request(c.http, ctx, method, path, query, body, true, destination)
}

func (c *Client) request(
	httpClient *http.Client,
	ctx context.Context,
	method string,
	path string,
	query url.Values,
	body []byte,
	authenticated bool,
	destination any,
) error {
	request, err := c.newRequest(ctx, method, path, query, body, authenticated)
	if err != nil {
		return err
	}
	return c.doRequest(httpClient, request, destination)
}

func (c *Client) doRequest(
	httpClient *http.Client,
	request *http.Request,
	destination any,
) error {
	response, err := httpClient.Do(request)
	if err != nil {
		lower := strings.ToLower(err.Error())
		if strings.Contains(lower, "tls") || strings.Contains(lower, "certificate") {
			return failure(ErrorTLS, "request", "Syncthing TLS verification failed", err)
		}
		return classifyNetwork("request", err)
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden {
		return failure(ErrorUnauthorized, "request", "Syncthing authorization failed", nil)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return c.responseError("request", response)
	}
	if destination == nil || response.StatusCode == http.StatusNoContent {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, maxResponseBytes))
		return nil
	}
	limited := io.LimitReader(response.Body, maxResponseBytes+1)
	contents, err := io.ReadAll(limited)
	if err != nil {
		return classifyNetwork("response", err)
	}
	if len(contents) > maxResponseBytes {
		return failure(ErrorSchema, "response", "Syncthing response is too large", nil)
	}
	if err := json.Unmarshal(contents, destination); err != nil {
		return failure(ErrorSchema, "response", "Syncthing response is invalid", err)
	}
	return nil
}

func (c *Client) responseError(op string, response *http.Response) error {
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
	return &Error{Kind: ErrorHTTP, Op: op, Message: message, Status: response.StatusCode}
}

func (c *Client) rawRequest(
	ctx context.Context,
	method string,
	path string,
	query url.Values,
	body []byte,
	destination any,
) error {
	if !json.Valid(body) {
		return failure(ErrorSchema, "request", "configuration JSON is invalid", nil)
	}
	return c.request(c.http, ctx, method, path, query, body, true, destination)
}

func (c *Client) newRequest(
	ctx context.Context,
	method string,
	path string,
	query url.Values,
	body []byte,
	authenticated bool,
) (*http.Request, error) {
	requestURL := c.base + "/rest/" + strings.TrimLeft(path, "/")
	if len(query) > 0 {
		requestURL += "?" + query.Encode()
	}
	return c.newRequestURL(ctx, method, requestURL, body, authenticated)
}

func (c *Client) newRequestURL(
	ctx context.Context,
	method string,
	requestURL string,
	body []byte,
	authenticated bool,
) (*http.Request, error) {
	request, err := http.NewRequestWithContext(ctx, method, requestURL, bytes.NewReader(body))
	if err != nil {
		return nil, failure(ErrorConfig, "request", "could not create Syncthing request", err)
	}
	request.Header.Set("Accept", "application/json")
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if authenticated {
		request.Header.Set("X-API-Key", c.target.apiKey)
	}
	return request, nil
}
