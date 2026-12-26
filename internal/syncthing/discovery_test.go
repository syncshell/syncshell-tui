// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package syncthing

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const testAPIKey = "test-only-api-key"

func TestDiscoverCurrentConfigAndExplicitPrecedence(t *testing.T) {
	t.Setenv("STCONFDIR", "")
	t.Setenv("STHOMEDIR", "")
	t.Setenv("XDG_STATE_HOME", "")
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("PATH", home)
	t.Setenv("LOCALAPPDATA", filepath.Join(home, "AppData", "Local"))
	current := filepath.Join(defaultConfigDir(runtime.GOOS, home, "", os.Getenv("LOCALAPPDATA")), "config.xml")
	writeConfig(t, current, "127.0.0.1:8384", false)
	target, err := Discover(context.Background(), DiscoveryOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !target.Automatic || target.ConfigPath != current ||
		target.Endpoint != "http://127.0.0.1:8384" {
		t.Fatalf("automatic target = %#v", target)
	}

	explicit := filepath.Join(home, "selected.xml")
	writeConfig(t, explicit, "127.0.0.1:9384", false)
	target, err = Discover(context.Background(), DiscoveryOptions{
		ConfigPath: explicit, Endpoint: "http://invalid.example", CredentialFile: "missing",
	})
	if err != nil || target.Automatic || target.Endpoint != "http://127.0.0.1:9384" {
		t.Fatalf("explicit target = %#v, %v", target, err)
	}
}

func TestDiscoverRejectsUnprotectedCredential(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows protects files with ACLs, not mode bits")
	}
	credential := filepath.Join(t.TempDir(), "credential")
	if err := os.WriteFile(credential, []byte(testAPIKey), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := Discover(context.Background(), DiscoveryOptions{
		Endpoint: "http://127.0.0.1:8384", CredentialFile: credential,
	})
	assertSafeError(t, err, "credential file must be a private regular file")
}

func TestExplicitTargetDoesNotRequireSyncthingBinary(t *testing.T) {
	directory := t.TempDir()
	credential := filepath.Join(directory, "credential")
	if err := os.WriteFile(credential, []byte(testAPIKey), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", directory)
	target, err := Discover(context.Background(), DiscoveryOptions{
		Endpoint: "https://remote.example/syncthing", CredentialFile: credential,
	})
	if err != nil {
		t.Fatal(err)
	}
	if target.Local || target.apiKey != testAPIKey ||
		target.Endpoint != "https://remote.example:443/syncthing" {
		t.Fatalf("explicit target = %#v", target)
	}
}

func TestNormalizeEndpoint(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		value    string
		tls      bool
		endpoint string
		socket   string
		local    bool
	}{
		{"IPv4", "127.0.0.1:8384", false, "http://127.0.0.1:8384", "", true},
		{"IPv6", "[::1]:8384", true, "https://[::1]:8384", "", true},
		{"wildcard", "0.0.0.0:8384", false, "http://127.0.0.1:8384", "", true},
		{"remote prefix", "https://example.test/syncthing", false,
			"https://example.test:443/syncthing", "", false},
		{"Unix path", "/run/user/1000/syncthing.sock", false,
			"unix:///run/user/1000/syncthing.sock", "/run/user/1000/syncthing.sock", true},
		{"Unix socket with TLS", "/run/user/1000/syncthing.sock", true,
			"unixs:///run/user/1000/syncthing.sock", "/run/user/1000/syncthing.sock", true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if test.socket != "" && runtime.GOOS == "windows" {
				t.Skip("Unix socket paths are POSIX paths")
			}
			got, err := normalizeEndpoint(test.value, test.tls)
			if err != nil {
				t.Fatal(err)
			}
			if got.url != test.endpoint || got.socket != test.socket || got.local != test.local {
				t.Fatalf("got (%q, %q, %t), want (%q, %q, %t)",
					got.url, got.socket, got.local, test.endpoint, test.socket, test.local)
			}
		})
	}
}

func TestNormalizeEndpointRejectsUnsafeURLParts(t *testing.T) {
	t.Parallel()
	for _, value := range []string{
		"https://user@example.test/syncthing",
		"https://example.test/a/../syncthing",
		"https://example.test/%2e%2e/syncthing",
		"https://example.test/syncthing?key=value",
	} {
		if _, err := normalizeEndpoint(value, false); err == nil {
			t.Errorf("accepted unsafe endpoint %q", value)
		}
	}
}

