package session

import (
	"context"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"
)

func TestSessionEmitsUTF8Lines(t *testing.T) {
	client, server, events, commands, done := startTestSession(t)

	if _, err := client.Write([]byte("고블린 때려\n")); err != nil {
		t.Fatal(err)
	}

	event := recvEvent(t, events)
	if event.Kind != EventLine || event.Line != "고블린 때려" {
		t.Fatalf("event = %#v, want line 고블린 때려", event)
	}

	close(commands)
	waitDone(t, done)
	_ = client.Close()
	_ = server.Close()
}

func TestSessionWritesCRLFOutput(t *testing.T) {
	client, _, _, commands, done := startTestSession(t)

	commands <- Command{Write: "안녕\n"}
	buf := make([]byte, 16)
	_ = client.SetReadDeadline(time.Now().Add(time.Second))
	n, err := client.Read(buf)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(buf[:n]); got != "안녕\r\n" {
		t.Fatalf("read = %q, want CRLF output", got)
	}

	close(commands)
	waitDone(t, done)
	_ = client.Close()
}

func TestSessionStripsTelnetBeforeLineEvent(t *testing.T) {
	client, _, events, commands, done := startTestSession(t)

	if _, err := client.Write([]byte{0xff, 0xfd, 0x01, 0xeb, 0xb4, 0x90, '\n'}); err != nil {
		t.Fatal(err)
	}

	event := recvEvent(t, events)
	if event.Kind != EventLine || event.Line != "봐" {
		t.Fatalf("event = %#v, want line 봐", event)
	}

	close(commands)
	waitDone(t, done)
	_ = client.Close()
}

func TestSessionCloseCommandEmitsClosed(t *testing.T) {
	client, _, events, commands, done := startTestSession(t)

	commands <- Command{Write: "잘 가\n", Close: true}
	buf := make([]byte, 32)
	_ = client.SetReadDeadline(time.Now().Add(time.Second))
	n, err := client.Read(buf)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(buf[:n]); got != "잘 가\r\n" {
		t.Fatalf("read = %q, want close output", got)
	}

	event := recvEvent(t, events)
	if event.Kind != EventClosed {
		t.Fatalf("event = %#v, want closed", event)
	}
	waitDone(t, done)
	_ = client.Close()
}

func startTestSession(t *testing.T) (net.Conn, net.Conn, chan Event, chan Command, chan error) {
	return startTestSessionWithOpts(t)
}

func startTestSessionWithOpts(t *testing.T, opts ...Option) (net.Conn, net.Conn, chan Event, chan Command, chan error) {
	t.Helper()

	client, server := net.Pipe()
	events := make(chan Event, 128)
	commands := make(chan Command, 128)
	s, err := New("s1", server, events, commands, opts...)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- s.Run(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		_ = client.Close()
		_ = server.Close()
	})
	return client, server, events, commands, done
}

func recvEvent(t *testing.T, events <-chan Event) Event {
	t.Helper()
	select {
	case event := <-events:
		return event
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for event")
		return Event{}
	}
}

func waitDone(t *testing.T, done <-chan error) {
	t.Helper()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run() error = %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for session shutdown")
	}
}

func TestSessionTruncatesLongLine(t *testing.T) {
	client, _, events, commands, done := startTestSession(t)

	// Build a line that exceeds MaxInputLineBytes (4096).
	// Each Korean syllable "가" is 3 UTF-8 bytes. 1400 syllables = 4200 bytes.
	longLine := strings.Repeat("가", 1400) + "\n"
	if _, err := client.Write([]byte(longLine)); err != nil {
		t.Fatal(err)
	}

	event := recvEvent(t, events)
	if event.Kind != EventLine {
		t.Fatalf("event kind = %q, want line", event.Kind)
	}
	if len(event.Line) > MaxInputLineBytes {
		t.Fatalf("line length = %d, want <= %d", len(event.Line), MaxInputLineBytes)
	}
	if !utf8.ValidString(event.Line) {
		t.Fatal("truncated line is not valid UTF-8")
	}

	close(commands)
	waitDone(t, done)
	_ = client.Close()
}

func TestSessionRateLimiterThrottles(t *testing.T) {
	// Use a tight limiter: burst=2, sustain=5, window=1s.
	rl := newRateLimiter(2, 5, time.Second)
	client, _, events, commands, done := startTestSessionWithOpts(t, WithRateLimiter(rl))
	output := drainClientOutput(client)

	// Send 5 commands rapidly. Exactly burst (2) must produce line events;
	// excess commands are dropped and emit a deduplicated throttle notice (#30).
	const sent = 5
	for i := 0; i < sent; i++ {
		if _, err := client.Write([]byte("봐\n")); err != nil {
			t.Fatal(err)
		}
	}

	received, throttled := awaitRateLimitOutcome(events, output, 2, 1)
	if received != 2 {
		t.Fatalf("received %d line events, want exactly %d (burst)", received, 2)
	}
	if throttled < 1 {
		t.Fatalf("client received %d throttle messages, want at least 1", throttled)
	}

	close(commands)
	waitDone(t, done)
	_ = client.Close()
}

