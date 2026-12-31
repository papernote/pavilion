package app

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"pavilion/cli/internal/api"
	"pavilion/cli/internal/crypto"
)

func TestLogin(t *testing.T) {
	f, e := newFakeServer(t), newEnv(t)
	e.vars["PAVILION_TOKEN"], e.vars["PAVILION_PASSWORD"] = f.token, testPassword
	got := e.ok("login", "--ca-file", e.caFile(f), "--device-name", "nas", f.URL)
	if f.device.Name != "nas" || !strings.Contains(got.out, "Logged in to") {
		t.Fatalf("device name %q, output %q", f.device.Name, got.out)
	}
	for _, s := range []string{f.token, testPassword, crypto.EncodeBase64(f.vault[:])} {
		if strings.Contains(got.out+got.errOut, s) {
			t.Fatal("a secret was printed")
		}
	}
	data := string(must(os.ReadFile(filepath.Join(e.config, "credentials.json"))))
	for _, s := range []string{strings.TrimSpace(testPassword), crypto.EncodeBase64(f.vault[:])} {
		if strings.Contains(data, s) {
			t.Fatal("the password or the vault key was stored")
		}
	}
	delete(e.vars, "PAVILION_TOKEN")
	delete(e.vars, "PAVILION_PASSWORD")
	e.ok("status")
	if got := e.ok("login"); !strings.Contains(got.out, "Already logged in") {
		t.Fatal(got.out)
	}
	e.ok("logout")
	e.expect(ExitAccess, "status")
}

func TestCredentialPermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no permission bits")
	}
	e, _ := setup(t)
	file := filepath.Join(e.config, "credentials.json")
	if mode := must(os.Stat(file)).Mode().Perm(); mode != 0o600 {
		t.Fatalf("file mode %o", mode)
	}
	if mode := must(os.Stat(e.config)).Mode().Perm(); mode != 0o700 {
		t.Fatalf("directory mode %o", mode)
	}
	for path, modes := range map[string][2]os.FileMode{file: {0o640, 0o600}, e.config: {0o750, 0o700}} {
		if err := os.Chmod(path, modes[0]); err != nil {
			t.Fatal(err)
		}
		if got := e.expect(ExitFailure, "status"); !strings.Contains(got.errOut, "accessible to other users") {
			t.Fatal(got.errOut)
		}
		if err := os.Chmod(path, modes[1]); err != nil {
			t.Fatal(err)
		}
	}
	e.ok("status")
}

func TestLoginServerRules(t *testing.T) {
	e := newEnv(t)
	e.vars["PAVILION_TOKEN"] = "pvl_" + crypto.NewID().String() + "_" + crypto.EncodeBase64(make([]byte, 32))
	for _, args := range [][]string{
		{"http://example.com"}, {"http://127.0.0.1:1"}, {"--insecure-http", "http://example.com"}, {"--insecure-http", "http://127.0.0.1.example.com"},
		{"ftp://example.com"}, {"example.com"}, {"https://user@example.com"}, {"https://example.com/path"}, {},
	} {
		e.expect(ExitUsage, append([]string{"login"}, args...)...)
	}
	e.vars["PAVILION_TOKEN"] = "hunter2"
	if got := e.expect(ExitFailure, "login", "https://127.0.0.1:1"); strings.Contains(got.errOut, "hunter2") {
		t.Fatal("the mistyped token was printed")
	}
}

func TestLoginRejectsUntrustedCertificate(t *testing.T) {
	f, e := newFakeServer(t), newEnv(t)
	e.vars["PAVILION_TOKEN"] = f.token
	got := e.expect(ExitNetwork, "login", f.URL)
	if !strings.Contains(got.errOut, "--ca-file") || len(e.slept) != 0 || len(f.requests) != 0 {
		t.Fatal(got.errOut)
	}
}