func TestExplicitCertificateRequiresTLS(t *testing.T) {
	directory := t.TempDir()
	credential := filepath.Join(directory, "credential")
	certificate := filepath.Join(directory, "certificate")
	if err := os.WriteFile(credential, []byte(testAPIKey), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(certificate, []byte("not used"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := Discover(context.Background(), DiscoveryOptions{
		Endpoint: "http://127.0.0.1:8384", CredentialFile: credential,
		TLSCertificate: certificate,
	})
	assertSafeError(t, err, "TLS certificate requires an HTTPS target")
}

func TestClientFormattingDoesNotExposeCredential(t *testing.T) {
	t.Parallel()
	client, err := NewClient(Target{Endpoint: "http://127.0.0.1:8384", apiKey: testAPIKey})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	formatted := fmt.Sprintf("%v %#v", client, client)
	if strings.Contains(formatted, testAPIKey) {
		t.Fatal("formatted client exposed the API key")
	}
}

func FuzzConfigXML(f *testing.F) {
	f.Add([]byte(`<configuration><gui tls="false">` +
		`<address>127.0.0.1:8384</address><apikey>x</apikey></gui></configuration>`))
	f.Add([]byte(`<configuration>`))
	f.Fuzz(func(t *testing.T, contents []byte) {
		var config configXML
		_ = xml.Unmarshal(contents, &config)
	})
}

// assertSafeError checks that err crossed the package boundary as a safe
// user-facing failure with the expected message.
func assertSafeError(t *testing.T, err error, message string) {
	t.Helper()
	var target *Error
	if !errors.As(err, &target) || !strings.Contains(target.Error(), message) {
		t.Fatalf("error = %v, want %q", err, message)
	}
}

func writeConfig(t *testing.T, path, address string, tls bool) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	contents := fmt.Sprintf(
		`<configuration><gui tls="%t"><address>%s</address><apikey>%s</apikey></gui></configuration>`,
		tls, address, testAPIKey)
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestDefaultConfigDirFollowsSyncthingPerPlatform(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		goos, home, stateHome, localAppData, want string
	}{
		{"linux", "/home/u", "", "", filepath.Join("/home/u", ".local", "state", "syncthing")},
		{"linux", "/home/u", "/state", "", filepath.Join("/state", "syncthing")},
		{"freebsd", "/home/u", "", "", filepath.Join("/home/u", ".local", "state", "syncthing")},
		{"darwin", "/Users/u", "/ignored", "", filepath.Join("/Users/u", "Library", "Application Support", "Syncthing")},
		{"windows", `C:\Users\u`, "", `C:\Users\u\AppData\Local`, filepath.Join(`C:\Users\u\AppData\Local`, "Syncthing")},
		{"windows", `C:\Users\u`, "", "", ""},
		{"darwin", "", "", "", ""},
	} {
		if got := defaultConfigDir(test.goos, test.home, test.stateHome, test.localAppData); got != test.want {
			t.Errorf("%s home=%q state=%q appdata=%q = %q, want %q",
				test.goos, test.home, test.stateHome, test.localAppData, got, test.want)
		}
	}
}

// Only local discovery without any configuration counts as "never ran"; a
// configuration or address the user named keeps its own error.
func TestDiscoverReportsAMissingConfigurationAsNeverRan(t *testing.T) {
	t.Setenv("STCONFDIR", "")
	t.Setenv("STHOMEDIR", "")
	t.Setenv("XDG_STATE_HOME", "")
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("PATH", home)
	t.Setenv("LOCALAPPDATA", filepath.Join(home, "AppData", "Local"))
	if _, err := Discover(context.Background(), DiscoveryOptions{}); !errors.Is(err, ErrConfigNotFound) {
		t.Fatalf("empty home: %v", err)
	}
	missing := filepath.Join(home, "named.xml")
	if _, err := Discover(context.Background(), DiscoveryOptions{ConfigPath: missing}); err == nil ||
		errors.Is(err, ErrConfigNotFound) {
		t.Fatalf("a named configuration counted as never ran: %v", err)
	}
}

// Syncthing still uses a configuration in its old place, which only the program
// itself can name.
func TestDiscoverAsksSyncthingForAnotherPlace(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in for syncthing is a shell script")
	}
	home, bin := t.TempDir(), t.TempDir()
	for key, value := range map[string]string{
		"HOME": home, "XDG_STATE_HOME": "", "XDG_CONFIG_HOME": "", "STCONFDIR": "", "STHOMEDIR": "", "PATH": bin,
	} {
		t.Setenv(key, value)
	}
	old := filepath.Join(home, ".config", "syncthing", "config.xml")
	if err := os.MkdirAll(filepath.Dir(old), 0o700); err != nil {
		t.Fatal(err)
	}
	config := `<configuration><gui tls="false"><address>127.0.0.1:8384</address><apikey>key</apikey></gui></configuration>`
	if err := os.WriteFile(old, []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	// As printed by Syncthing 2.1.
	output := "Configuration file:\n\t" + old + "\n\nDevice private key & certificate files:\n\t/other/key.pem\n"
	script := "#!/bin/sh\nprintf '%s' '" + output + "'\n"
	if err := os.WriteFile(filepath.Join(bin, "syncthing"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	target, err := Discover(context.Background(), DiscoveryOptions{})
	if err != nil || target.ConfigPath != old {
		t.Fatalf("found %q, %v; want %q", target.ConfigPath, err, old)
	}
}
