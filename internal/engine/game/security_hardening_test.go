package game

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/0xc0de1ab/muhan/internal/commandspec"
	enginecmd "github.com/0xc0de1ab/muhan/internal/engine/command"
	"github.com/0xc0de1ab/muhan/internal/session"
	worldload "github.com/0xc0de1ab/muhan/internal/world/load"
	"github.com/0xc0de1ab/muhan/internal/world/model"
	"github.com/0xc0de1ab/muhan/internal/world/state"
)

func TestLoopBackpressureNeverBlocksHealthyBroadcastAndForceClosesOnClose(t *testing.T) {
	var forceClosed atomic.Int32
	var forceClosedID atomic.Value

	loop := NewLoop(enginecmd.Dispatcher{},
		WithSessionForceCloseHandler(func(id session.ID) {
			forceClosed.Add(1)
			forceClosedID.Store(id)
		}),
	)

	// Slow session has a 1-slot channel that is already full.
	slowCh := make(chan session.Command, 1)
	slowCh <- session.Command{Write: "backlog"}
	healthyCh := make(chan session.Command, 4)

	if err := loop.RegisterSession("slow", slowCh, "player:slow"); err != nil {
		t.Fatal(err)
	}
	if err := loop.RegisterSession("healthy", healthyCh, "player:healthy"); err != nil {
		t.Fatal(err)
	}

	// Direct SendToSession returns ErrSessionBackpressure immediately (0ms wait).
	start := time.Now()
	err := loop.SendToSession(context.Background(), "slow", session.Command{Write: "ping"})
	elapsed := time.Since(start)
	if !errors.Is(err, ErrSessionBackpressure) {
		t.Fatalf("SendToSession(full) err = %v, want ErrSessionBackpressure", err)
	}
	if elapsed > 50*time.Millisecond {
		t.Fatalf("SendToSession(full) blocked for %v, want non-blocking", elapsed)
	}

	// Broadcast must still deliver to healthy session without error or stall.
	start = time.Now()
	if err := loop.Broadcast(context.Background(), session.Command{Write: "hello all"}); err != nil {
		t.Fatalf("Broadcast() error = %v", err)
	}
	if elapsed := time.Since(start); elapsed > 50*time.Millisecond {
		t.Fatalf("Broadcast() blocked for %v behind slow session", elapsed)
	}
	select {
	case cmd := <-healthyCh:
		if cmd.Write != "hello all" {
			t.Fatalf("healthy received %q, want %q", cmd.Write, "hello all")
		}
	default:
		t.Fatal("healthy session did not receive broadcast")
	}

	// A Close command on the full slow session must trigger forceClose immediately
	// and unregister the session without waiting.
	start = time.Now()
	err = loop.SendToSession(context.Background(), "slow", session.Command{Write: "bye", Close: true})
	if !errors.Is(err, ErrSessionBackpressure) {
		t.Fatalf("SendToSession(close on full) err = %v, want ErrSessionBackpressure", err)
	}
	if elapsed := time.Since(start); elapsed > 50*time.Millisecond {
		t.Fatalf("SendToSession(close on full) blocked for %v", elapsed)
	}
	if forceClosed.Load() != 1 || forceClosedID.Load() != session.ID("slow") {
		t.Fatalf("forceClosed = %d (%v), want 1 (slow)", forceClosed.Load(), forceClosedID.Load())
	}
	if _, ok := loop.sessionBinding("slow"); ok {
		t.Fatal("slow session should be unregistered after backpressured Close")
	}
}

