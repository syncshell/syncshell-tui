//go:build e2e

package main

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// Fixed localhost ports; A's GUI is only reached through the recording proxy.
const (
	proxyPort = 28410
	apiKey    = "syncshell-tui-e2e-key"
)

type instance struct {
	name           string
	gui, listen    int
	home, deviceID string
	cmd            *exec.Cmd
	done           chan struct{} // closed when it is not started again
	starts, seen   int           // how often it was started, and up to where somebody looked
}

// exitRestart is how Syncthing asks for a restart when it runs on its own, as
// it does here and under systemd.
const exitRestart = 3

// world is two disposable Syncthing instances that only reach localhost.
type world struct {
	root   string
	direct bool
	cold   bool // no instance runs
	a, b   *instance
	mu     sync.Mutex
	wire   []string
	proxy  *http.Server
	// stopping: an instance that ends now is not started again.
	stopping bool
	refuse   string         // the next write that starts like this fails
	last     map[string]any // A's configuration, as read last
}

func newWorld(root string) *world {
	return &world{
		root: root,
		a:    &instance{name: "a", gui: 28411, listen: 28412, home: filepath.Join(root, "st", "a")},
		b:    &instance{name: "b", gui: 28421, listen: 28422, home: filepath.Join(root, "st", "b")},
	}
}

// env keeps the host's basics (PATH, locale, Windows system variables) but
// drops desktop and Syncthing settings, so neither instance nor TUI reads
// the host's theme or configuration.
func (w *world) env() []string {
	env := slices.DeleteFunc(os.Environ(), func(kv string) bool {
		return strings.HasPrefix(kv, "XDG_") || strings.HasPrefix(kv, "OMARCHY") || strings.HasPrefix(kv, "ST") ||
			strings.HasPrefix(kv, "HOME=") || strings.HasPrefix(kv, "USERPROFILE=") || strings.HasPrefix(kv, "LOCALAPPDATA=")
	})
	if w.cold {
		env = append(env, "PATH="+filepath.Join(w.root, "bin")+string(os.PathListSeparator)+os.Getenv("PATH"))
	}
	home := filepath.Join(w.root, "home")
	return append(env, "HOME="+home, "USERPROFILE="+home, "STNOUPGRADE=1", "STNODEFAULTFOLDER=1")
}

// lockConfig runs before the first start, so nothing is announced beyond
// localhost, the API key is known and no address is a default one.
func (w *world) lockConfig(st *instance) error {
	path := filepath.Join(st.home, "config.xml")
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	text := regexp.MustCompile(`<apikey>.*?</apikey>`).ReplaceAllString(string(raw), "<apikey>"+apiKey+"</apikey>")
	// The TUI reads the GUI address from here, so A's points at the proxy and
	// never at the default port, which may be the host's own Syncthing. Each
	// instance itself serves on --gui-address. Direct worlds skip the proxy:
	// local actions require the listener to be Syncthing itself.
	address := fmt.Sprintf("127.0.0.1:%d", map[bool]int{true: proxyPort, false: st.gui}[st == w.a && !w.direct])
	text = regexp.MustCompile(`(?s)(<gui[^>]*>.*?)<address>[^<]*</address>`).ReplaceAllString(text,
		"${1}<address>"+address+"</address>")
	options := ""
	for _, kv := range [][2]string{
		{"listenAddress", fmt.Sprintf("tcp://127.0.0.1:%d", st.listen)}, {"globalAnnounceEnabled", "false"},
		{"localAnnounceEnabled", "false"}, {"relaysEnabled", "false"}, {"natEnabled", "false"},
		{"urAccepted", "-1"}, {"startBrowser", "false"}, {"autoUpgradeIntervalH", "0"},
		{"crashReportingEnabled", "false"}, {"reconnectionIntervalS", "3"},
		{"urURL", "http://127.0.0.1:1"}, {"crashReportingURL", "http://127.0.0.1:1"},
	} {
		text = regexp.MustCompile(`<`+kv[0]+`>[^<]*</`+kv[0]+`>\s*`).ReplaceAllString(text, "")
		options += "<" + kv[0] + ">" + kv[1] + "</" + kv[0] + ">"
	}
	return os.WriteFile(path, []byte(strings.Replace(text, "<options>", "<options>"+options, 1)), 0o600)
}

