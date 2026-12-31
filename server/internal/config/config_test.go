package config

import (
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFile(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestPrecedence(t *testing.T) {
	file := writeFile(t, `{"listen":"127.0.0.1:1000","public_url":"https://file.example","storage_path":"/file"}`)
	c, err := Load(file, []string{"PAVILION_LISTEN=0.0.0.0:2000", "HOME=/x"})
	if err != nil {
		t.Fatal(err)
	}
	if c.Listen != "0.0.0.0:2000" || c.StoragePath != "/file" || c.UploadsPath != "./data/uploads" {
		t.Fatalf("wrong precedence: %+v", c)
	}
	if got := c.Origin().String(); got != "https://file.example" {
		t.Fatalf("origin = %s", got)
	}
}

func TestDefaultsNeedTLS(t *testing.T) {
	c, err := Load("", nil)
	if err != nil {
		t.Fatal(err)
	}
	if c.Listen != "127.0.0.1:8443" {
		t.Fatalf("default bind is %s", c.Listen)
	}
	if c.RequireTLS() == nil {
		t.Fatal("defaults must not serve without TLS")
	}
}

func TestInvalid(t *testing.T) {
	cases := map[string]struct {
		file string
		env  []string
		want string
	}{
		"unknown key":          {file: `{"listne":"x"}`, want: "listne"},
		"key case":             {file: `{"Listen":"127.0.0.1:1"}`, want: "Listen"},
		"trailing data":        {file: `{} {}`, want: "parse config"},
		"bad address":          {env: []string{"PAVILION_LISTEN=nope"}, want: "listen"},
		"bad port":             {env: []string{"PAVILION_LISTEN=127.0.0.1:99999"}, want: "port"},
		"insecure public":      {env: []string{"PAVILION_INSECURE_HTTP=true", "PAVILION_LISTEN=0.0.0.0:80"}, want: "loopback"},
		"insecure all":         {env: []string{"PAVILION_INSECURE_HTTP=true", "PAVILION_LISTEN=:80"}, want: "loopback"},
		"insecure not bool":    {env: []string{"PAVILION_INSECURE_HTTP=maybe"}, want: "true or false"},
		"http without flag":    {env: []string{"PAVILION_PUBLIC_URL=http://localhost"}, want: "https"},
		"url with path":        {env: []string{"PAVILION_PUBLIC_URL=https://a.example/x"}, want: "public_url"},
		"url with credentials": {env: []string{"PAVILION_PUBLIC_URL=https://u:p@a.example"}, want: "public_url"},
		"half TLS":             {env: []string{"PAVILION_TLS_CERT=c"}, want: "together"},
		"empty path":           {env: []string{"PAVILION_DATABASE_PATH="}, want: "database_path"},
		"same directories":     {env: []string{"PAVILION_UPLOADS_PATH=./data/objects/"}, want: "different"},
		"proxy by name":        {env: []string{"PAVILION_TRUSTED_PROXY=caddy"}, want: "trusted_proxy"},
		"redirect without TLS": {env: []string{"PAVILION_INSECURE_HTTP=1", "PAVILION_HTTP_REDIRECT_LISTEN=:80"}, want: "http_redirect_listen"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			file := ""
			if tc.file != "" {
				file = writeFile(t, tc.file)
			}
			_, err := Load(file, tc.env)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want mention of %q", err, tc.want)
			}
		})
	}
}

func TestInsecureLoopback(t *testing.T) {
	for _, listen := range []string{"127.0.0.1:80", "[::1]:80", "localhost:80"} {
		c, err := Load("", []string{"PAVILION_INSECURE_HTTP=true", "PAVILION_LISTEN=" + listen, "PAVILION_PUBLIC_URL=http://localhost"})
		if err != nil {
			t.Fatalf("%s: %v", listen, err)
		}
		if err := c.RequireTLS(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestTrustedProxy(t *testing.T) {
	for value, want := range map[string]bool{"": false, "172.30.0.200": true, "172.30.0.0/24": true, "172.30.0.2": false, "fd00::/8": false} {
		c, err := Load("", []string{"PAVILION_TRUSTED_PROXY=" + value})
		if err != nil {
			t.Fatalf("%s: %v", value, err)
		}
		if got := c.Proxies().Contains(netip.MustParseAddr("172.30.0.200")); got != want {
			t.Errorf("%q trusts the proxy: %v", value, got)
		}
	}
}

func TestUnknownEnvironmentWarns(t *testing.T) {
	c, err := Load("", []string{"PAVILION_PORT=secret-value"})
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Warnings) != 1 || strings.Contains(c.Warnings[0], "secret-value") {
		t.Fatalf("warnings = %q", c.Warnings)
	}
}
