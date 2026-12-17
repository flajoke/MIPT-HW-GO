package cache

import (
	"context"
	"net"
	"testing"
	"time"
)

func TestUnresponsiveRedisIsBounded(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	accepted := make(chan net.Conn, 1)
	go func() {
		conn, err := listener.Accept()
		if err == nil {
			accepted <- conn
		}
	}()
	c := New(listener.Addr().String(), "", 0, 30*time.Millisecond)
	defer c.Client.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := c.Get(ctx, "test"); err == nil {
		t.Fatal("unresponsive Redis returned a value")
	}
	if elapsed := time.Since(start); elapsed > 300*time.Millisecond {
		t.Fatal("Redis exceeded cache deadline", elapsed)
	}
	select {
	case conn := <-accepted:
		conn.Close()
	case <-time.After(time.Second):
		t.Fatal("client did not connect")
	}
}

func TestClientCreationDoesNotRequireRedis(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := listener.Addr().String()
	listener.Close()
	c := New(addr, "", 0, 30*time.Millisecond)
	defer c.Client.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	if _, err := c.Get(ctx, "test"); err == nil {
		t.Fatal("expected connection failure")
	}
}
