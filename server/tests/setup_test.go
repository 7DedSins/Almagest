package tests

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/7DedSins/Almagest/server/internal/config"
)

// startServe starts the real server on a free port and gives its address. stop ends it and gives its log.
func (c *commandTest) startServe(t *testing.T) (address string, stop func() string) {
	t.Helper()
	ln := loopbackListener(t)
	address = ln.Addr().String()
	storeOK(t, ln.Close())
	cmd := exec.Command(c.exe, "serve")
	cmd.Env = append(append([]string{}, c.env...), "ALMAGEST_SERVER_LISTEN="+address)
	stderr, err := cmd.StderrPipe()
	storeOK(t, err)
	storeOK(t, cmd.Start())
	t.Cleanup(func() { cmd.Process.Kill() })
	serving := make(chan struct{}, 1)
	done := make(chan restartResult, 1)
	go readRestartLog(cmd, stderr, serving, done)

	select {
	case <-serving:
	case result := <-done:
		t.Fatalf("serve ended before it listened: %v\n%s", result.err, result.log)
	case <-time.After(20 * time.Second):
		t.Fatal("serve did not listen within 20 seconds")
	}

	return "http://" + address, func() string { return string(stopAlmagest(t, cmd, done)) }
}

// TestSetupCommand goes the way of a new owner with the real program: start, get a code, make the account, start again.
func TestSetupCommand(t *testing.T) {
	c := newCommandTest(t, "")
	client := &http.Client{Timeout: 20 * time.Second}
	defer client.CloseIdleConnections()
	post := func(address, body string) (int, string) {
		t.Helper()
		resp, err := client.Post(address+setupPath, "application/json", strings.NewReader(body))
		storeOK(t, err)
		defer resp.Body.Close()
		text, err := io.ReadAll(resp.Body)
		storeOK(t, err)
		storeWant(t, resp.Header.Get("X-Content-Type-Options"), "nosniff")
		return resp.StatusCode, string(text)
	}

	// Before the first start there are no tables, and this command never makes them.
	_, errOut := c.run(t, 1, "setup")

	if !strings.Contains(errOut, "almagest serve") {
		t.Errorf("before the first start: %q, want the advice to start the server", errOut)
	}

	address, stop := c.startServe(t)
	first, errOut := c.run(t, 0, "setup")
	storeWant(t, errOut, "")
	second, _ := c.run(t, 0, "setup")
	find := regexp.MustCompile(`(?m)^Setup code: ([A-Z2-7]{5}(?:-[A-Z2-7]{5}){3})$`)
	old, code := find.FindStringSubmatch(first), find.FindStringSubmatch(second)

	if old == nil || code == nil || old[1] == code[1] || !strings.Contains(second, "1 hour") {
		t.Fatalf("setup printed\n%s\nand then\n%s", first, second)
	}

	const name = "Owner.Of-This_Server"
	status, _ := post(address, setupBody(t, old[1], name, testPassword))
	storeWant(t, status, http.StatusForbidden)
	status, _ = post(address, setupBody(t, code[1], name, "short"))
	storeWant(t, status, http.StatusUnprocessableEntity)
	status, text := post(address, setupBody(t, strings.ToLower(code[1]), name, testPassword))

	if status != http.StatusCreated || !strings.Contains(text, name) {
		t.Fatalf("setup = %d %s, want 201", status, text)
	}

	status, _ = post(address, setupBody(t, code[1], name, testPassword))
	storeWant(t, status, http.StatusConflict)
	out, errOut := c.run(t, 1, "setup")

	if out != "" || !strings.Contains(errOut, "already has an account") {
		t.Errorf("setup with an account printed %q and %q", out, errOut)
	}

	log := stop()

	if strings.Count(log, `"msg":"no account yet"`) != 1 || !strings.Contains(log, "almagest setup") {
		t.Errorf("log = %s\nwant the hint about the command once", log)
	}

	address, stop = c.startServe(t)
	status, _ = post(address, setupBody(t, code[1], name, testPassword))
	storeWant(t, status, http.StatusConflict)
	secondLog := stop()

	if strings.Contains(secondLog, "no account yet") {
		t.Errorf("log = %s\nwant no hint, because there is an account", secondLog)
	}

	// The new owner signs in as an app and as a browser, uses both, and then forgets the password.
	address, stop = c.startServe(t)
	send := func(method, path, body string, headers ...string) (int, *http.Response, string) {
		t.Helper()
		r, err := http.NewRequestWithContext(t.Context(), method, address+path, strings.NewReader(body))
		storeOK(t, err)
		r.Header.Set("Content-Type", "application/json")

		for i := 0; i < len(headers); i += 2 {
			r.Header.Set(headers[i], headers[i+1])
		}

		resp, err := client.Do(r)
		storeOK(t, err)
		defer resp.Body.Close()
		text, err := io.ReadAll(resp.Body)
		storeOK(t, err)
		return resp.StatusCode, resp, string(text)
	}
	var app signedIn
	status, _, text = send("POST", tokenPath, loginBody(t, name, testPassword, "My phone"))
	storeWant(t, status, http.StatusCreated)
	storeOK(t, json.Unmarshal([]byte(text), &app))
	status, resp, _ := send("POST", loginPath, loginBody(t, name, testPassword, ""))
	storeWant(t, status, http.StatusOK)
	cookie := resp.Cookies()[0]
	status, _, _ = send("POST", loginPath, loginBody(t, name, "wrong password", ""))
	storeWant(t, status, http.StatusForbidden)
	thirdLog := stop()

	// Both still work after a restart. The command to reset the password ends them while the server runs.
	address, stop = c.startServe(t)

	for _, header := range [][2]string{{"Authorization", "Bearer " + app.Token}, {"Cookie", pair(cookie)}} {
		status, _, _ = send("GET", mePath, "", header[0], header[1])
		storeWant(t, status, http.StatusOK)
	}

	printed, _ := c.run(t, 0, "reset-password")
	newPassword := regexp.MustCompile(`(?m)^New password: ([A-Z2-7]{5}(?:-[A-Z2-7]{5}){3})$`).FindStringSubmatch(printed)

	if newPassword == nil || !strings.Contains(printed, "The user name is: "+name+"\n") {
		t.Fatalf("reset-password printed\n%s", printed)
	}

	for _, header := range [][2]string{{"Authorization", "Bearer " + app.Token}, {"Cookie", pair(cookie)}} {
		status, _, _ = send("GET", mePath, "", header[0], header[1])
		storeWant(t, status, http.StatusUnauthorized)
	}

	status, _, _ = send("POST", loginPath, loginBody(t, name, newPassword[1], ""))
	storeWant(t, status, http.StatusOK)
	secondLog += thirdLog + stop()
	secrets := []string{old[1], code[1], strings.ReplaceAll(code[1], "-", ""), testPassword, newPassword[1], app.Token, cookie.Value, app.Token[8:], cookie.Value[8:]}

	for _, secret := range append([]string{name, "My phone", app.Credential.ID}, secrets...) {
		if strings.Contains(strings.ToLower(log+secondLog), strings.ToLower(secret)) {
			t.Error("the log has a secret or a name")
		}
	}

	// Every file in the data folder, also what SQLite keeps beside the database.
	storeOK(t, filepath.WalkDir(c.dataDir, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}

		content, err := os.ReadFile(path)

		for _, secret := range secrets {
			if bytes.Contains(content, []byte(secret)) {
				t.Errorf("%s has a secret", entry.Name())
			}
		}

		return err
	}))
}

