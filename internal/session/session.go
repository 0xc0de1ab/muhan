package session

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/0xc0de1ab/muhan/internal/protocol"
)

const (
	DefaultReadBufferSize     = 128
	MaxInputLineBytes         = 4096
	DefaultWriteTimeout       = 5 * time.Second
	DefaultPreAuthReadTimeout = 60 * time.Second
	DefaultAuthReadTimeout    = 10 * time.Minute
)

var (
	telnetIACWillEcho = []byte{0xff, 0xfb, 0x01} // client suppresses local echo (#24)
	telnetIACWontEcho = []byte{0xff, 0xfc, 0x01} // client resumes local echo (#24)
)

type Option func(*Session)

func WithReadBufferSize(size int) Option {
	return func(s *Session) {
		s.readBufferSize = size
	}
}

func WithWriteTimeout(d time.Duration) Option {
	return func(s *Session) {
		s.writeTimeout = d
	}
}

// WithReadTimeout sets the per-read idle deadline on conn.Read (#21 Slowloris).
// Pass 0 to disable read deadlines (default for unit tests using net.Pipe).
func WithReadTimeout(d time.Duration) Option {
	return func(s *Session) {
		if d < 0 {
			d = 0
		}
		s.readTimeoutNanos.Store(int64(d))
	}
}

// WithRateLimiter configures a per-session rate limiter. Pass nil to disable.
func WithRateLimiter(rl *rateLimiter) Option {
	return func(s *Session) {
		s.limiter = rl
	}
}

type Session struct {
	id       ID
	conn     net.Conn
	state    *protocol.SessionState
	events   chan<- Event
	commands <-chan Command

	readBufferSize   int
	writeTimeout     time.Duration
	readTimeoutNanos atomic.Int64
	limiter          *rateLimiter

	mu           sync.Mutex
	writeMu      sync.Mutex
	closeOnce    sync.Once
	closedEvent  sync.Once
	closed       atomic.Bool
	lastThrottle time.Time
	atPrompt     bool
	lastPrompt   string
}

