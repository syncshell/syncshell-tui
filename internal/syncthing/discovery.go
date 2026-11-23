// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package syncthing

import (
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
)

const (
	maxConfigBytes     = 1 << 20
	maxCredentialBytes = 4096
	maxPathsOutput     = 64 << 10
)

// DiscoveryOptions selects exactly one Syncthing instance.
type DiscoveryOptions struct {
	ConfigPath       string
	Endpoint         string
	CredentialFile   string
	TLSCertificate   string
	ExpectedDeviceID string
	InsecureTLS      bool
	SyncthingBinary  string

	Home      string
	StateHome string
}

// Target is a selected endpoint. Secret transport fields stay private.
type Target struct {
	Endpoint         string
	ConfigPath       string
	ExpectedDeviceID string
	Local            bool
	Automatic        bool

	apiKey         string
	unixSocket     string
	tlsCertificate string
	insecureTLS    bool
}

// String returns only nonsecret target identity.
func (t Target) String() string {
	return fmt.Sprintf("Target{Endpoint:%q ConfigPath:%q Local:%t Automatic:%t}",
		t.Endpoint, t.ConfigPath, t.Local, t.Automatic)
}

// GoString prevents diagnostic formatting from exposing private fields.
func (t Target) GoString() string { return t.String() }

type configXML struct {
	GUI struct {
		TLS     bool   `xml:"tls,attr"`
		Address string `xml:"address"`
		APIKey  string `xml:"apikey"`
	} `xml:"gui"`
}

// Discover applies explicit config, explicit endpoint, then local discovery.
func Discover(ctx context.Context, options DiscoveryOptions) (Target, error) {
	if options.ConfigPath != "" {
		return targetFromConfig(options.ConfigPath, options.ExpectedDeviceID)
	}
	if options.Endpoint != "" {
		return targetFromExplicit(options)
	}

	paths := existingConfigPaths(candidateConfigPaths(options))
	if len(paths) != 1 {
		if reported, err := syncthingConfigPath(ctx, options); err == nil && regularFile(reported) {
			paths = []string{reported}
		}
	}
	if len(paths) == 0 {
		return Target{}, failure(ErrorConfig, "discover",
			"Syncthing configuration was not found", nil)
	}
	if len(paths) != 1 {
		return Target{}, failure(ErrorAmbiguous, "discover",
			"multiple Syncthing configurations were found", nil)
	}
	target, err := targetFromConfig(paths[0], options.ExpectedDeviceID)
	if err != nil {
		return Target{}, err
	}
	target.Automatic = true
	return target, nil
}

func targetFromConfig(configPath, expectedDeviceID string) (Target, error) {
	cleanPath, err := filepath.Abs(configPath)
	if err != nil {
		return Target{}, failure(ErrorConfig, "config", "invalid configuration path", err)
	}
	file, err := os.Open(cleanPath)
	if err != nil {
		return Target{}, failure(ErrorConfig, "config",
			"could not read Syncthing configuration", err)
	}
	defer file.Close()
	contents, err := io.ReadAll(io.LimitReader(file, maxConfigBytes+1))
	if err != nil || len(contents) > maxConfigBytes {
		return Target{}, failure(ErrorConfig, "config",
			"Syncthing configuration is too large", err)
	}
	var config configXML
	if err := xml.Unmarshal(contents, &config); err != nil {
		return Target{}, failure(ErrorConfig, "config",
			"Syncthing configuration is malformed", err)
	}
	apiKey := strings.TrimSpace(config.GUI.APIKey)
	if !validCredential(apiKey) {
		return Target{}, failure(ErrorCredential, "config",
			"Syncthing API credential is missing", nil)
	}
	endpoint, err := normalizeEndpoint(config.GUI.Address, config.GUI.TLS)
	if err != nil {
		return Target{}, err
	}
	target := Target{
		Endpoint:         endpoint.url,
		ConfigPath:       cleanPath,
		ExpectedDeviceID: strings.TrimSpace(expectedDeviceID),
		Local:            endpoint.local,
		apiKey:           apiKey,
		unixSocket:       endpoint.socket,
	}
	if endpoint.usesTLS() {
		certificate := filepath.Join(filepath.Dir(cleanPath), "https-cert.pem")
		if !regularFile(certificate) {
			return Target{}, failure(ErrorTLS, "config",
				"local HTTPS certificate was not found", nil)
		}
		target.tlsCertificate = certificate
	}
	return target, nil
}