// TestServeTrustedProxies: the setting reaches the real server. Requests from this computer come from 127.0.0.1.
func TestServeTrustedProxies(t *testing.T) {
	c := newCommandTest(t, "")

	for proxies, want := range map[string]int{"127.0.0.1": http.StatusUnauthorized, "127.0.0.2": http.StatusForbidden} {
		c.settings(t, "")
		c.env = append(c.env, "ALMAGEST_SERVER_TRUSTED_PROXIES="+proxies)
		address, stop := c.startServe(t)
		r, err := http.NewRequestWithContext(t.Context(), "GET", address+"/api/v1/books", nil)
		storeOK(t, err)
		r.Header.Set("X-Forwarded-For", "192.0.2.7")
		resp, err := http.DefaultClient.Do(r)
		storeOK(t, err)
		resp.Body.Close()

		if resp.StatusCode != want {
			t.Errorf("with the proxy %s: %d, want %d", proxies, resp.StatusCode, want)
		}

		stop()
	}
}

func TestSetupCommandArguments(t *testing.T) {
	c := newCommandTest(t, "")
	c.migrate(t)

	for _, args := range [][]string{{"setup", "now"}, {"setup", "--help"}, {"setup", ""}, {"reset-password", "anna"}} {
		if out, errOut := c.run(t, 2, args...); out != "" || !strings.Contains(errOut, "usage: almagest "+args[0]) {
			t.Errorf("%q printed %q and %q, want the usage", args, out, errOut)
		}
	}

	if _, errOut := c.run(t, 2); !strings.Contains(errOut, "usage: almagest setup") || !strings.Contains(errOut, "usage: almagest reset-password") {
		t.Errorf("the usage does not have both commands: %q", errOut)
	}

	if out, errOut := c.run(t, 1, "reset-password"); out != "" || !strings.Contains(errOut, "almagest setup") {
		t.Errorf("reset-password without an account printed %q and %q", out, errOut)
	}
}