// start brings up A and B sharing one folder, then the proxy.
func (w *world) start(folder string) error {
	reap(filepath.Join(w.root, "home"))
	if err := os.RemoveAll(w.root); err != nil {
		return err
	}
	for _, st := range []*instance{w.a, w.b} {
		gen := exec.Command("syncthing", "generate", "--home="+st.home, "--no-port-probing")
		gen.Env = w.env()
		if out, err := gen.CombinedOutput(); err != nil {
			return fmt.Errorf("generate %s: %v: %s", st.name, err, out)
		}
		if err := w.lockConfig(st); err != nil {
			return err
		}
		log, err := os.Create(filepath.Join(w.root, "st-"+st.name+".log"))
		if err != nil {
			return err
		}
		if err := w.launch(st, log); err != nil {
			return err
		}
		st.seen = st.starts
		st.done = make(chan struct{})
		go w.supervise(st, log)
	}
	for _, st := range []*instance{w.a, w.b} {
		var status struct{ MyID string }
		deadline := time.Now().Add(30 * time.Second)
		for w.api(st, "GET", "/rest/system/status", nil, &status) != nil {
			if time.Now().After(deadline) {
				return fmt.Errorf("instance %s never answered", st.name)
			}
			time.Sleep(200 * time.Millisecond)
		}
		st.deviceID = status.MyID
	}
	if err := w.shareFolder(folder); err != nil {
		return err
	}
	return w.startProxy()
}

var errNeedsSandbox = errors.New("needs a sandbox without a network, such as bwrap --unshare-net")

// startCold leaves an empty home. The Syncthing that the TUI starts there has
// default settings and announces itself, so this runs only without a network;
// it also keeps launch away from the user's own service.
func (w *world) startCold() error {
	addresses, err := net.InterfaceAddrs()
	if err != nil {
		return err
	}
	for _, address := range addresses {
		if network, ok := address.(*net.IPNet); !ok || !network.IP.IsLoopback() {
			return errNeedsSandbox
		}
	}
	w.cold = true
	home := filepath.Join(w.root, "home")
	reap(home)
	bin := filepath.Join(w.root, "bin")
	if err := errors.Join(os.RemoveAll(w.root), os.MkdirAll(home, 0o755), os.MkdirAll(bin, 0o755)); err != nil {
		return err
	}
	// No service here, so the TUI starts Syncthing itself.
	return os.WriteFile(filepath.Join(bin, "systemctl"), []byte("#!/bin/sh\nexit 1\n"), 0o755)
}

func (w *world) launch(st *instance, log *os.File) error {
	cmd := exec.Command("syncthing", "serve", "--home="+st.home, "--no-browser", "--no-restart",
		"--no-upgrade", "--no-port-probing", fmt.Sprintf("--gui-address=http://127.0.0.1:%d", st.gui))
	cmd.Env, cmd.Stdout, cmd.Stderr = w.env(), log, log
	if err := cmd.Start(); err != nil {
		return err
	}
	st.cmd = cmd
	st.starts++
	return nil
}

// supervise starts an instance again when it asks for that, like systemd.
func (w *world) supervise(st *instance, log *os.File) {
	defer close(st.done)
	defer log.Close()
	for {
		_ = st.cmd.Wait()
		w.mu.Lock()
		again := !w.stopping && st.cmd.ProcessState.ExitCode() == exitRestart && w.launch(st, log) == nil
		w.mu.Unlock()
		if !again {
			return
		}
	}
}

// startProxy records every write A receives; streaming stays intact for the
// event long-poll.
func (w *world) startProxy() error {
	target, _ := url.Parse(fmt.Sprintf("http://127.0.0.1:%d", w.a.gui))
	rp := httputil.NewSingleHostReverseProxy(target)
	rp.FlushInterval = -1
	w.proxy = &http.Server{Addr: fmt.Sprintf("127.0.0.1:%d", proxyPort),
		Handler: http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet {
				write := r.Method + " " + r.URL.Path
				w.mu.Lock()
				refused := w.refuse != "" && strings.HasPrefix(write, w.refuse)
				if refused {
					w.refuse = ""
					write += " refused"
				}
				w.wire = append(w.wire, write)
				w.mu.Unlock()
				if refused {
					http.Error(rw, "refused by the test", http.StatusInternalServerError)
					return
				}
			}
			rp.ServeHTTP(rw, r)
		})}
	listener, err := net.Listen("tcp", w.proxy.Addr)
	if err != nil {
		return err
	}
	go func() { _ = w.proxy.Serve(listener) }()
	return nil
}

// writes returns the recorded writes, in order.
func (w *world) writes() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return slices.Clone(w.wire)
}