func targetFromExplicit(options DiscoveryOptions) (Target, error) {
	if options.CredentialFile == "" {
		return Target{}, failure(ErrorCredential, "discover",
			"an explicit target requires a protected credential file", nil)
	}
	apiKey, err := readProtectedCredential(options.CredentialFile)
	if err != nil {
		return Target{}, err
	}
	endpoint, err := normalizeEndpoint(options.Endpoint, false)
	if err != nil {
		return Target{}, err
	}
	if options.InsecureTLS && !endpoint.usesTLS() {
		return Target{}, failure(ErrorTLS, "discover",
			"insecure TLS requires an HTTPS target", nil)
	}
	certificate := ""
	if options.TLSCertificate != "" {
		if !endpoint.usesTLS() {
			return Target{}, failure(ErrorTLS, "discover",
				"TLS certificate requires an HTTPS target", nil)
		}
		certificate, err = filepath.Abs(options.TLSCertificate)
		if err != nil || !regularFile(certificate) {
			return Target{}, failure(ErrorTLS, "discover",
				"TLS certificate was not found", err)
		}
	}
	return Target{
		Endpoint:         endpoint.url,
		ExpectedDeviceID: strings.TrimSpace(options.ExpectedDeviceID),
		Local:            endpoint.local,
		apiKey:           apiKey,
		unixSocket:       endpoint.socket,
		tlsCertificate:   certificate,
		insecureTLS:      options.InsecureTLS,
	}, nil
}

// normalizedEndpoint is one normalized daemon address.
type normalizedEndpoint struct {
	url    string
	socket string
	local  bool
}

func (e normalizedEndpoint) usesTLS() bool {
	return strings.HasPrefix(e.url, "https://") || strings.HasPrefix(e.url, "unixs://")
}

func normalizeEndpoint(value string, tlsEnabled bool) (normalizedEndpoint, error) {
	address := strings.TrimSpace(value)
	if address == "" {
		return normalizedEndpoint{}, failure(ErrorConfig, "endpoint",
			"Syncthing GUI address is missing", nil)
	}
	if filepath.IsAbs(address) {
		return normalizedEndpoint{url: "unix://" + address, socket: address, local: true}, nil
	}
	if strings.Contains(address, "://") {
		return normalizeURL(address)
	}
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return normalizedEndpoint{}, failure(ErrorConfig, "endpoint",
			"Syncthing GUI address is invalid", err)
	}
	host = normalizeHost(host)
	scheme := "http"
	if tlsEnabled {
		scheme = "https"
	}
	return normalizedEndpoint{url: scheme + "://" + net.JoinHostPort(host, port), local: isLoopback(host)}, nil
}

func normalizeURL(value string) (normalizedEndpoint, error) {
	parsed, err := url.Parse(value)
	if err != nil {
		return normalizedEndpoint{}, failure(ErrorConfig, "endpoint",
			"Syncthing target URL is invalid", err)
	}
	switch parsed.Scheme {
	case "unix", "unixs":
		if !filepath.IsAbs(parsed.Path) || parsed.RawQuery != "" || parsed.Fragment != "" {
			return normalizedEndpoint{}, failure(ErrorConfig, "endpoint",
				"Syncthing Unix target is invalid", nil)
		}
		return normalizedEndpoint{url: parsed.Scheme + "://" + parsed.Path, socket: parsed.Path, local: true}, nil
	case "http", "https":
		if parsed.User != nil || parsed.Host == "" || parsed.RawQuery != "" || parsed.Fragment != "" {
			return normalizedEndpoint{}, failure(ErrorConfig, "endpoint",
				"Syncthing target URL is invalid", nil)
		}
		cleanPath := path.Clean(parsed.Path)
		if parsed.RawPath != "" || parsed.Path != "" && parsed.Path != "/" &&
			cleanPath != strings.TrimRight(parsed.Path, "/") {
			return normalizedEndpoint{}, failure(ErrorConfig, "endpoint",
				"Syncthing target path is invalid", nil)
		}
		host := normalizeHost(parsed.Hostname())
		port := parsed.Port()
		if port == "" {
			if parsed.Scheme == "https" {
				port = "443"
			} else {
				port = "80"
			}
		}
		prefix := strings.TrimRight(parsed.Path, "/")
		return normalizedEndpoint{
			url:   parsed.Scheme + "://" + net.JoinHostPort(host, port) + prefix,
			local: isLoopback(host),
		}, nil
	default:
		return normalizedEndpoint{}, failure(ErrorConfig, "endpoint",
			"Syncthing target scheme is unsupported", nil)
	}
}

