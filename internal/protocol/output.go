package protocol

import (
	"strings"
	"unicode/utf8"
)

const DefaultOutputLimit = 8192

type OutputBuffer struct {
	limit int
	buf   []byte
}

type OutputOption func(*OutputBuffer)

func WithOutputLimit(limit int) OutputOption {
	return func(b *OutputBuffer) {
		b.limit = limit
	}
}

func NewOutputBuffer(opts ...OutputOption) *OutputBuffer {
	b := &OutputBuffer{limit: DefaultOutputLimit}
	for _, opt := range opts {
		if opt != nil {
			opt(b)
		}
	}
	if b.limit <= 0 {
		b.limit = DefaultOutputLimit
	}
	return b
}

func (b *OutputBuffer) AppendString(s string) int {
	if b == nil || len(s) == 0 {
		return 0
	}

	written := len(s) + strings.Count(s, "\n")
	if b.limit <= 0 {
		return written
	}

	if written >= b.limit {
		start := len(s)
		exp := 0
		for start > 0 && exp < b.limit {
			start--
			if s[start] == '\n' {
				exp += 2
			} else {
				exp++
			}
		}
		expanded := appendExpandedCRLF(make([]byte, 0, exp), s[start:])
		if len(expanded) > b.limit {
			expanded = expanded[len(expanded)-b.limit:]
		}
		expanded = trimLeadingUTF8Continuations(expanded)
		b.buf = append(b.buf[:0], expanded...)
		return written
	}

	b.buf = appendExpandedCRLF(b.buf, s)
	if len(b.buf) > b.limit {
		excess := len(b.buf) - b.limit
		trimmed := trimLeadingUTF8Continuations(b.buf[excess:])
		n := copy(b.buf, trimmed)
		b.buf = b.buf[:n]
	}
	return written
}

func appendExpandedCRLF(dst []byte, s string) []byte {
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			dst = append(dst, '\r', '\n')
		} else {
			dst = append(dst, s[i])
		}
	}
	return dst
}

func trimLeadingUTF8Continuations(p []byte) []byte {
	for skipped := 0; len(p) > 0 && skipped < utf8.UTFMax-1 && !utf8.RuneStart(p[0]); skipped++ {
		p = p[1:]
	}
	return p
}

func (b *OutputBuffer) Len() int {
	if b == nil {
		return 0
	}
	return len(b.buf)
}

func (b *OutputBuffer) Empty() bool {
	return b.Len() == 0
}

func (b *OutputBuffer) HighWater() bool {
	if b == nil {
		return false
	}
	return len(b.buf) > (b.limit*3)/4
}

func (b *OutputBuffer) Drain(n int) []byte {
	if b == nil || n <= 0 || len(b.buf) == 0 {
		return nil
	}
	if n > len(b.buf) {
		n = len(b.buf)
	}
	out := append([]byte(nil), b.buf[:n]...)
	if n == len(b.buf) {
		b.buf = b.buf[:0]
		return out
	}
	copy(b.buf, b.buf[n:])
	b.buf = b.buf[:len(b.buf)-n]
	return out
}

func (b *OutputBuffer) DrainAll() []byte {
	if b == nil || len(b.buf) == 0 {
		return nil
	}
	return b.Drain(len(b.buf))
}
