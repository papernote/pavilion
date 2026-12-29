package api

import (
	"net/netip"
	"sync"
	"time"
)

const externalLimiterKeys = 10_000

// externalLimiter is a token bucket per key that holds a bounded number of keys.
type externalLimiter struct {
	mu      sync.Mutex
	rate    float64 // tokens per second
	burst   float64
	maxKeys int
	buckets map[string]externalBucket
}

type externalBucket struct {
	tokens float64
	at     time.Time
}

func newExternalLimiter(rate, burst float64) *externalLimiter {
	return &externalLimiter{rate: rate, burst: burst, maxKeys: externalLimiterKeys, buckets: map[string]externalBucket{}}
}

// allow takes one token, or returns how long to wait for the next one.
func (l *externalLimiter) allow(key string) (wait time.Duration, ok bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	b, known := l.buckets[key]
	if !known {
		if len(l.buckets) >= l.maxKeys {
			l.evict(now)
		}
		b = externalBucket{tokens: l.burst, at: now}
	}
	b.tokens = l.level(b, now)
	b.at = now
	if ok = b.tokens >= 1; ok {
		b.tokens--
	} else {
		wait = time.Duration((1 - b.tokens) / l.rate * float64(time.Second))
	}
	l.buckets[key] = b
	return wait, ok
}

func (l *externalLimiter) level(b externalBucket, now time.Time) float64 {
	return min(l.burst, b.tokens+max(0, now.Sub(b.at).Seconds())*l.rate)
}

// evict drops refilled buckets, or the fullest of a small sample when every key is active.
func (l *externalLimiter) evict(now time.Time) {
	const sample = 64
	victim, fullest, seen := "", -1.0, 0
	for key, b := range l.buckets {
		level := l.level(b, now)
		if level >= l.burst {
			delete(l.buckets, key)
		} else if level > fullest {
			victim, fullest = key, level
		}
		if seen++; seen >= sample {
			break
		}
	}
	if len(l.buckets) >= l.maxKeys {
		delete(l.buckets, victim)
	}
}

// externalIPKey groups IPv6 addresses by /64, because one client usually controls a whole prefix.
func externalIPKey(ip string) string {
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
