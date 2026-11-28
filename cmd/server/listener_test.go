package main

import (
	"errors"
	"net"
	"testing"
	"time"
)

func TestConnectionLimit(t *testing.T) {
	base, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	l := limitListener(base, 1)
	defer l.Close()
	client, err := net.Dial("tcp", l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	first, err := l.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	secondClient, err := net.Dial("tcp", l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer secondClient.Close()
	got := make(chan net.Conn, 1)
	go func() { c, _ := l.Accept(); got <- c }()
	select {
	case c := <-got:
		if c != nil {
			c.Close()
		}
		t.Fatal("limit exceeded")
	case <-time.After(50 * time.Millisecond):
	}
	first.Close()
	first.Close()
	var second net.Conn
	select {
	case second = <-got:
		if second == nil {
			t.Fatal("accept failed")
		}
	case <-time.After(time.Second):
		t.Fatal("slot not released")
	}
	defer second.Close()
	done := make(chan error, 1)
	go func() { _, err := l.Accept(); done <- err }()
	l.Close()
	select {
	case err := <-done:
		if !errors.Is(err, net.ErrClosed) {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("shutdown blocked")
	}
}
