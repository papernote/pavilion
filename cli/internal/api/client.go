// Package api is a client for the external Pavilion API.
package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"

	"pavilion/cli/internal/crypto"
)

const (
	prefix       = "/api/v1/external"
	maxJSON      = 256 << 20
	maxErrorBody = 64 << 10
	// A list may hold every item of a user, which the server limits to a million.
	maxList        = 2 << 30
	maxListNodes   = 1_000_000
	maxListNode    = 1 << 20
	maxAttempts    = 6
	maxBusy        = 20
	maxBackoff     = 30 * time.Second
	maxRetryAfter  = 5 * time.Minute
	requestTimeout = 10 * time.Minute
)

// Error is a failure reported by the server.
type Error struct {
	Status     int
	Code       string
	Message    string
	RetryAfter time.Duration
}

func (e *Error) Error() string { return fmt.Sprintf("server: %s (%s)", e.Message, e.Code) }

// IsCode reports whether err is a server error with the given code.
func IsCode(err error, code string) bool {
	e, ok := errors.AsType[*Error](err)
	return ok && e.Code == code
}

// NetworkError means that no usable answer arrived.
type NetworkError struct{ Err error }

func (e *NetworkError) Error() string { return "cannot reach the server: " + e.Err.Error() }
func (e *NetworkError) Unwrap() error { return e.Err }

// Token is a bearer token; it formats as a redacted string.
type Token string

func (Token) String() string   { return "[redacted]" }
func (Token) GoString() string { return "[redacted]" }

// ParseToken checks the shape so that a mistyped token never leaves the machine.
func ParseToken(s string) (Token, error) {
	parts := strings.SplitN(strings.TrimSpace(s), "_", 3)
	if len(parts) == 3 && parts[0] == "pvl" {
		_, idErr := crypto.ParseID(parts[1])
		secret, err := crypto.DecodeBase64(parts[2])
		if idErr == nil && err == nil && len(secret) == 32 {
			return Token(strings.Join(parts, "_")), nil
		}
	}
	return "", errors.New("this is not a Pavilion API token")
}

// ParseServer validates a server URL and returns it without a trailing slash.
func ParseServer(raw string, insecureHTTP bool) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.Hostname() == "" {
		return "", errors.New("the server must be a URL such as https://cloud.example.com")
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return "", errors.New("the server URL must contain only a scheme, host and optional port")
	}
	switch u.Scheme {
	case "https":
	case "http":
		if !insecureHTTP {
			return "", errors.New("plain http is refused; use https, or --insecure-http for a server on this machine")
		}
		if !isLoopback(u.Hostname()) {
			return "", errors.New("--insecure-http is only allowed for a loopback address")
		}
	default:
		return "", errors.New("the server URL must start with https://")
	}
	return u.Scheme + "://" + strings.ToLower(u.Host), nil
}

func isLoopback(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip, err := netip.ParseAddr(host)
	return err == nil && ip.Unmap().IsLoopback()
}

type Options struct {
	Server string
	Token  Token
	CAPEM  []byte
	Agent  string
	// Sleep and Notify may be nil.
	Sleep  func(context.Context, time.Duration) error
	Notify func(string)
}

type Client struct {
	opts Options
	http *http.Client
}

