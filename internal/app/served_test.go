package app

import (
	"slices"
	"testing"

	"github.com/capikit/capibox/internal/config"
	"github.com/capikit/capibox/internal/netguard"
)

func TestServedPorts(t *testing.T) {
	got := servedPorts(&config.Config{Address: "0.0.0.0", Port: "7171", HTTPAddr: ":80", HTTPSAddr: ":443", TCPPorts: "30000-30999"})
	want := []netguard.Ports{{From: 7171, To: 7171}, {From: 80, To: 80}, {From: 443, To: 443}, {From: 30000, To: 30999}}
	if !slices.Equal(got, want) {
		t.Errorf("got %v", got)
	}
	if got := servedPorts(&config.Config{Address: "127.0.0.1", Port: "7171", HTTPAddr: "[::1]:80"}); len(got) != 0 {
		t.Errorf("ports of loopback are not served to anyone: %v", got)
	}
}
