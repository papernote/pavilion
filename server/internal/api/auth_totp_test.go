package api

import (
	"crypto/hmac"
	"crypto/sha1"
	"encoding/binary"
	"fmt"
	"maps"
	"testing"
	"time"
)

// app is an authenticator app; its codes are for the step that is offset steps away from now.
type app struct{ secret []byte }

func (a app) code(offset int64) string {
	mac := hmac.New(sha1.New, a.secret)
	binary.Write(mac, binary.BigEndian, time.Now().Unix()/30+offset)
	sum := mac.Sum(nil)
	return fmt.Sprintf("%06d", binary.BigEndian.Uint32(sum[sum[19]&15:])&0x7fffffff%1_000_000)
}

func (a app) wrong() string {
	for i := range 10 {
		code := fmt.Sprintf("%06d", i)
		if code != a.code(-1) && code != a.code(0) && code != a.code(1) && code != a.code(2) {
			return code
		}
	}
	panic("unreachable")
}

// newApp waits when the current step is about to end, because the tests compute codes before they send them.
func newApp() app {
	if left := 30 - time.Now().Unix()%30; left <= 5 {
		time.Sleep(time.Duration(left) * time.Second)
	}
	return app{[]byte("12345678901234567890")}
}

func (p *person) enableTOTP() app {
	p.s.t.Helper()
	a := newApp()
	p.want(204, "POST", "/account/totp/enable", obj{"current_auth_key": p.authKey, "secret": b64(a.secret), "code": a.code(-1)})
	return a
}

func (p *person) withCode(code string) obj {
	c := p.credentials()
	c["totp_code"] = code
	return c
}

func TestTwoFactorSetup(t *testing.T) {
	s := newSite(t)
	p := s.admin()
	enabled := func() any { return p.want(200, "GET", "/account/totp", nil)["enabled"] }
	a := newApp()
	body := obj{"current_auth_key": p.authKey, "secret": b64(a.secret), "code": a.code(0)}
	for code, change := range map[string]obj{
		"forbidden":    {"current_auth_key": random32()},
		"totp_invalid": {"code": a.wrong()},
		"bad_request":  {"secret": b64(a.secret[:19])},
	} {
		bad := maps.Clone(body)
		maps.Copy(bad, change)
		p.wantCode(code, "POST", "/account/totp/enable", bad)
	}
	if enabled() != false {
		t.Fatal("a failed setup turned two-factor sign-in on")
	}
	p.want(204, "POST", "/account/totp/enable", body)
	p.wantCode("conflict", "POST", "/account/totp/enable", body)
	if enabled() != true {
		t.Fatal("two-factor sign-in is off")
	}
	p.wantCode("forbidden", "POST", "/account/totp/disable", obj{"current_auth_key": random32()})
	p.want(204, "POST", "/account/totp/disable", obj{"current_auth_key": p.authKey})
	p.wantCode("conflict", "POST", "/account/totp/disable", obj{"current_auth_key": p.authKey})
	p.elsewhere()
}

func TestTwoFactorLogin(t *testing.T) {
	s := newSite(t)
	p := s.admin()
	s.member("other").elsewhere()
	a := p.enableTOTP()

	b := s.browser()
	wrong := p.withCode(a.code(0))
	wrong["auth_key"] = random32()
	b.wantCode("unauthorized", "POST", "/auth/login", wrong)
	b.wantCode("totp_required", "POST", "/auth/login", p.credentials())
	b.wantCode("totp_invalid", "POST", "/auth/login", p.withCode(a.wrong()))
	b.wantCode("totp_invalid", "POST", "/auth/login", p.withCode(a.code(-1)))
	if len(b.cookies) != 0 {
		t.Fatalf("cookies before the second factor: %v", b.cookies)
	}
	code := a.code(0)
	b.want(200, "POST", "/auth/login", p.withCode(code))
	s.browser().wantCode("totp_invalid", "POST", "/auth/login", p.withCode(code))
	p.clone().wantCode("totp_required", "POST", "/auth/login", p.credentials())
	if n := s.number(`SELECT count(*) FROM events WHERE type = 'totp_failed'`); n != 1 {
		t.Errorf("%d failures recorded", n)
	}
	// Repeating the registration must not get around the second factor.
	s.browser().wantCode("conflict", "POST", "/auth/register", p.registration)
}

func TestTwoFactorGuessesAreLimited(t *testing.T) {
	s := newSite(t)
	p := s.admin()
	a := p.enableTOTP()
	// A known browser may try more passwords than codes, so this limit is the one for codes.
	known := p.clone()
	for range 5 {
		known.wantCode("totp_invalid", "POST", "/auth/login", p.withCode(a.wrong()))
	}
	known.wantCode("rate_limited", "POST", "/auth/login", p.withCode(a.code(0)))
	if wait := known.last.Get("Retry-After"); wait != "30" {
		t.Errorf("Retry-After = %s", wait)
	}
	s.browser().want(200, "POST", "/auth/login", p.withCode(a.code(0)))
}

func TestRecoveryTurnsTwoFactorOff(t *testing.T) {
	s := newSite(t)
	p := s.admin()
	p.enableTOTP()
	b := s.browser()
	token := b.want(200, "POST", "/auth/recovery/start", obj{"username": p.name, "recovery_auth": p.recoveryAuth})["recovery_token"].(string)
	finish := recoveryFinish(token, 1)
	b.want(200, "POST", "/auth/recovery/finish", finish)
	s.browser().want(200, "POST", "/auth/login", obj{"username": p.name, "auth_key": finish["auth_key"]})
}
