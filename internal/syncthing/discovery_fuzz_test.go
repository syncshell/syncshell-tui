// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package syncthing

import (
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var fuzzAPIKey = regexp.MustCompile(`<apikey>\s*([^<]{8,})\s*</apikey>`)

// A config.xml is read from disk and may be anything. Reading it never
// panics, an accepted target has an http(s) endpoint, and no error message
// carries the API key.
func FuzzConfigFileKeepsItsSecret(f *testing.F) {
	for _, seed := range []string{
		`<configuration><gui tls="false"><address>127.0.0.1:8384</address><apikey>abcdefghijklmnop</apikey></gui></configuration>`,
		`<configuration><gui tls="true"><address>[::1]:8384</address><apikey>key-with-dash-1234</apikey></gui></configuration>`,
		`<configuration><gui><address>/run/syncthing.sock</address><apikey>abcdefghijklmnop</apikey></gui></configuration>`,
		`<configuration><gui><address>http://evil.example:80/x?y</address><apikey>abcdefghijklmnop</apikey></gui></configuration>`,
		`<configuration><gui><address></address><apikey></apikey></gui></configuration>`, `<<<`, ``,
	} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, contents []byte) {
		file := filepath.Join(t.TempDir(), "config.xml")
		if err := os.WriteFile(file, contents, 0o600); err != nil {
			t.Fatal(err)
		}
		target, err := targetFromConfig(file, "")
		if err != nil {
			if key := fuzzAPIKey.FindSubmatch(contents); key != nil &&
				strings.Contains(err.Error(), strings.TrimSpace(string(key[1]))) {
				t.Fatalf("error %q carries the API key", err)
			}
			return
		}
		endpoint, parseErr := url.Parse(target.Endpoint)
		if parseErr != nil || (endpoint.Scheme != "http" && endpoint.Scheme != "https" && endpoint.Scheme != "unix") {
			t.Fatalf("accepted endpoint %q", target.Endpoint)
		}
	})
}