func TestLoginSecretsFromStdin(t *testing.T) {
	f, e := newFakeServer(t), newEnv(t)
	ca := e.caFile(f)
	stdin := func(text string, args ...string) output {
		return e.runContext(context.Background(), strings.NewReader(text), append([]string{"login", "--ca-file", ca}, args...)...)
	}
	if got := stdin(f.token+"\n", "--token-stdin", f.URL); got.code != ExitUsage || !strings.Contains(got.errOut, "--password-stdin") {
		t.Fatalf("exit code %d: %s", got.code, got.errOut)
	}
	e.expect(ExitAccess, "ls")
	if got := stdin("wrong password\n", "--password-stdin"); got.code != ExitAccess || f.device != nil {
		t.Fatalf("exit code %d: %s", got.code, got.errOut)
	}
	if got := stdin(testPassword+"\n", "--password-stdin"); got.code != ExitOK {
		t.Fatalf("finishing the login failed: %s", got.errOut)
	}
	e.ok("ls")
}

func TestLoginAfterLostAnswer(t *testing.T) {
	f, e := newFakeServer(t), newEnv(t)
	e.vars["PAVILION_TOKEN"], e.vars["PAVILION_PASSWORD"] = f.token, testPassword
	ctx, cancel := context.WithCancel(context.Background())
	f.dropAfter("POST", "/devices")
	e.onSleep = cancel
	if got := e.runContext(ctx, strings.NewReader(""), "login", "--ca-file", e.caFile(f), f.URL); got.code != ExitInterrupted || f.device == nil {
		t.Fatalf("exit code %d: %s", got.code, got.errOut)
	}
	e.onSleep = nil
	delete(e.vars, "PAVILION_PASSWORD")
	e.ok("login")
	e.ok("ls")
}

func TestLoginRefusesForgedVault(t *testing.T) {
	for name, forge := range map[string]func(f *fakeServer, forger *owner, sealed map[string]any){
		"another vault": func(f *fakeServer, forger *owner, sealed map[string]any) {
			sealed["password_envelope"] = api.Bytes(must(crypto.SealKey(crypto.NewKey(), crypto.VaultKeyPasswordContext(f.userID, 1), forger.vault)))
		},
		"another account key": func(f *fakeServer, forger *owner, sealed map[string]any) {
			forger.vault = f.vault
			sealed["account_private_envelope"] = api.Bytes(forger.accountEnvelope())
		},
	} {
		t.Run(name, func(t *testing.T) {
			f, e := newFakeServer(t), newEnv(t)
			forger := newOwner()
			forger.userID = f.userID
			sealed := map[string]any{"version": 1, "password_envelope": api.Bytes(f.passwordEnvelope()), "account_private_envelope": api.Bytes(f.accountEnvelope())}
			forge(f, forger, sealed)
			f.before = func(w http.ResponseWriter, r *http.Request) bool {
				if !strings.HasSuffix(r.URL.Path, "/vault/unlock") {
					return false
				}
				json.NewEncoder(w).Encode(sealed)
				return true
			}
			e.vars["PAVILION_TOKEN"], e.vars["PAVILION_PASSWORD"] = f.token, testPassword
			e.expect(ExitIntegrity, "login", "--ca-file", e.caFile(f), f.URL)
			if f.device != nil {
				t.Fatal("a device was registered")
			}
			e.expect(ExitAccess, "ls")
		})
	}
}

func TestForgedDeviceEnvelope(t *testing.T) {
	e, f := setup(t)
	forger := newOwner()
	forger.userID = f.userID
	f.envelope = forger.sealFor(*f.device)
	e.expect(ExitIntegrity, "ls")
}

func TestLoginRefusesBoundToken(t *testing.T) {
	_, f := setup(t)
	other := newEnv(t)
	other.vars["PAVILION_TOKEN"] = f.token
	if got := other.expect(ExitFailure, "login", "--ca-file", other.caFile(f), f.URL); !strings.Contains(got.errOut, "already bound") {
		t.Fatal(got.errOut)
	}
}

func TestPinnedKeyChange(t *testing.T) {
	e, f := setup(t)
	replacement := newOwner()
	replacement.userID = f.userID
	f.owner = replacement
	f.envelope = f.sealFor(*f.device)
	for _, args := range [][]string{{"ls"}, {"status"}, {"login"}} {
		if got := e.expect(ExitIntegrity, args...); !strings.Contains(got.errOut, "different account key") {
			t.Fatal(got.errOut)
		}
	}
}

