package main

import (
	"net"
	"testing"
)

func TestConnectionLimits(t *testing.T) {
	l := limitConns(nil, 3, 2)
	enter := func(ip string) bool { return l.enter(clientNetwork(&net.TCPAddr{IP: net.ParseIP(ip), Port: 1})) }
	if !enter("2001:db8::1") || !enter("2001:db8::2") || enter("2001:db8::3") {
		t.Error("one IPv6 network is not limited to two connections")
	}
	if !enter("192.168.0.1") || enter("198.51.100.1") {
		t.Error("the total is not limited to three connections")
	}
	l.leave(clientNetwork(&net.TCPAddr{IP: net.ParseIP("2001:db8::1")}))
	if !enter("2001:db8::3") || l.open != 3 {
		t.Error("a closed connection still counts")
	}
	private := limitConns(nil, 10, 1)
	for range 3 {
		if !private.enter(clientNetwork(&net.TCPAddr{IP: net.ParseIP("172.30.0.200")})) {
			t.Error("a proxy is limited like one client")
		}
	}
}