func (w *world) api(st *instance, method, path string, body, out any) error {
	var payload io.Reader
	switch body := body.(type) {
	case nil:
	case string: // plain text, such as an error report
		payload = strings.NewReader(body)
	default:
		raw, _ := json.Marshal(body)
		payload = bytes.NewReader(raw)
	}
	req, _ := http.NewRequest(method, fmt.Sprintf("http://127.0.0.1:%d%s", st.gui, path), payload)
	req.Header.Set("X-API-Key", apiKey)
	client := http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("%s %s: %s", method, path, resp.Status)
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// shareFolder pairs A and B and shares one folder between them.
func (w *world) shareFolder(id string) error {
	for _, pair := range [][2]*instance{{w.a, w.b}, {w.b, w.a}} {
		local, peer := pair[0], pair[1]
		device := map[string]any{"deviceID": peer.deviceID, "name": peer.name,
			"addresses": []string{fmt.Sprintf("tcp://127.0.0.1:%d", peer.listen)}}
		if err := w.api(local, "POST", "/rest/config/devices", device, nil); err != nil {
			return err
		}
		path := filepath.Join(w.root, "fx", local.name, id)
		if err := os.MkdirAll(path, 0o755); err != nil {
			return err
		}
		// No watcher: files appear only on an explicit scan.
		folder := map[string]any{"id": id, "label": id, "path": path, "fsWatcherEnabled": false,
			"devices": []map[string]string{{"deviceID": peer.deviceID}}}
		if err := w.api(local, "POST", "/rest/config/folders", folder, nil); err != nil {
			return err
		}
	}
	return nil
}

// config is A's full configuration, read around the proxy; the last one when A
// was shut down.
func (w *world) config() (map[string]any, error) {
	if w.cold {
		return nil, nil
	}
	select {
	case <-w.a.done:
		return w.last, nil
	default:
	}
	var cfg map[string]any
	err := w.api(w.a, "GET", "/rest/config", nil, &cfg)
	if err == nil {
		w.last = cfg
	}
	return cfg, err
}

// stop kills the instances outright: their state is thrown away anyway.
func (w *world) stop() {
	if w.proxy != nil {
		w.proxy.Close()
	}
	w.mu.Lock()
	w.stopping = true
	for _, st := range []*instance{w.a, w.b} {
		if st.done != nil {
			_ = st.cmd.Process.Kill()
		}
	}
	w.mu.Unlock()
	for _, st := range []*instance{w.a, w.b} {
		if st.done != nil {
			<-st.done
		}
	}
	reap(filepath.Join(w.root, "home"))
}

// reap kills leftovers of an earlier run: only processes whose HOME is the
// harness home. Linux reads /proc; elsewhere the run's own children are all
// stopped above.
func reap(home string) {
	entries, _ := os.ReadDir("/proc")
	needle := []byte("HOME=" + home + "\x00")
	for _, entry := range entries {
		environ, err := os.ReadFile(filepath.Join("/proc", entry.Name(), "environ"))
		if err != nil || !bytes.Contains(environ, needle) {
			continue
		}
		var pid int
		if _, err := fmt.Sscan(entry.Name(), &pid); err == nil && pid != os.Getpid() {
			if p, err := os.FindProcess(pid); err == nil {
				_ = p.Kill()
			}
		}
	}
}

// do runs a world step straight against an instance, so the proxy does not
// record it:
//
//	files a|b COUNT KB COUNT files of KB each in that instance's folder
//	scan a|b           that instance scans the folder
//	pause a|b BOOL     that instance pauses the folder or resumes it
//	remove a|b NAME    deletes NAME in that instance's folder and rescans there
//	offer ID           B shares a new folder ID with A
//	versioning         A keeps simple versions of its folder
//	write a|b NAME [TEXT]  writes NAME in that instance's folder and rescans there
//	put a|b NAME [TEXT]    writes it, but nobody is told
//	error TEXT         A reports TEXT as a system error
//	forget_b           A drops device b, which keeps asking to connect
//	local_folder ID    A gets folder ID shared with nobody
//	option NAME JSON   A gets that option
//	ldap FIELD JSON    A gets that LDAP setting
//	folder FIELD JSON  A's folder gets that field, such as type "sendonly"
//	reach_b true|false A is connected to B or not
//	refuse METHOD PATH the next write of the TUI that starts like this fails
//
// and the checks of expect.
func (w *world) do(folder, action string) error {
	verb, arg, _ := strings.Cut(action, " ")
	if strings.HasPrefix(verb, "expect") {
		return w.expect(folder, verb, arg)
	}
	name, rest, _ := strings.Cut(arg, " ")
	st := map[string]*instance{"a": w.a, "b": w.b}[name]
	if st == nil && slices.Contains([]string{"files", "scan", "pause", "remove", "write", "put"}, verb) {
		return fmt.Errorf("no instance %q", name)
	}
	scan := func() error { return w.api(st, "POST", "/rest/db/scan?folder="+folder, nil, nil) }
	switch verb {
	case "scan":
		return scan()
	case "pause":
		return w.api(st, "PATCH", "/rest/config/folders/"+folder, map[string]any{"paused": rest == "true"}, nil)
	case "remove":
		if err := os.RemoveAll(filepath.Join(w.root, "fx", name, folder, rest)); err != nil {
			return err
		}
		return scan()
	case "folder":
		field, value, _ := strings.Cut(arg, " ")
		return w.api(w.a, "PATCH", "/rest/config/folders/"+folder, map[string]any{field: json.RawMessage(value)}, nil)
	case "default":
		field, value, _ := strings.Cut(arg, " ")
		return w.api(w.a, "PATCH", "/rest/config/defaults/folder", map[string]any{field: json.RawMessage(value)}, nil)
	case "option", "ldap":
		name, value, _ := strings.Cut(arg, " ")
		section := map[string]string{"option": "options", "ldap": "ldap"}[verb]
		return w.api(w.a, "PATCH", "/rest/config/"+section, map[string]any{name: json.RawMessage(value)}, nil)
	case "refuse":
		w.mu.Lock()
		defer w.mu.Unlock()
		w.refuse = arg
		return nil
	case "files":
		var count, kb int
		if _, err := fmt.Sscanf(rest, "%d %d", &count, &kb); err != nil {
			return err
		}
		chunk := bytes.Repeat([]byte{0}, max(kb<<10, 2))
		for i := range count {
			chunk[0], chunk[1] = byte(i), byte(i>>8) // distinct blocks, so each file is hashed
			if err := os.WriteFile(filepath.Join(w.root, "fx", name, folder, fmt.Sprintf("part-%05d.bin", i)), chunk, 0o644); err != nil {
				return err
			}
		}
		return nil
	case "offer":
		path := filepath.Join(w.root, "fx", "b", arg)
		if err := os.MkdirAll(path, 0o755); err != nil {
			return err
		}
		return w.api(w.b, "POST", "/rest/config/folders", map[string]any{"id": arg, "label": arg, "path": path,
			"devices": []map[string]string{{"deviceID": w.a.deviceID}}}, nil)
	case "versioning":
		return w.api(w.a, "PATCH", "/rest/config/folders/"+folder, map[string]any{"versioning": map[string]any{
			"type": "simple", "params": map[string]string{"keep": "5"}}}, nil)
	case "error":
		return w.api(w.a, "POST", "/rest/system/error", arg, nil)
	case "reach_b":
		return w.api(w.a, "PATCH", "/rest/config/devices/"+w.b.deviceID, map[string]any{"paused": arg != "true"}, nil)
	case "forget_b":
		return w.api(w.a, "DELETE", "/rest/config/devices/"+w.b.deviceID, nil, nil)
	case "local_folder":
		path := filepath.Join(w.root, "fx", "a", arg)
		if err := os.MkdirAll(path, 0o755); err != nil {
			return err
		}
		return w.api(w.a, "POST", "/rest/config/folders", map[string]any{"id": arg, "label": arg, "path": path}, nil)
	case "write", "put":
		file, text, _ := strings.Cut(rest, " ")
		path := filepath.Join(w.root, "fx", name, folder, file)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(path, []byte(cmp.Or(text, action+" "+time.Now().String())), 0o644); err != nil {
			return err
		}
		if verb == "put" {
			return nil
		}
		return scan()
	}
	return fmt.Errorf("unknown world step %q", action)
}

// ids fills placeholders in steps and expectations: {a} and {b} are the
// instances' device IDs, {b typed} how somebody might type b's, {root} the
// world directory.
func (w *world) ids() *strings.Replacer {
	return strings.NewReplacer("{b typed}", strings.ToLower(strings.ReplaceAll(w.b.deviceID, "-", " ")), "{a}", w.a.deviceID, "{b}", w.b.deviceID, "{root}", w.root)
}