func normalizeHost(host string) string {
	switch host {
	case "", "0.0.0.0", "*":
		return "127.0.0.1"
	case "::", "[::]":
		return "::1"
	default:
		return strings.Trim(host, "[]")
	}
}

func isLoopback(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func readProtectedCredential(credentialPath string) (string, error) {
	info, err := os.Lstat(credentialPath)
	if err != nil || !info.Mode().IsRegular() || !privateMode(info.Mode()) {
		return "", failure(ErrorCredential, "credential",
			"credential file must be a private regular file", err)
	}
	contents, err := os.ReadFile(credentialPath)
	if err != nil {
		return "", failure(ErrorCredential, "credential",
			"could not read credential file", err)
	}
	if len(contents) > maxCredentialBytes {
		return "", failure(ErrorCredential, "credential",
			"credential file is too large", nil)
	}
	credential := strings.TrimSpace(string(contents))
	if !validCredential(credential) {
		return "", failure(ErrorCredential, "credential",
			"credential file is invalid", nil)
	}
	return credential, nil
}

// privateMode rejects files that group or others can read. Windows guards files
// with ACLs instead, and Go reports every writable file there as 0666.
func privateMode(mode os.FileMode) bool {
	return runtime.GOOS == "windows" || mode.Perm()&0o077 == 0
}

func validCredential(value string) bool {
	return value != "" && !strings.ContainsAny(value, "\r\n\x00")
}

func candidateConfigPaths(options DiscoveryOptions) []string {
	home := options.Home
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	stateHome := options.StateHome
	if stateHome == "" {
		stateHome = os.Getenv("XDG_STATE_HOME")
	}
	paths := []string{
		filepath.Join(os.Getenv("STCONFDIR"), "config.xml"),
		filepath.Join(os.Getenv("STHOMEDIR"), "config.xml"),
	}
	if dir := defaultConfigDir(runtime.GOOS, home, stateHome, os.Getenv("LOCALAPPDATA")); dir != "" {
		paths = append(paths, filepath.Join(dir, "config.xml"))
	}
	return deduplicatePaths(paths)
}

// defaultConfigDir is Syncthing's default configuration directory on each
// platform, as documented in its configuration reference.
func defaultConfigDir(goos, home, stateHome, localAppData string) string {
	switch goos {
	case "windows":
		if localAppData == "" {
			return ""
		}
		return filepath.Join(localAppData, "Syncthing")
	case "darwin":
		if home == "" {
			return ""
		}
		return filepath.Join(home, "Library", "Application Support", "Syncthing")
	default:
		if stateHome == "" && home != "" {
			stateHome = filepath.Join(home, ".local", "state")
		}
		if stateHome == "" {
			return ""
		}
		return filepath.Join(stateHome, "syncthing")
	}
}

func existingConfigPaths(paths []string) []string {
	var existing []string
	for _, candidate := range paths {
		if regularFile(candidate) {
			existing = append(existing, candidate)
		}
	}
	return existing
}

func deduplicatePaths(paths []string) []string {
	seen := make(map[string]struct{}, len(paths))
	result := make([]string, 0, len(paths))
	for _, candidate := range paths {
		if candidate == "" || candidate == "config.xml" {
			continue
		}
		clean := filepath.Clean(candidate)
		if _, ok := seen[clean]; ok {
			continue
		}
		seen[clean] = struct{}{}
		result = append(result, clean)
	}
	return result
}

func regularFile(filePath string) bool {
	info, err := os.Stat(filePath)
	return err == nil && info.Mode().IsRegular()
}

func syncthingConfigPath(ctx context.Context, options DiscoveryOptions) (string, error) {
	binary := options.SyncthingBinary
	if binary == "" {
		var err error
		binary, err = exec.LookPath("syncthing")
		if err != nil {
			return "", err
		}
	}
	command := exec.CommandContext(ctx, binary, "paths")
	output, err := command.Output()
	if err != nil {
		return "", err
	}
	if len(output) > maxPathsOutput {
		return "", failure(ErrorConfig, "discover", "Syncthing paths output is too large", nil)
	}
	for line := range strings.SplitSeq(string(output), "\n") {
		key, value, ok := strings.Cut(line, ":")
		if ok && strings.EqualFold(strings.TrimSpace(key), "Configuration file") {
			return strings.TrimSpace(value), nil
		}
	}
	return "", failure(ErrorConfig, "discover",
		"Syncthing did not report a configuration path", nil)
}
