package auth

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"
)

func TestLimiterDelaysGrowAndDecay(t *testing.T) {
	now := time.Unix(1000, 0)
	l := NewLimiter()
	l.now = func() time.Time { return now }
	rule := Rule{Free: 3, Base: time.Second, Max: 10 * time.Second, Leak: time.Minute}
	wait := func() time.Duration {
		if limit, ok := errors.AsType[*LimitError](l.Allow("k", rule)); ok {
			return limit.RetryAfter
		}
		return 0
	}
	for i := range 3 {
		if d := wait(); d != 0 {
			t.Fatalf("attempt %d waits %s", i, d)
		}
	}
	for _, want := range []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 10 * time.Second, 10 * time.Second} {
		got := wait()
		if got > want || got < want*9/10 {
			t.Fatalf("delay = %s, want about %s", got, want)
		}
		now = now.Add(got)
		if d := wait(); d != 0 {
			t.Fatalf("still blocked for %s", d)
		}
	}
	now = now.Add(time.Hour)
	for range 3 {
		if d := wait(); d != 0 {
			t.Fatalf("not forgiven: %s", d)
		}
	}
	l.reset("k")
	if d := wait(); d != 0 {
		t.Fatalf("reset key waits %s", d)
	}
}

func TestLimiterMemoryIsBounded(t *testing.T) {
	l := NewLimiter()
	l.size = 100
	for i := range 1000 {
		if err := l.Allow(fmt.Sprint(i), LookupRule); err != nil {
			t.Fatal(err)
		}
	}
	if len(l.entries) != 100 {
		t.Fatalf("%d entries", len(l.entries))
	}
}

func TestLinkGuessesFromManyAddresses(t *testing.T) {
	now := time.Unix(1000, 0)
	l := NewLimiter()
	l.now = func() time.Time { return now }
	checked := 0
	for i := range 200 {
		for range 3 {
			if _, err := l.BeginLink("share", fmt.Sprintf("192.0.2.%d", i)); err == nil {
				checked++
			}
		}
	}
	if checked > 260 {
		t.Fatalf("%d guesses at once", checked)
	}
	succeeded, err := l.BeginLink("share", "198.51.100.1")
	if err != nil {
		t.Fatal("a new visitor is locked out")
	}
	succeeded()
	if _, err := l.BeginLink("share", "192.0.2.1"); err == nil {
		t.Fatal("an address that failed before is not slowed down")
	} else if limit, _ := errors.AsType[*LimitError](err); limit.RetryAfter > 10*time.Second {
		t.Fatalf("waits %s", limit.RetryAfter)
	}
	if _, err := l.BeginLink("another share", "192.0.2.1"); err != nil {
		t.Fatal("another link is affected")
	}
}

func TestNetwork(t *testing.T) {
	for ip, want := range map[string]string{"192.0.2.1": "192.0.2.1", "2001:db8:1:2:3::4": "2001:db8:1:2::/64", "": ""} {
		if got := network(ip); got != want {
			t.Errorf("%q -> %q", ip, got)
		}
	}
}

func TestHash(t *testing.T) {
	h := newHasher()
	key := bytes.Repeat([]byte{7}, 32)
	a, err := h.hash(t.Context(), key)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := h.hash(t.Context(), key); a == b {
		t.Error("the salt is not random")
	}
	if ok, err := h.verify(t.Context(), a, key); err != nil || !ok {
		t.Errorf("right key: %v %v", ok, err)
	}
	if ok, err := h.verify(t.Context(), a, bytes.Repeat([]byte{8}, 32)); err != nil || ok {
		t.Errorf("wrong key: %v %v", ok, err)
	}
	if ok, err := h.verify(t.Context(), dummyHash, key); err != nil || ok {
		t.Errorf("dummy: %v %v", ok, err)
	}
	for _, bad := range []string{"", "x", "$argon2id$v=19$m=19456,t=0,p=1$AAAA$AAAA", "$argon2i$v=19$m=19456,t=2,p=1$AAAA$AAAA", "$argon2id$v=19$m=19456,t=2,p=1$AAAA$"} {
		if ok, err := h.verify(t.Context(), bad, key); err == nil || ok {
			t.Errorf("%q was accepted", bad)
		}
	}
	for range cap(h.slots) {
		h.slots <- struct{}{}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if _, err := h.hash(ctx, key); err == nil {
		t.Error("the number of parallel computations is not bounded")
	}
}

// The expected codes are the last six digits of the SHA-1 values in RFC 6238, appendix B.
func TestTOTP(t *testing.T) {
	secret := []byte("12345678901234567890")
	for seconds, code := range map[int64]string{1111111109: "081804", 1234567890: "005924", 2000000000: "279037", 20000000000: "353130"} {
		for drift, want := range map[int64]bool{-60: false, -30: true, 0: true, 30: true, 60: false} {
			step, ok := matchTOTP(secret, code, time.Unix(seconds+drift, 0))
			if ok != want || ok && step != seconds/totpPeriod {
				t.Errorf("%s with drift %d: %d %v", code, drift, step, ok)
			}
		}
	}
	for _, code := range []string{"", "28708", "2870822", "287083"} {
		if _, ok := matchTOTP(secret, code, time.Unix(59, 0)); ok {
			t.Errorf("%q was accepted", code)
		}
	}
}

func TestChallengesAreSingleUseAndExpire(t *testing.T) {
	c := newChallenges()
	id := c.put(&webauthn.SessionData{}, "s")
	if _, ok := c.take(id, "other"); ok {
		t.Error("another session used the challenge")
	}
	if _, ok := c.take(id, "s"); !ok {
		t.Error("challenge was refused")
	}
	if _, ok := c.take(id, "s"); ok {
		t.Error("challenge was used twice")
	}
	id = c.put(&webauthn.SessionData{}, "")
	x := c.items[id]
	x.expires = time.Now()
	c.items[id] = x
	if _, ok := c.take(id, ""); ok {
		t.Error("expired challenge was accepted")
	}
	for range maxChallenges + 5 {
		c.put(&webauthn.SessionData{}, "")
	}
	if len(c.items) > maxChallenges {
		t.Errorf("%d challenges", len(c.items))
	}
}
