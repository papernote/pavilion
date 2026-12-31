package auth

import (
	"fmt"
	"math"
	"net/netip"
	"sync"
	"time"
)

const (
	maxLimiterEntries = 50000
	evictionSample    = 16
)

// Rule allows Free attempts, then doubles the delay from Base up to Max; Leak forgives one attempt.
type Rule struct {
	Free float64
	Base time.Duration
	Max  time.Duration
	Leak time.Duration
}

type LimitError struct{ RetryAfter time.Duration }

func (e *LimitError) Error() string { return fmt.Sprintf("rate limited for %s", e.RetryAfter) }

type charge struct {
	key  string
	rule Rule
}

type entry struct {
	rule    Rule
	level   float64
	updated time.Time
	blocked time.Time
}

func (e *entry) current(now time.Time) float64 {
	return max(0, e.level-float64(now.Sub(e.updated))/float64(e.rule.Leak))
}

type Limiter struct {
	mu      sync.Mutex
	entries map[string]*entry
	size    int
	now     func() time.Time
}

func NewLimiter() *Limiter {
	return &Limiter{entries: map[string]*entry{}, size: maxLimiterEntries, now: time.Now}
}

func (l *Limiter) Allow(key string, rule Rule) error {
	return l.attempt(charge{key, rule})
}

// attempt charges every key before the work starts, so parallel guesses cannot slip through.
func (l *Limiter) attempt(charges ...charge) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	var wait time.Duration
	for _, c := range charges {
		if e := l.entries[c.key]; e != nil {
			wait = max(wait, e.blocked.Sub(now))
		}
	}
	if wait > 0 {
		return &LimitError{wait}
	}
	for _, c := range charges {
		e := l.entries[c.key]
		if e == nil {
			if len(l.entries) >= l.size {
				l.evict(now)
			}
			e = &entry{rule: c.rule, updated: now}
			l.entries[c.key] = e
		}
		e.level = min(e.current(now)+1, c.rule.Free+20)
		e.updated = now
		// Rounding up keeps the leak between two quick attempts from granting another free one.
		if over := math.Ceil(e.level) - c.rule.Free; over >= 0 {
			delay := float64(c.rule.Base) * math.Exp2(over)
			e.blocked = now.Add(time.Duration(min(delay, float64(c.rule.Max))))
		}
	}
	return nil
}

func (l *Limiter) evict(now time.Time) {
	var victim string
	lowest, seen := math.Inf(1), 0
	for key, e := range l.entries {
		if level := e.current(now); level < lowest {
			victim, lowest = key, level
		}
		if seen++; seen == evictionSample {
			break
		}
	}
	delete(l.entries, victim)
}

// refund takes back one attempt that turned out to be legitimate.
func (l *Limiter) refund(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if e := l.entries[key]; e != nil {
		e.level = max(0, e.level-1)
		if math.Ceil(e.level) < e.rule.Free {
			e.blocked = time.Time{}
		}
	}
}

func (l *Limiter) reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.entries, key)
}

// network groups IPv6 clients by /64, because one client usually controls the whole prefix.
func network(ip string) string {
	addr, err := netip.ParseAddr(ip)
	if err != nil || addr.Is4() {
		return ip
	}
	prefix, err := addr.Prefix(64)
	if err != nil {
		return ip
	}
	return prefix.String()
}

type class struct {
	name             string
	ip, user, device Rule
}

var (
	ownRule = Rule{Free: 10, Base: time.Second, Max: time.Minute, Leak: 30 * time.Second}

	loginClass = class{
		name:   "login",
		ip:     Rule{Free: 30, Base: time.Second, Max: time.Minute, Leak: 20 * time.Second},
		user:   Rule{Free: 5, Base: time.Second, Max: 30 * time.Second, Leak: time.Minute},
		device: ownRule,
	}
	recoveryClass = class{name: "recovery", ip: loginClass.ip, user: loginClass.user, device: ownRule}
	preloginClass = class{
		name:   "prelogin",
		ip:     Rule{Free: 60, Base: time.Second, Max: 10 * time.Second, Leak: 2 * time.Second},
		user:   Rule{Free: 20, Base: time.Second, Max: 10 * time.Second, Leak: 5 * time.Second},
		device: Rule{Free: 60, Base: time.Second, Max: 10 * time.Second, Leak: 2 * time.Second},
	}
	registerRule = Rule{Free: 20, Base: time.Second, Max: time.Minute, Leak: 30 * time.Second}
	passkeyRule  = Rule{Free: 30, Base: time.Second, Max: time.Minute, Leak: 5 * time.Second}
	finishRule   = Rule{Free: 20, Base: time.Second, Max: time.Minute, Leak: 20 * time.Second}
	// totpRule is strict, because a code has only a million values.
	totpRule = Rule{Free: 5, Base: 30 * time.Second, Max: 15 * time.Minute, Leak: 10 * time.Minute}

	// LookupRule limits how fast a signed-in user can probe usernames.
	LookupRule = Rule{Free: 20, Base: time.Second, Max: time.Minute, Leak: 3 * time.Second}
	// CreationRule limits how fast a user can add devices, tokens or invites.
	CreationRule = Rule{Free: 30, Base: time.Second, Max: time.Minute, Leak: time.Minute}
	// SharingRule is wider, because sharing many files at once is normal.
	SharingRule = Rule{Free: 200, Base: time.Second, Max: 30 * time.Second, Leak: 5 * time.Second}
	// RotationRule limits how often a user can make the server rewrite all node keys.
	RotationRule = Rule{Free: 20, Base: time.Second, Max: 5 * time.Minute, Leak: 3 * time.Minute}
)

// begin charges an attempt; a trusted device has its own counter, so attackers cannot lock its owner out.
func (s *Service) begin(c class, username, ip, trustedDevice string) (succeeded func(), err error) {
	if trustedDevice != "" {
		return s.beginOwn(c.name+"|device|"+trustedDevice, c.device)
	}
	byIP := c.name + "|ip|" + network(ip)
	byUser := c.name + "|user|" + username[:min(len(username), 64)]
	if err := s.limits.attempt(charge{byIP, c.ip}, charge{byUser, c.user}); err != nil {
		return nil, err
	}
	return func() { s.limits.refund(byIP); s.limits.reset(byUser) }, nil
}

var (
	linkAddressRule = loginClass.ip
	linkOwnRule     = Rule{Free: 5, Base: time.Second, Max: time.Minute, Leak: time.Minute}
	linkRule        = Rule{Free: 50, Base: time.Second, Max: 10 * time.Second, Leak: 10 * time.Second}
)

// BeginLink charges a guess of the password of a public link.
func (l *Limiter) BeginLink(share, ip string) (succeeded func(), err error) {
	address := "ip|" + network(ip)
	own, all := share+"|"+address, "link|"+share
	charges := []charge{{address, linkAddressRule}, {own, linkOwnRule}}
	// Only addresses that failed before wait for others, so an attacker cannot lock new visitors out.
	if l.failed(own) {
		charges = append(charges, charge{all, linkRule})
	}
	if err := l.attempt(charges...); err != nil {
		return nil, err
	}
	return func() {
		l.refund(address)
		l.reset(own)
		if len(charges) == 3 {
			l.refund(all)
		}
	}, nil
}

func (l *Limiter) failed(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	e := l.entries[key]
	return e != nil && e.current(l.now()) > 0
}

func (s *Service) beginOwn(key string, rule Rule) (succeeded func(), err error) {
	if err := s.limits.Allow(key, rule); err != nil {
		return nil, err
	}
	return func() { s.limits.reset(key) }, nil
}