func TestTrustedProxies(t *testing.T) {
	load := func(t *testing.T, file, variable string) ([]netip.Prefix, error) {
		t.Helper()
		cleanAlmagestEnv(t)
		t.Setenv("ALMAGEST_CONFIG", writeConfig(t, file))
		t.Setenv("ALMAGEST_SERVER_TRUSTED_PROXIES", variable)
		cfg, err := config.Load()
		return cfg.TrustedProxies, err
	}
	list := func(entries ...string) string {
		text, err := json.Marshal(entries)
		storeOK(t, err)
		// A JSON list of texts is also a YAML list.
		return "server:\n  trusted_proxies: " + string(text) + "\n"
	}

	for _, tc := range []struct{ name, file, variable, want string }{
		{"nothing", "", "", ""},
		{"file", list("172.18.0.2", "fd00::1"), "", "172.18.0.2/32 fd00::1/128"},
		{"variable wins", list("172.18.0.2"), "10.0.0.1 , 10.1.0.0/16", "10.0.0.1/32 10.1.0.0/16"},
		{"range is cut to its start", list("172.18.0.5/16", "fd00::5/64"), "", "172.18.0.0/16 fd00::/64"},
		{"IPv4 written as IPv6", list("::ffff:10.0.0.1"), "", "10.0.0.1/32"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := load(t, tc.file, tc.variable)
			storeOK(t, err)
			var texts []string

			for _, prefix := range got {
				texts = append(texts, prefix.String())
			}

			storeWant(t, strings.Join(texts, " "), tc.want)
		})
	}

	for _, wrong := range []string{"", "proxy.lan", "172.18.0", "10.0.0.1:80", "10.0.0.0/33", "0.0.0.0/0", "::/0", "fe80::1%eth0", "::ffff:10.0.0.0/104"} {
		t.Run("wrong "+wrong, func(t *testing.T) {
			for _, way := range [][2]string{{list("10.0.0.1", wrong), ""}, {"", "10.0.0.1," + wrong}} {
				if _, err := load(t, way[0], way[1]); err == nil || !strings.Contains(err.Error(), "trusted_proxies") && !strings.Contains(err.Error(), "TRUSTED_PROXIES") {
					t.Errorf("%q = %v, want an error that names the setting", way, err)
				}
			}
		})
	}
}