func New(o Options) (*Client, error) {
	tlsConfig := &tls.Config{MinVersion: tls.VersionTLS12}
	if len(o.CAPEM) > 0 {
		pool, err := x509.SystemCertPool()
		if err != nil {
			pool = x509.NewCertPool()
		}
		if !pool.AppendCertsFromPEM(o.CAPEM) {
			return nil, errors.New("the CA file contains no PEM certificate")
		}
		tlsConfig.RootCAs = pool
	}
	if o.Sleep == nil {
		o.Sleep = Sleep
	}
	if o.Notify == nil {
		o.Notify = func(string) {}
	}
	transport := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		TLSClientConfig:       tlsConfig,
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: 2 * time.Minute,
		IdleConnTimeout:       90 * time.Second,
		// Keeps a connection for each parallel chunk when HTTP/2 is not available.
		MaxIdleConnsPerHost: 4,
		ForceAttemptHTTP2:   true,
	}
	return &Client{opts: o, http: &http.Client{
		Transport: transport,
		Timeout:   requestTimeout,
		// Following a redirect could hand the token to another host.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

// Sleep waits for d or until ctx ends.
func Sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

type request struct {
	method, path string
	body         []byte
	header       map[string]string
	limit        int64
	// decode reads a successful response itself, once per attempt.
	decode func(io.Reader) error
}

var errOversized = errors.New("the server sent an oversized response")

// send retries transient failures with the same bytes; repeated means an earlier try may have succeeded.
func (c *Client) send(ctx context.Context, r request) (body []byte, repeated bool, err error) {
	for attempt := 1; ; attempt++ {
		body, err = c.once(ctx, r)
		if err == nil {
			return body, repeated, nil
		}
		if ctx.Err() != nil {
			return nil, repeated, ctx.Err()
		}
		delay, ok := retryDelay(err, attempt)
		if !ok {
			return nil, repeated, err
		}
		if !IsCode(err, "rate_limited") {
			repeated = true
		}
		if delay >= 5*time.Second {
			c.opts.Notify(fmt.Sprintf("%v; trying again in %s", err, delay.Round(time.Second)))
		}
		if err := c.opts.Sleep(ctx, delay); err != nil {
			return nil, repeated, err
		}
	}
}

func retryDelay(err error, attempt int) (time.Duration, bool) {
	limit := maxAttempts
	if IsCode(err, "rate_limited") {
		// Other clients of the same user may hold all upload slots for a while.
		limit = maxBusy
	}
	if attempt >= limit {
		return 0, false
	}
	backoff := min(500*time.Millisecond<<(attempt-1), maxBackoff)
	backoff += rand.N(backoff / 2)
	if e, ok := errors.AsType[*Error](err); ok {
		if e.Status == http.StatusTooManyRequests {
			return max(e.RetryAfter, backoff), e.RetryAfter <= maxRetryAfter
		}
		return backoff, e.Status >= 500 && e.Status != http.StatusNotImplemented && e.Code != "server_full"
	}
	if _, ok := errors.AsType[*tls.CertificateVerificationError](err); ok {
		return 0, false
	}
	_, ok := errors.AsType[*NetworkError](err)
	return backoff, ok
}

func (c *Client) once(ctx context.Context, r request) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, r.method, c.opts.Server+prefix+r.path, bytes.NewReader(r.body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+string(c.opts.Token))
	req.Header.Set("User-Agent", c.opts.Agent)
	for k, v := range r.header {
		req.Header.Set(k, v)
	}
	res, err := c.http.Do(req)
	if err != nil {
		return nil, &NetworkError{err}
	}
	defer res.Body.Close()
	if r.decode != nil && res.StatusCode >= 200 && res.StatusCode <= 299 {
		return nil, r.decode(res.Body)
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, max(r.limit+1, maxErrorBody)))
	if err != nil {
		return nil, &NetworkError{err}
	}
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return nil, parseError(res, body)
	}
	if int64(len(body)) > r.limit {
		return nil, errOversized
	}
	return body, nil
}

func parseError(res *http.Response, body []byte) error {
	var payload struct {
		Error struct{ Code, Message string }
	}
	if json.Unmarshal(body, &payload) != nil || payload.Error.Code == "" {
		payload.Error.Code = "http_" + strconv.Itoa(res.StatusCode)
		payload.Error.Message = "unexpected response " + res.Status
	}
	e := &Error{Status: res.StatusCode, Code: payload.Error.Code, Message: payload.Error.Message}
	value := res.Header.Get("Retry-After")
	if seconds, err := strconv.Atoi(value); err == nil && seconds >= 0 {
		e.RetryAfter = time.Duration(min(seconds, 1<<30)) * time.Second
	} else if at, err := http.ParseTime(value); err == nil {
		e.RetryAfter = max(0, time.Until(at))
	}
	return e
}

func (c *Client) call(ctx context.Context, method, path string, in, out any) (repeated bool, err error) {
	r := request{method: method, path: path, limit: maxJSON}
	if in != nil {
		if r.body, err = json.Marshal(in); err != nil {
			return false, err
		}
		r.header = map[string]string{"Content-Type": "application/json"}
	}
	body, repeated, err := c.send(ctx, r)
	if err != nil || out == nil {
		return repeated, err
	}
	if err := json.Unmarshal(body, out); err != nil {
		return repeated, fmt.Errorf("the server sent an invalid response: %w", err)
	}
	return repeated, nil
}

func (c *Client) Me(ctx context.Context) (*Me, error) {
	var out Me
	_, err := c.call(ctx, "GET", "/me", nil, &out)
	return &out, err
}

func (c *Client) UnlockVault(ctx context.Context, authKey crypto.Key) (*SealedVault, error) {
	var out SealedVault
	_, err := c.call(ctx, "POST", "/vault/unlock", map[string]Bytes{"current_auth_key": authKey[:]}, &out)
	return &out, err
}

func (c *Client) RegisterDevice(ctx context.Context, r DeviceRegistration) error {
	_, err := c.call(ctx, "POST", "/devices", r, nil)
	return err
}

