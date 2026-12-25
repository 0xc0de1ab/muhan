package main

import (
	"bytes"
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"golang.org/x/net/websocket"
)

func TestExtractWSClientIPTrustsConfiguredDockerProxyCIDRs(t *testing.T) {
	trusted := parseTrustedProxyCIDRs("172.16.0.0/12,10.0.0.0/8")

	// Request arriving from Docker Nginx container IP should honor X-Forwarded-For (#14).
	reqDocker := &http.Request{
		RemoteAddr: "172.18.0.3:54321",
		Header: http.Header{
			"X-Forwarded-For": []string{"198.51.100.44, 172.18.0.2"},
		},
	}
	if got := extractWSClientIPWithTrusted(reqDocker, trusted); got != "198.51.100.44" {
		t.Fatalf("extractWSClientIPWithTrusted(docker) = %q, want 198.51.100.44", got)
	}

	// Untrusted public peer cannot spoof X-Forwarded-For.
	reqPublic := &http.Request{
		RemoteAddr: "203.0.113.9:54321",
		Header: http.Header{
			"X-Forwarded-For": []string{"1.2.3.4"},
			"X-Real-Ip":       []string{"5.6.7.8"},
		},
	}
	if got := extractWSClientIPWithTrusted(reqPublic, trusted); got != "203.0.113.9" {
		t.Fatalf("extractWSClientIPWithTrusted(public) = %q, want 203.0.113.9", got)
	}
}

func TestTelnetIACFilterStripsEchoNegotiationAcrossChunks(t *testing.T) {
	var f telnetIACFilter
	// Split IAC WILL ECHO (ff fb 01) across two reads, followed by normal UTF-8 and IAC WONT ECHO (ff fc 01).
	chunk1 := append([]byte("암호: "), 0xff, 0xfb)
	chunk2 := append([]byte{0x01}, append([]byte("완료\n"), 0xff, 0xfc, 0x01)...)

	var out bytes.Buffer
	out.Write(f.filter(chunk1))
	out.Write(f.filter(chunk2))

	if got := out.String(); got != "암호: 완료\n" {
		t.Fatalf("filtered output = %q, want %q", got, "암호: 완료\n")
	}
}

func TestWSProxyEnforcesMaxConcurrentConnections(t *testing.T) {
	// Dummy TCP backend that holds accepted connections open until closed.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				buf := make([]byte, 64)
				for {
					if _, err := conn.Read(buf); err != nil {
						return
					}
				}
			}(c)
		}
	}()

	ts := httptest.NewServer(newWebSocketProxyHandler("127.0.0.1:0", ln.Addr().String(), 1))
	defer ts.Close()

	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws"
	ws1, err := websocket.Dial(wsURL, "", "http://localhost")
	if err != nil {
		t.Fatalf("first WS dial failed: %v", err)
	}
	defer ws1.Close()

	// Second concurrent connection must be rejected with HTTP 503 (#27).
	req, err := http.NewRequest(http.MethodGet, ts.URL+"/ws", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("second WS status = %d, want 503 Service Unavailable", resp.StatusCode)
	}
}

func TestServeGracefulSignalShutdownReturnsNil(t *testing.T) {
	inputs := serverTestRuntimeInputs(t)
	defer inputs.world.Close()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	var flushed atomic.Int32
	errCh := make(chan error, 1)
	go func() {
		errCh <- serve(context.Background(), ln, inputs, "", true, false, func(string) {
			flushed.Add(1)
		})
	}()

	// Waiting for the login prompt proves serve() has already registered
	// signal.Notify, accepted our connection, and started the session —
	// eliminating any race where SIGTERM kills the test process before Notify.
	conn, err := net.DialTimeout("tcp", ln.Addr().String(), 2*time.Second)
	if err != nil {
		t.Fatalf("dial serve listener: %v", err)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	buf := make([]byte, 128)
	n, err := conn.Read(buf)
	if err != nil || n == 0 {
		t.Fatalf("read initial prompt before SIGTERM: n=%d err=%v", n, err)
	}

	if err := syscall.Kill(os.Getpid(), syscall.SIGTERM); err != nil {
		t.Fatalf("send SIGTERM: %v", err)
	}

	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("serve() on SIGTERM returned %v, want nil (exit 0)", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for serve() graceful SIGTERM shutdown")
	}
	if flushed.Load() != 1 {
		t.Fatalf("flushAll count = %d, want 1", flushed.Load())
	}
}
