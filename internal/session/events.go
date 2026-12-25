package session

import "github.com/0xc0de1ab/muhan/internal/protocol"

type ID string

type EventKind string

const (
	EventLine   EventKind = "line"
	EventClosed EventKind = "closed"
	EventError  EventKind = "error"
)

type Event struct {
	SessionID ID
	Kind      EventKind
	Line      string
	Err       error
}

type CallbackMode = protocol.CallbackMode

// EchoMode controls optional Telnet RFC 857 ECHO negotiation around sensitive
// prompts (such as password inputs, #24).
type EchoMode uint8

const (
	EchoUnchanged EchoMode = iota
	EchoOff                // server sends IAC WILL ECHO (client stops echoing)
	EchoOn                 // server sends IAC WONT ECHO (client resumes echoing)
)

type Command struct {
	Write       string
	Prompt      string
	Close       bool
	SetCallback *CallbackMode
	Echo        EchoMode
}