func New(id ID, conn net.Conn, events chan<- Event, commands <-chan Command, opts ...Option) (*Session, error) {
	if id == "" {
		return nil, errors.New("session id is required")
	}
	if conn == nil {
		return nil, errors.New("connection is required")
	}
	if events == nil {
		return nil, errors.New("events channel is required")
	}
	if commands == nil {
		return nil, errors.New("commands channel is required")
	}

	s := &Session{
		id:             id,
		conn:           conn,
		state:          protocol.NewSessionState(),
		events:         events,
		commands:       commands,
		readBufferSize: DefaultReadBufferSize,
		writeTimeout:   DefaultWriteTimeout,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	if s.readBufferSize <= 0 {
		s.readBufferSize = DefaultReadBufferSize
	}
	if s.limiter == nil {
		s.limiter = newRateLimiter(DefaultBurstRate, DefaultSustainRate, DefaultRateWindow)
	}
	return s, nil
}

func (s *Session) ID() ID {
	if s == nil {
		return ""
	}
	return s.id
}

// SetReadTimeout updates the per-read deadline dynamically (e.g. raising it
// from DefaultPreAuthReadTimeout to DefaultAuthReadTimeout once authenticated).
func (s *Session) SetReadTimeout(d time.Duration) {
	if s == nil {
		return
	}
	if d < 0 {
		d = 0
	}
	s.readTimeoutNanos.Store(int64(d))
	if !s.closed.Load() {
		if d > 0 {
			_ = s.conn.SetReadDeadline(time.Now().Add(d))
		} else {
			_ = s.conn.SetReadDeadline(time.Time{})
		}
	}
}

// Close immediately tears down the underlying connection and session state.
// Safe to call concurrently from the game loop when a stalled session must be
// closed under backpressure (#13).
func (s *Session) Close() {
	if s == nil {
		return
	}
	s.closeState()
	s.closeConn()
}

func (s *Session) Run(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	readerDone := make(chan error, 1)
	writerDone := make(chan error, 1)
	go func() {
		readerDone <- s.readLoop(ctx)
	}()
	go func() {
		writerDone <- s.writeLoop(ctx)
	}()

	var err error
	readerClosed := false
	writerClosed := false
	select {
	case err = <-readerDone:
		readerClosed = true
	case err = <-writerDone:
		writerClosed = true
	case <-ctx.Done():
		err = ctx.Err()
	}

	cancel()
	s.closeConn()

	if !readerClosed {
		readerErr := <-readerDone
		if err == nil {
			err = readerErr
		}
	}
	if !writerClosed {
		writerErr := <-writerDone
		if err == nil {
			err = writerErr
		}
	}
	if isExpectedClose(err) {
		return nil
	}
	if errors.Is(err, context.Canceled) {
		return nil
	}
	return err
}

func (s *Session) readLoop(ctx context.Context) error {
	buf := make([]byte, s.readBufferSize)
	for {
		if d := time.Duration(s.readTimeoutNanos.Load()); d > 0 {
			_ = s.conn.SetReadDeadline(time.Now().Add(d))
		}
		n, err := s.conn.Read(buf)
		if n > 0 {
			lines := s.feedInput(buf[:n])
			for _, line := range lines {
				line = truncateUTF8(line, MaxInputLineBytes)
				s.mu.Lock()
				s.atPrompt = false
				s.mu.Unlock()
				// Per-session rate limiter: reject commands exceeding burst/sustained limits.
				now := nowFunc()
				if s.limiter != nil && !s.limiter.allow(now) {
					if s.lastThrottle.IsZero() || now.Sub(s.lastThrottle) >= s.limiter.window {
						s.lastThrottle = now
						_ = s.writeConn([]byte(ThrottleMessage))
					}
					continue
				}
				if !s.emit(ctx, Event{SessionID: s.id, Kind: EventLine, Line: line}) {
					return ctx.Err()
				}
			}
		}
		if err != nil {
			return s.handleIOError(ctx, err)
		}
	}
}

func (s *Session) writeLoop(ctx context.Context) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case cmd, ok := <-s.commands:
			if !ok {
				s.closeState()
				s.closeConn()
				s.emitClosed(ctx)
				return nil
			}
			if err := s.applyCommand(ctx, cmd); err != nil {
				return err
			}
			if cmd.Close {
				return nil
			}
		}
	}
}

func (s *Session) applyCommand(ctx context.Context, cmd Command) error {
	var out []byte
	s.mu.Lock()
	if cmd.SetCallback != nil {
		s.state.SetCallback(cmd.SetCallback.Name, cmd.SetCallback.Param)
	}
	if cmd.Prompt != "" {
		if cmd.Write != "" {
			s.state.AppendOutput(cmd.Write)
			if needsPromptNewline(cmd.Write, cmd.Prompt) {
				s.state.AppendOutput("\n")
			}
		}
		s.state.AppendOutput(cmd.Prompt)
		s.atPrompt = true
		s.lastPrompt = cmd.Prompt
	} else if cmd.Write != "" {
		if s.atPrompt {
			if !startsWithNewline(cmd.Write) {
				s.state.AppendOutput("\n")
			}
			s.state.AppendOutput(cmd.Write)
			if !endsWithVisibleNewline(cmd.Write) {
				s.state.AppendOutput("\n")
			}
			if s.lastPrompt != "" {
				s.state.AppendOutput(s.lastPrompt)
			}
		} else {
			s.state.AppendOutput(cmd.Write)
		}
	}
	out = s.state.DrainAllOutput()
	if cmd.Close {
		s.state.Close()
	}
	s.mu.Unlock()

	if cmd.Echo == EchoOn {
		out = append(append([]byte(nil), telnetIACWontEcho...), out...)
	} else if cmd.Echo == EchoOff {
		out = append(out, telnetIACWillEcho...)
	}

	if len(out) > 0 {
		if err := s.writeConn(out); err != nil {
			return s.handleIOError(ctx, err)
		}
	}
	if cmd.Close {
		s.closeConn()
		s.emitClosed(ctx)
		return nil
	}
	return nil
}