func TestLoopRoomBroadcastSkipsSlowSession(t *testing.T) {
	loaded := worldload.NewWorld()
	_ = loaded.AddRoom(model.Room{ID: "room:plaza", DisplayName: "광장"})
	_ = loaded.AddPlayer(model.Player{ID: "player:slow", DisplayName: "slow", RoomID: "room:plaza"})
	_ = loaded.AddPlayer(model.Player{ID: "player:ok", DisplayName: "ok", RoomID: "room:plaza"})
	world := state.NewWorld(loaded)
	defer world.Close()

	loop := NewLoop(enginecmd.Dispatcher{}, WithRoomBroadcastWorld(world))
	slowCh := make(chan session.Command, 1)
	slowCh <- session.Command{Write: "full"}
	okCh := make(chan session.Command, 2)

	_ = loop.RegisterSession("s-slow", slowCh, "player:slow")
	_ = loop.RegisterSession("s-ok", okCh, "player:ok")

	if err := loop.RoomBroadcast(context.Background(), "room:plaza", "", "room msg\n"); err != nil {
		t.Fatalf("RoomBroadcast() error = %v", err)
	}
	select {
	case cmd := <-okCh:
		if cmd.Write != "room msg\n" {
			t.Fatalf("ok session got %q, want room msg", cmd.Write)
		}
	default:
		t.Fatal("ok session missed RoomBroadcast because of slow peer")
	}
}

func TestLoopPreAuthTimeoutDisconnectsUnauthenticatedOnly(t *testing.T) {
	var authCalls atomic.Int32
	loop := NewLoop(enginecmd.Dispatcher{},
		WithPreAuthTimeout(60),
		WithSessionAuthenticateHandler(func(session.ID) {
			authCalls.Add(1)
		}),
	)

	unauthCh := make(chan session.Command, 2)
	authCh := make(chan session.Command, 2)
	if err := loop.RegisterSession("s-unauth", unauthCh, ""); err != nil {
		t.Fatal(err)
	}
	if err := loop.RegisterSession("s-auth", authCh, ""); err != nil {
		t.Fatal(err)
	}
	if err := loop.BindActor("s-auth", "player:alice"); err != nil {
		t.Fatal(err)
	}
	if authCalls.Load() != 1 {
		t.Fatalf("onAuthenticate calls = %d, want 1", authCalls.Load())
	}

	now := time.Now().Unix()
	// Before timeout: nothing sent.
	loop.TickAt(now + 30)
	select {
	case cmd := <-unauthCh:
		t.Fatalf("unauth session disconnected early: %#v", cmd)
	default:
	}

	// Past timeout: unauth session gets Close command, auth session untouched.
	loop.TickAt(now + 65)
	select {
	case cmd := <-unauthCh:
		if !cmd.Close {
			t.Fatalf("expected Close=true on pre-auth timeout, got %#v", cmd)
		}
	default:
		t.Fatal("expected pre-auth timeout Close command")
	}
	select {
	case cmd := <-authCh:
		t.Fatalf("authenticated session should not get pre-auth timeout: %#v", cmd)
	default:
	}
}

func TestLoopCommandEchoModePropagatesToSessionCommand(t *testing.T) {
	reg, err := commandspec.NewRegistry([]commandspec.CommandSpec{
		{Name: "비번", Number: 1, Handler: "secret"},
	})
	if err != nil {
		t.Fatal(err)
	}
	dispatcher := enginecmd.Dispatcher{
		Registry: reg,
		Handlers: map[string]enginecmd.Handler{
			"secret": func(ctx *enginecmd.Context, _ enginecmd.ResolvedCommand) (enginecmd.Status, error) {
				enginecmd.SetEchoOff(ctx)
				ctx.WriteString("암호: ")
				return enginecmd.StatusDoPrompt, nil
			},
		},
	}

	loop := NewLoop(dispatcher)
	ch := make(chan session.Command, 2)
	_ = loop.RegisterSession("s1", ch, "player:alice")

	if err := loop.HandleEvent(context.Background(), session.Event{SessionID: "s1", Kind: session.EventLine, Line: "비번"}); err != nil {
		t.Fatal(err)
	}
	cmd := <-ch
	if cmd.Echo != session.EchoOff {
		t.Fatalf("cmd.Echo = %v, want EchoOff", cmd.Echo)
	}
}
