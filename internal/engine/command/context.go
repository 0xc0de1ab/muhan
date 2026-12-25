package command

import (
	"strings"

	"github.com/0xc0de1ab/muhan/internal/world/model"
)

const (
	ContextActiveActorIDsKey = "command.activeActorIDs"
	ContextANSIKey           = "command.ansi"
	ContextANSIBrightKey     = "command.ansiBright"
	ContextDeferWorkKey      = "command.deferWork"
	ContextPendingLineKey    = "command.pendingLineHandler"
	ContextRoomBroadcastKey  = "command.roomBroadcast"
	ContextShopSellBonusKey  = "command.shopSellBonus"
	ContextEchoModeKey       = "command.echoMode"
)

type PendingLineHandler func(*Context, string) (Status, error)
type RoomBroadcastFunc func(roomID model.RoomID, excludeSessionID string, text string) error

func (c *Context) WriteString(text string) {
	if c == nil || text == "" {
		return
	}
	c.Output = append(c.Output, text)
}

func (c *Context) OutputString() string {
	if c == nil || len(c.Output) == 0 {
		return ""
	}
	return strings.Join(c.Output, "")
}

func SetPendingLineHandler(ctx *Context, handler PendingLineHandler) bool {
	if ctx == nil || ctx.Values == nil {
		return false
	}
	setter, ok := ctx.Values[ContextPendingLineKey].(func(PendingLineHandler))
	if !ok || setter == nil {
		return false
	}
	setter(handler)
	return true
}

func ClearPendingLineHandler(ctx *Context) bool {
	return SetPendingLineHandler(ctx, nil)
}

// SetEchoOff requests Telnet client local-echo suppression for the next input
// (e.g. password prompts, #24).
func SetEchoOff(ctx *Context) {
	setEchoMode(ctx, false)
}

// SetEchoOn restores Telnet client local echo after a password prompt (#24).
func SetEchoOn(ctx *Context) {
	setEchoMode(ctx, true)
}

func setEchoMode(ctx *Context, enabled bool) {
	if ctx == nil || ctx.Values == nil {
		return
	}
	setter, ok := ctx.Values[ContextEchoModeKey].(func(bool))
	if ok && setter != nil {
		setter(enabled)
	}
}

// DeferredCompletion finishes deferred work back on the game loop goroutine and
// produces the handler's result. Its Context is the one to write output to.
type DeferredCompletion func(*Context) (Status, error)

// DeferWork lets a handler keep slow, state-free work (password hashing) from
// stalling the game loop: the handler returns DeferWork's result as its own.
// work must not touch game state. When the loop offers deferral, work runs off
// the loop goroutine while that session's later lines wait, and the completion
// then runs on the loop with a fresh Context; it is skipped if the session has
// closed by then. Otherwise work and its completion run inline against ctx.
func DeferWork(ctx *Context, work func() DeferredCompletion) (Status, error) {
	if ctx != nil && ctx.Values != nil {
		if deferWork, ok := ctx.Values[ContextDeferWorkKey].(func(func() DeferredCompletion)); ok && deferWork != nil {
			deferWork(work)
			return StatusDoPrompt, nil
		}
	}
	return work()(ctx)
}

func roomBroadcast(ctx *Context, roomID model.RoomID, text string) error {
	if ctx == nil || ctx.Values == nil || roomID.IsZero() || text == "" {
		return nil
	}
	fn, ok := ctx.Values[ContextRoomBroadcastKey].(RoomBroadcastFunc)
	if !ok || fn == nil {
		return nil
	}
	return fn(roomID, ctx.SessionID, text)
}

func activeActorIDSet(ctx *Context) (map[string]struct{}, bool) {
	if ctx == nil || ctx.Values == nil {
		return nil, false
	}
	provider, ok := ctx.Values[ContextActiveActorIDsKey].(func() []string)
	if !ok || provider == nil {
		return nil, false
	}

	ids := provider()
	set := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id != "" {
			set[id] = struct{}{}
		}
	}
	return set, true
}