func (c *Client) list(ctx context.Context, query string) (nodes []Node, err error) {
	_, _, err = c.send(ctx, request{method: "GET", path: "/nodes?" + query, limit: maxJSON, decode: func(body io.Reader) error {
		nodes, err = decodeNodes(body)
		return err
	}})
	if err != nil {
		return nil, err
	}
	return nodes, nil
}

// Children lists a folder; nil is the root.
func (c *Client) Children(ctx context.Context, parent *crypto.ID) ([]Node, error) {
	if parent == nil {
		return c.list(ctx, "parent=root")
	}
	return c.list(ctx, "parent="+parent.String())
}

func (c *Client) AllNodes(ctx context.Context) ([]Node, error) { return c.list(ctx, "view=all") }

func (c *Client) Node(ctx context.Context, id crypto.ID) (*Node, error) {
	var out Node
	_, err := c.call(ctx, "GET", "/nodes/"+id.String(), nil, &out)
	if err == nil && out.ID != id {
		return nil, errors.New("the server returned a different item than requested")
	}
	return &out, err
}

func (c *Client) CreateFolder(ctx context.Context, f NewFolder) (*Node, error) {
	var out Node
	_, err := c.call(ctx, "POST", "/nodes", f, &out)
	return &out, err
}

// Update renames a node, and moves it when move is set; a nil parent is the root.
func (c *Client) Update(ctx context.Context, id crypto.ID, revision int64, meta []byte, move bool, parent *crypto.ID) (*Node, error) {
	in := map[string]any{"revision": revision, "meta_envelope": Bytes(meta)}
	if move {
		in["parent_id"] = parent
	}
	var out Node
	repeated, err := c.call(ctx, "PATCH", "/nodes/"+id.String(), in, &out)
	if repeated && IsCode(err, "conflict") {
		// The first try may have been applied although its answer was lost.
		if n, getErr := c.Node(ctx, id); getErr == nil && bytes.Equal(n.MetaEnvelope, meta) {
			return n, nil
		}
	}
	return &out, err
}

func (c *Client) Copy(ctx context.Context, source crypto.ID, in NewCopy) (*Node, error) {
	var out Node
	_, err := c.call(ctx, "POST", "/nodes/"+source.String()+"/copy", in, &out)
	return &out, err
}

func (c *Client) Trash(ctx context.Context, id crypto.ID) error {
	var out Node
	repeated, err := c.call(ctx, "POST", "/nodes/"+id.String()+"/trash", nil, &out)
	if err != nil && repeated {
		if n, getErr := c.Node(ctx, id); getErr == nil && n.TrashedAt != nil {
			return nil
		}
	}
	if err == nil && (out.ID != id || out.TrashedAt == nil) {
		return errors.New("the server did not confirm that the item is in the trash")
	}
	return err
}

func (c *Client) DeletePermanently(ctx context.Context, id crypto.ID) error {
	repeated, err := c.call(ctx, "DELETE", "/nodes/"+id.String(), nil, nil)
	if repeated && (IsCode(err, "not_found") || IsCode(err, "gone")) {
		return nil
	}
	return err
}

func (c *Client) Chunk(ctx context.Context, node, content crypto.ID, index uint32, size uint64) ([]byte, error) {
	path := fmt.Sprintf("/nodes/%s/content/%s/chunks/%d", node, content, index)
	body, _, err := c.send(ctx, request{method: "GET", path: path, limit: int64(size)})
	return body, err
}

func (c *Client) StartUpload(ctx context.Context, u NewUpload) error {
	_, err := c.call(ctx, "POST", "/uploads", u, nil)
	return err
}

func (c *Client) Upload(ctx context.Context, id crypto.ID) (*Upload, error) {
	var out Upload
	_, err := c.call(ctx, "GET", "/uploads/"+id.String(), nil, &out)
	return &out, err
}

func (c *Client) PutChunk(ctx context.Context, content crypto.ID, index uint32, record []byte) error {
	sum := sha256.Sum256(record)
	_, _, err := c.send(ctx, request{
		method: "PUT",
		path:   fmt.Sprintf("/uploads/%s/chunks/%d", content, index),
		body:   record,
		limit:  maxJSON,
		header: map[string]string{
			"Content-Type":   "application/octet-stream",
			"X-Chunk-SHA256": hex.EncodeToString(sum[:]),
		},
	})
	return err
}

func (c *Client) CommitUpload(ctx context.Context, content crypto.ID, in Commit) (*Node, error) {
	var out Node
	_, err := c.call(ctx, "POST", "/uploads/"+content.String()+"/commit", in, &out)
	return &out, err
}

func (c *Client) AbortUpload(ctx context.Context, content crypto.ID) error {
	_, err := c.call(ctx, "DELETE", "/uploads/"+content.String(), nil, nil)
	return err
}
