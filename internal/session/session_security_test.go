package session

import (
	"bytes"
	"context"
	"errors"
	"net"
	"testing"
	"time"
)

func TestSessionReadTimeoutDisconnectsSilentSlowlorisClient(t *testing.T) {
	client, _, events, commands, done := startTestSessionWithOpts(t, WithReadTimeout(80*time.Millisecond))
	defer client.Close()

	// Client never writes anything: readLoop deadline must fire and close session.
	select {
	case ev := <-events:
		if ev.Kind != EventClosed && ev.Kind != EventError {
			t.Fatalf("unexpected event = %#v, want closed or error", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for Slowloris read timeout disconnect")
	}

	close(commands)
	select {
	case err := <-done:
		var ne net.Error
		if !errors.As(err, &ne) || !ne.Timeout() {
			t.Fatalf("Run() err = %v, want net timeout error", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for Run() to return")
	}
}

func TestSessionEchoModeEmitsTelnetIACNegotiation(t *testing.T) {
	client, _, _, commands, done := startTestSession(t)
	defer client.Close()

	readCh := make(chan []byte, 4)
	go func() {
		buf := make([]byte, 256)
		for {
			n, err := client.Read(buf)
			if n > 0 {
				cp := append([]byte(nil), buf[:n]...)
				readCh <- cp
			}
			if err != nil {
				return
			}
		}
	}()

	commands <- Command{Write: "암호: ", Echo: EchoOff}
	gotOff := <-readCh
	if !bytes.HasSuffix(gotOff, telnetIACWillEcho) {
		t.Fatalf("EchoOff wire bytes = %x, want suffix %x", gotOff, telnetIACWillEcho)
	}

	commands <- Command{Write: "완료\n", Echo: EchoOn}
	gotOn := <-readCh
	if !bytes.HasPrefix(gotOn, telnetIACWontEcho) {
		t.Fatalf("EchoOn wire bytes = %x, want prefix %x", gotOn, telnetIACWontEcho)
	}

	close(commands)
	waitDone(t, done)
}

func TestSessionForceCloseTerminatesRunningSession(t *testing.T) {
	client, server := net.Pipe()
	defer client.Close()
	events := make(chan Event, 8)
	commands := make(chan Command, 8)
	sess, err := New("s-close", server, events, commands)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- sess.Run(context.Background()) }()

	// Calling Close() from another goroutine (e.g. game loop under backpressure)
	// must tear down the session promptly.
	sess.Close()

	select {
	case ev := <-events:
		if ev.Kind != EventClosed {
			t.Fatalf("event = %#v, want EventClosed", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for EventClosed after Close()")
	}

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run() err = %v, want nil", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Run() did not exit after Close()")
	}
}

func TestSessionSetReadTimeoutUpdatesDeadline(t *testing.T) {
	client, server := net.Pipe()
	defer client.Close()
	events := make(chan Event, 8)
	commands := make(chan Command, 8)
	sess, err := New("s-timeout", server, events, commands, WithReadTimeout(5*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- sess.Run(context.Background()) }()

	// Shorten timeout dynamically after startup.
	sess.SetReadTimeout(60 * time.Millisecond)

	select {
	case ev := <-events:
		if ev.Kind != EventClosed && ev.Kind != EventError {
			t.Fatalf("unexpected event = %#v", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("SetReadTimeout did not shorten active read deadline")
	}

	close(commands)
	select {
	case err := <-done:
		var ne net.Error
		if !errors.As(err, &ne) || !ne.Timeout() {
			t.Fatalf("Run() err = %v, want net timeout error", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for Run() to return")
	}
}