func TestSessionDefaultRateLimiterWiring(t *testing.T) {
	// Production wiring constructs sessions with no rate-limiter option, so
	// New must install the default limiter and enforce its effective window cap
	// min(DefaultBurstRate, DefaultSustainRate) end to end (#30).
	client, _, events, commands, done := startTestSession(t)
	output := drainClientOutput(client)

	wantAllowed := min(DefaultBurstRate, DefaultSustainRate)
	const extra = 5
	sent := wantAllowed + extra
	for i := 0; i < sent; i++ {
		if _, err := client.Write([]byte("봐\n")); err != nil {
			t.Fatal(err)
		}
	}

	received, throttled := awaitRateLimitOutcome(events, output, wantAllowed, 1)
	if received != wantAllowed {
		t.Fatalf("received %d line events, want exactly %d", received, wantAllowed)
	}
	if throttled < 1 {
		t.Fatalf("client received %d throttle messages, want at least 1", throttled)
	}

	close(commands)
	waitDone(t, done)
	_ = client.Close()
}

func drainClientOutput(client net.Conn) func() string {
	var mu sync.Mutex
	var buf strings.Builder
	go func() {
		tmp := make([]byte, 256)
		for {
			n, err := client.Read(tmp)
			if n > 0 {
				mu.Lock()
				buf.Write(tmp[:n])
				mu.Unlock()
			}
			if err != nil {
				return
			}
		}
	}()
	return func() string {
		mu.Lock()
		defer mu.Unlock()
		return buf.String()
	}
}

func awaitRateLimitOutcome(events <-chan Event, output func() string, wantEvents, wantMinThrottles int) (int, int) {
	received := 0
	deadline := time.Now().Add(2 * time.Second)
	settleUntil := time.Time{}
	for time.Now().Before(deadline) {
		select {
		case ev := <-events:
			if ev.Kind == EventLine {
				received++
			}
			continue
		default:
		}
		throttled := strings.Count(output(), ThrottleMessage)
		if received > wantEvents {
			return received, throttled
		}
		if received == wantEvents && throttled >= wantMinThrottles {
			if settleUntil.IsZero() {
				settleUntil = time.Now().Add(80 * time.Millisecond)
			} else if !time.Now().Before(settleUntil) {
				return received, throttled
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	return received, strings.Count(output(), ThrottleMessage)
}

func TestSessionConcurrentThrottleAndCommandWritesNoRace(t *testing.T) {
	rl := newRateLimiter(1, 1, time.Second)
	client, _, events, commands, done := startTestSessionWithOpts(t, WithRateLimiter(rl))

	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		buf := make([]byte, 256)
		for {
			if _, err := client.Read(buf); err != nil {
				return
			}
		}
	}()

	writeErr := make(chan error, 1)
	go func() {
		for i := 0; i < 10; i++ {
			if _, err := client.Write([]byte("봐\n")); err != nil {
				writeErr <- err
				return
			}
		}
		writeErr <- nil
	}()

	for i := 0; i < 10; i++ {
		commands <- Command{Write: "출력\n"}
	}

	if err := <-writeErr; err != nil {
		t.Fatal(err)
	}
	ev := recvEvent(t, events)
	if ev.Kind != EventLine || ev.Line != "봐" {
		t.Fatalf("first event = %#v, want line 봐", ev)
	}

	close(commands)
	waitDone(t, done)
	_ = client.Close()
	<-readDone
}

func TestSessionInsertsNewlineBeforePromptWhenWriteLacksTrailingNewline(t *testing.T) {
	client, _, _, commands, done := startTestSession(t)

	commands <- Command{Write: "용의 울음소리가 들립니다.", Prompt: "> "}
	commands <- Command{Write: "문이 잠겨 있습니다.\n", Prompt: "> "}
	commands <- Command{Write: "\x1b[0;32m안내\x1b[0;37m", Prompt: "> "}
	commands <- Command{Write: "완료\n\x1b[0;37m", Prompt: "> "}

	want := "용의 울음소리가 들립니다.\r\n> 문이 잠겨 있습니다.\r\n> \x1b[0;32m안내\x1b[0;37m\r\n> 완료\r\n\x1b[0;37m> "
	_ = client.SetReadDeadline(time.Now().Add(time.Second))
	var got strings.Builder
	buf := make([]byte, 256)
	for got.Len() < len(want) {
		n, err := client.Read(buf)
		if err != nil {
			t.Fatalf("Read() error = %v (got %q)", err, got.String())
		}
		got.Write(buf[:n])
	}
	if got.String() != want {
		t.Fatalf("output = %q, want %q", got.String(), want)
	}

	close(commands)
	waitDone(t, done)
}

func TestSessionSeparatesAsyncWriteFromPromptAndReemitsPrompt(t *testing.T) {
	client, _, _, commands, done := startTestSession(t)

	commands <- Command{Write: "당신은 광장에 있습니다.\n", Prompt: "> "}
	commands <- Command{Write: "건달이 17냥을 줍습니다."}
	commands <- Command{Write: "\n한별이 안약을 샀습니다."}

	want := "당신은 광장에 있습니다.\r\n> \r\n건달이 17냥을 줍습니다.\r\n> \r\n한별이 안약을 샀습니다.\r\n> "
	_ = client.SetReadDeadline(time.Now().Add(time.Second))
	var got strings.Builder
	buf := make([]byte, 256)
	for got.Len() < len(want) {
		n, err := client.Read(buf)
		if err != nil {
			t.Fatalf("Read() error = %v (got %q)", err, got.String())
		}
		got.Write(buf[:n])
	}
	if got.String() != want {
		t.Fatalf("output = %q, want %q", got.String(), want)
	}

	close(commands)
	waitDone(t, done)
}
