package main

import (
	"net"
	"net/netip"
	"sync"
)

const (
	maxConns       = 2048
	maxClientConns = 64
)

// limitedListener closes connections above the limits at once, because each one holds memory.
type limitedListener struct {
	net.Listener
	total, perClient int

	mu      sync.Mutex
	open    int
	clients map[netip.Prefix]int
}

func limitConns(ln net.Listener, total, perClient int) *limitedListener {
	return &limitedListener{Listener: ln, total: total, perClient: perClient, clients: map[netip.Prefix]int{}}
}

func (l *limitedListener) Accept() (net.Conn, error) {
	for {
		c, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		client := clientNetwork(c.RemoteAddr())
		if l.enter(client) {
			return &limitedConn{Conn: c, leave: sync.OnceFunc(func() { l.leave(client) })}, nil
		}
		c.Close()
	}
}

func (l *limitedListener) enter(client netip.Prefix) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.open >= l.total || client.IsValid() && l.clients[client] >= l.perClient {
		return false
	}
	l.open++
	if client.IsValid() {
		l.clients[client]++
	}
	return true
}

func (l *limitedListener) leave(client netip.Prefix) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.open--
	if l.clients[client]--; l.clients[client] <= 0 {
		delete(l.clients, client)
	}
}

// clientNetwork is invalid for private addresses, because a proxy or Docker may stand for many clients there.
func clientNetwork(a net.Addr) netip.Prefix {
	ap, err := netip.ParseAddrPort(a.String())
	addr := ap.Addr().Unmap().WithZone("")
	if err != nil || addr.IsPrivate() || addr.IsLoopback() || addr.IsLinkLocalUnicast() {
		return netip.Prefix{}
	}
	bits := 64
	if addr.Is4() {
		bits = 32
	}
	return netip.PrefixFrom(addr, bits).Masked()
}

type limitedConn struct {
	net.Conn
	leave func()
}

func (c *limitedConn) Close() error {
	defer c.leave()
	return c.Conn.Close()
}
