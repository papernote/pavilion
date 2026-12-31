// Package config loads the server configuration from defaults, a JSON file and the environment.
package config

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const envPrefix = "PAVILION_"

type Config struct {
	Listen             string `json:"listen"`
	PublicURL          string `json:"public_url"`
	TLSCert            string `json:"tls_cert"`
	TLSKey             string `json:"tls_key"`
	InsecureHTTP       bool   `json:"insecure_http"`
	HTTPRedirectListen string `json:"http_redirect_listen"`
	TrustedProxy       string `json:"trusted_proxy"`
	DatabasePath       string `json:"database_path"`
	StoragePath        string `json:"storage_path"`
	UploadsPath        string `json:"uploads_path"`
	BackupPath         string `json:"backup_path"`
	LogPath            string `json:"log_path"`

	// Harmless oddities, logged once logging is up.
	Warnings []string `json:"-"`

	origin  *url.URL
	proxies netip.Prefix
}

func Default() Config {
	return Config{
		Listen:       "127.0.0.1:8443",
		PublicURL:    "https://localhost:8443",
		DatabasePath: "./data/db/pavilion.db",
		StoragePath:  "./data/objects",
		UploadsPath:  "./data/uploads",
		BackupPath:   "./data/backups",
		LogPath:      "./data/logs/pavilion.log",
	}
}

// Load merges defaults, the optional JSON file and environ, then validates everything except TLS files.
func Load(file string, environ []string) (*Config, error) {
	c := Default()
	if file != "" {
		data, err := os.ReadFile(file)
		if err != nil {
			return nil, fmt.Errorf("read config: %w", err)
		}
		if err := json.Unmarshal(data, &c, json.RejectUnknownMembers(true)); err != nil {
			return nil, fmt.Errorf("parse config %s: %w", file, err)
		}
	}
	if err := c.applyEnv(environ); err != nil {
		return nil, err
	}
	if err := c.validate(); err != nil {
		return nil, err
	}
	return &c, nil
}

func (c *Config) applyEnv(environ []string) error {
	targets := map[string]*string{
		"LISTEN":               &c.Listen,
		"PUBLIC_URL":           &c.PublicURL,
		"TLS_CERT":             &c.TLSCert,
		"TLS_KEY":              &c.TLSKey,
		"HTTP_REDIRECT_LISTEN": &c.HTTPRedirectListen,
		"TRUSTED_PROXY":        &c.TrustedProxy,
		"DATABASE_PATH":        &c.DatabasePath,
		"STORAGE_PATH":         &c.StoragePath,
		"UPLOADS_PATH":         &c.UploadsPath,
		"BACKUP_PATH":          &c.BackupPath,
		"LOG_PATH":             &c.LogPath,
	}
	for _, kv := range environ {
		name, value, _ := strings.Cut(kv, "=")
		key, ours := strings.CutPrefix(name, envPrefix)
		if !ours {
			continue
		}
		if key == "INSECURE_HTTP" {
			b, err := strconv.ParseBool(value)
			if err != nil {
				return fmt.Errorf("%s must be true or false", name)
			}
			c.InsecureHTTP = b
		} else if target, ok := targets[key]; ok {
			*target = value
		} else {
			// Orchestrators and the CLI also set PAVILION_ variables, so these cannot be fatal.
			c.Warnings = append(c.Warnings, "ignoring unknown environment variable "+name)
		}
	}
	return nil
}

func (c *Config) validate() error {
	var errs []error
	fail := func(format string, args ...any) { errs = append(errs, fmt.Errorf(format, args...)) }

	if err := checkAddress(c.Listen); err != nil {
		fail("listen: %w", err)
	}
	if c.HTTPRedirectListen != "" {
		if err := checkAddress(c.HTTPRedirectListen); err != nil {
			fail("http_redirect_listen: %w", err)
		}
		if c.InsecureHTTP {
			fail("http_redirect_listen cannot be combined with insecure_http")
		}
	}
	if c.InsecureHTTP && !isLoopback(c.Listen) {
		fail("insecure_http is only allowed when listen is a loopback address")
	}
	if (c.TLSCert == "") != (c.TLSKey == "") {
		fail("tls_cert and tls_key must be set together")
	}
	if c.InsecureHTTP && c.TLSCert != "" {
		fail("insecure_http cannot be combined with tls_cert and tls_key")
	}
	origin, err := parseOrigin(c.PublicURL, c.InsecureHTTP)
	if err != nil {
		fail("public_url: %w", err)
	}
	c.origin = origin
	if c.TrustedProxy != "" {
		if c.proxies, err = parseNetwork(c.TrustedProxy); err != nil {
			fail("trusted_proxy: %w", err)
		}
	}

	for _, p := range []struct{ key, value string }{
		{"database_path", c.DatabasePath},
		{"storage_path", c.StoragePath},
		{"uploads_path", c.UploadsPath},
		{"backup_path", c.BackupPath},
		{"log_path", c.LogPath},
	} {
		if p.value == "" {
			fail("%s must not be empty", p.key)
		}
	}
	if c.StoragePath != "" && filepath.Clean(c.StoragePath) == filepath.Clean(c.UploadsPath) {
		fail("storage_path and uploads_path must be different directories")
	}
	return errors.Join(errs...)
}

func (c *Config) RequireTLS() error {
	if !c.InsecureHTTP && c.TLSCert == "" {
		return errors.New("tls_cert and tls_key are required; run the cert subcommand to create a test certificate")
	}
	return nil
}

// Origin returns the parsed public_url, which has only a scheme and a host.
func (c *Config) Origin() *url.URL {
	u := *c.origin
	return &u
}

// Proxies returns the parsed trusted_proxy, which contains no address when it is unset.
func (c *Config) Proxies() netip.Prefix { return c.proxies }

func parseNetwork(raw string) (netip.Prefix, error) {
	if addr, err := netip.ParseAddr(raw); err == nil {
		addr = addr.Unmap()
		return netip.PrefixFrom(addr, addr.BitLen()), nil
	}
	prefix, err := netip.ParsePrefix(raw)
	if err != nil {
		return prefix, errors.New("must be an IP address or a network such as 172.30.0.0/24")
	}
	return prefix, nil
}

func parseOrigin(raw string, allowHTTP bool) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, errors.New("not a valid URL")
	}
	if u.Scheme != "https" && !(allowHTTP && u.Scheme == "http") {
		return nil, errors.New("must use https")
	}
	if u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return nil, errors.New("must be only a scheme, host and optional port")
	}
	return &url.URL{Scheme: u.Scheme, Host: strings.ToLower(u.Host)}, nil
}

func checkAddress(addr string) error {
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return errors.New("must be host:port")
	}
	if _, err := strconv.ParseUint(port, 10, 16); err != nil {
		return errors.New("port must be a number up to 65535")
	}
	return nil
}

func isLoopback(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	if host == "localhost" {
		return true
	}
	ip, err := netip.ParseAddr(host)
	return err == nil && ip.Unmap().IsLoopback()
}