func startsWithNewline(s string) bool {
	return strings.HasPrefix(s, "\n") || strings.HasPrefix(s, "\r")
}

func needsPromptNewline(write, prompt string) bool {
	if write == "" || prompt == "" {
		return false
	}
	if strings.HasPrefix(prompt, "\n") || strings.HasPrefix(prompt, "\r") {
		return false
	}
	return !endsWithVisibleNewline(write)
}

func endsWithVisibleNewline(s string) bool {
	var last byte
	hasVisible := false
	for i := 0; i < len(s); {
		if s[i] == '\x1b' && i+1 < len(s) && s[i+1] == '[' {
			j := i + 2
			for j < len(s) && !(s[j] >= '@' && s[j] <= '~') {
				j++
			}
			if j < len(s) {
				i = j + 1
				continue
			}
		}
		last = s[i]
		hasVisible = true
		i++
	}
	return hasVisible && (last == '\n' || last == '\r')
}

func (s *Session) writeConn(data []byte) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if s.closed.Load() {
		return net.ErrClosed
	}
	if s.writeTimeout > 0 {
		_ = s.conn.SetWriteDeadline(time.Now().Add(s.writeTimeout))
		defer func() {
			_ = s.conn.SetWriteDeadline(time.Time{})
		}()
	}
	return writeAll(s.conn, data)
}

func (s *Session) feedInput(data []byte) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	lines := s.state.FeedInput(data)
	for range lines {
		_, _ = s.state.NextLine()
	}
	return lines
}

func (s *Session) closeState() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state.Close()
}

func (s *Session) closeConn() {
	if s == nil {
		return
	}
	s.closeOnce.Do(func() {
		s.closed.Store(true)
		_ = s.conn.Close()
	})
}

func (s *Session) handleIOError(ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	if isExpectedClose(err) || s.closed.Load() {
		s.closeState()
		s.emitClosed(ctx)
		return nil
	}
	s.closeState()
	s.emit(ctx, Event{SessionID: s.id, Kind: EventError, Err: err})
	s.emitClosed(ctx)
	return err
}

func (s *Session) emitClosed(ctx context.Context) {
	s.closedEvent.Do(func() {
		s.emit(ctx, Event{SessionID: s.id, Kind: EventClosed})
	})
}

func (s *Session) emit(ctx context.Context, event Event) bool {
	select {
	case s.events <- event:
		return true
	case <-ctx.Done():
		return false
	}
}

func writeAll(w io.Writer, data []byte) error {
	for len(data) > 0 {
		n, err := w.Write(data)
		if err != nil {
			return err
		}
		if n <= 0 {
			return io.ErrShortWrite
		}
		data = data[n:]
	}
	return nil
}

func isExpectedClose(err error) bool {
	return err == nil ||
		errors.Is(err, io.EOF) ||
		errors.Is(err, net.ErrClosed) ||
		errors.Is(err, context.Canceled) ||
		err.Error() == "io: read/write on closed pipe"
}

func (e Event) Error() string {
	if e.Err == nil {
		return fmt.Sprintf("%s session %s", e.Kind, e.SessionID)
	}
	return fmt.Sprintf("%s session %s: %v", e.Kind, e.SessionID, e.Err)
}

// truncateUTF8 returns s truncated to at most maxBytes bytes, cutting at a
// valid UTF-8 boundary so that no rune is split.
func truncateUTF8(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	// Walk backwards from the cut point to find a valid UTF-8 boundary.
	for maxBytes > 0 && !utf8.RuneStart(s[maxBytes]) {
		maxBytes--
	}
	return s[:maxBytes]
}