func TestVaultVersionIsPinned(t *testing.T) {
	e, f := setup(t)
	f.version = 2
	f.envelope = f.sealFor(*f.device)
	for _, args := range [][]string{{"ls"}, {"status"}, {"login"}} {
		if got := e.expect(ExitIntegrity, args...); !strings.Contains(got.errOut, "different vault key") {
			t.Fatal(got.errOut)
		}
	}
}

func TestVaultKeyIsPinned(t *testing.T) {
	e, f := setup(t)
	honest := f.vault
	// Whoever copied the account key can seal another vault key to this device.
	f.vault = crypto.NewKey()
	f.envelope = f.sealFor(*f.device)
	for _, args := range [][]string{{"ls"}, {"status"}, {"login"}} {
		if got := e.expect(ExitIntegrity, args...); !strings.Contains(got.errOut, "different vault key") {
			t.Fatal(got.errOut)
		}
	}
	f.vault = honest
	f.envelope = f.sealFor(*f.device)
	e.ok("ls")
}

func TestLoginRefusesOlderVault(t *testing.T) {
	f, e := newFakeServer(t), newEnv(t)
	old := f.vault
	f.version, f.vault = 2, crypto.NewKey()
	e.login(f)
	f.version, f.vault, f.device = 1, old, nil
	e.vars["PAVILION_PASSWORD"] = testPassword
	if got := e.expect(ExitIntegrity, "login"); !strings.Contains(got.errOut, "different vault key") {
		t.Fatal(got.errOut)
	}
}

func TestServerRefusals(t *testing.T) {
	e, f := setup(t)
	f.scopes = []string{"files:read"}
	if got := e.expect(ExitAccess, "upload", e.write("a", "a"), "/"); !strings.Contains(got.errOut, "files:write") {
		t.Fatal(got.errOut)
	}
	f.scopes = allScopes
	f.disabled = true
	if got := e.expect(ExitAccess, "ls"); !strings.Contains(got.errOut, "administrator must enable") {
		t.Fatal(got.errOut)
	}
	f.disabled = false
	f.failTimes(1, "POST", "/uploads", 413, "quota_exceeded", nil)
	if got := e.expect(ExitQuota, "upload", e.write("a", "a"), "/"); !strings.Contains(got.errOut, "size limit is reached") {
		t.Fatal(got.errOut)
	}
	f.failTimes(1, "GET", "/me", 401, "unauthorized", nil)
	e.expect(ExitAccess, "ls")
	f.failTimes(1, "GET", "/me", 302, "", http.Header{"Location": {"https://example.com/"}})
	e.expect(ExitFailure, "ls")
}

func TestRetries(t *testing.T) {
	e, f := setup(t)
	e.slept = nil
	f.failTimes(1, "GET", "/me", 429, "rate_limited", http.Header{"Retry-After": {"42"}})
	e.ok("ls")
	if len(e.slept) != 1 || e.slept[0].Seconds() != 42 {
		t.Fatalf("slept %v", e.slept)
	}
	f.failTimes(1, "GET", "/me", 429, "rate_limited", http.Header{"Retry-After": {"86400"}})
	e.expect(ExitNetwork, "ls")
	e.slept = nil
	f.failTimes(-1, "GET", "/me", 503, "internal", nil)
	e.expect(ExitNetwork, "ls")
	if len(e.slept) != 5 || e.slept[4] <= e.slept[0] {
		t.Fatalf("slept %v", e.slept)
	}
}

func TestStatusJSON(t *testing.T) {
	e, _ := setup(t)
	var got statusOutput
	if err := json.Unmarshal([]byte(e.ok("status", "--json").out), &got); err != nil {
		t.Fatal(err)
	}
	if got.Username != "alice" || got.State != "ready" || len(got.Scopes) != 4 || got.UsedBytes != 2048 {
		t.Fatalf("%+v", got)
	}
}
