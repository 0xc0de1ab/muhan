package main

import (
	"bytes"
	"context"
	"net/http"
	"strings"
	"testing"

	enginecmd "github.com/0xc0de1ab/muhan/internal/engine/command"
	"github.com/0xc0de1ab/muhan/internal/persist/legacycrypt"
	"github.com/0xc0de1ab/muhan/internal/session"
	worldload "github.com/0xc0de1ab/muhan/internal/world/load"
	"github.com/0xc0de1ab/muhan/internal/world/model"
	"github.com/0xc0de1ab/muhan/internal/world/state"
)

// newLoginNameTestWorld builds a minimal world containing a player whose stored
// name is path-unsafe, so the existing-player login branch can be exercised.
func newLoginNameTestWorld(t *testing.T, playerID model.PlayerID, displayName string) *state.World {
	t.Helper()
	loaded := worldload.NewWorld()
	if err := loaded.AddRoom(model.Room{ID: "room:plaza", DisplayName: "광장"}); err != nil {
		t.Fatal(err)
	}
	if err := loaded.AddPlayer(model.Player{
		ID:          playerID,
		DisplayName: displayName,
		CreatureID:  "creature:mallory",
		RoomID:      "room:plaza",
	}); err != nil {
		t.Fatal(err)
	}
	if err := loaded.AddCreature(model.Creature{
		ID:          "creature:mallory",
		Kind:        model.CreatureKindPlayer,
		DisplayName: displayName,
		PlayerID:    playerID,
		RoomID:      "room:plaza",
	}); err != nil {
		t.Fatal(err)
	}
	return state.NewWorld(loaded)
}

// TestLoginExistingPlayerRejectsPathUnsafeName verifies both anti-enumeration
// (#15) and path-safety: at the name step a path-unsafe stored name gets the
// same uniform password prompt as every other name, and at the password step
// authentication is unconditionally denied so it can never reach a file sink.
func TestLoginExistingPlayerRejectsPathUnsafeName(t *testing.T) {
	for _, bad := range []string{"../evil", "a/b", "..", "evil\x00x"} {
		t.Run(bad, func(t *testing.T) {
			world := newLoginNameTestWorld(t, model.PlayerID(bad), bad)
			mgr := newServerLoginManager(world)
			mgr.Start(session.ID("s1"))
			res, err := mgr.HandleLine(context.Background(), session.ID("s1"), bad)
			if err != nil {
				t.Fatalf("HandleLine(%q) error = %v", bad, err)
			}
			if res.Command.Write != loginPasswordPrompt || res.Command.Echo != session.EchoOff {
				t.Fatalf("HandleLine(%q) = %#v, want uniform password prompt with EchoOff", bad, res.Command)
			}
			res2, err := mgr.HandleLine(context.Background(), session.ID("s1"), "anypass")
			if err != nil {
				t.Fatalf("HandleLine(password) error = %v", err)
			}
			if res2.ActorID != "" {
				t.Fatalf("path-unsafe player %q unexpectedly authenticated", bad)
			}
			if !strings.Contains(res2.Command.Write, "암호가 틀립니다") {
				t.Fatalf("password step write = %q, want uniform wrong-password response", res2.Command.Write)
			}
		})
	}
}

// TestLoginNameStepUniformAntiEnumeration (#15) confirms that existing healthy
// accounts, existing no-hash accounts, path-unsafe accounts, and nonexistent
// names all yield the exact same response at the name step.
func TestLoginNameStepUniformAntiEnumeration(t *testing.T) {
	hash, err := legacycrypt.HashBcrypt("goodpass")
	if err != nil {
		t.Fatal(err)
	}
	loaded := worldload.NewWorld()
	_ = loaded.AddRoom(model.Room{ID: "room:plaza", DisplayName: "광장"})
	_ = loaded.AddPlayer(model.Player{ID: "무영문", DisplayName: "무영문", CreatureID: "c:1", RoomID: "room:plaza"})
	_ = loaded.AddCreature(model.Creature{
		ID: "c:1", Kind: model.CreatureKindPlayer, DisplayName: "무영문",
		PlayerID: "무영문", RoomID: "room:plaza", Properties: map[string]string{"legacyPasswordHash": hash},
	})
	_ = loaded.AddPlayer(model.Player{ID: "해시없음", DisplayName: "해시없음", CreatureID: "c:2", RoomID: "room:plaza"})
	_ = loaded.AddCreature(model.Creature{
		ID: "c:2", Kind: model.CreatureKindPlayer, DisplayName: "해시없음",
		PlayerID: "해시없음", RoomID: "room:plaza",
	})
	world := state.NewWorld(loaded)
	defer world.Close()

	mgr := newServerLoginManager(world)
	for i, name := range []string{"무영문", "해시없음", "없는캐릭터", "player:alice"} {
		sid := session.ID(string(rune('a' + i)))
		mgr.Start(sid, "198.51.100.10")
		res, err := mgr.HandleLine(context.Background(), sid, name)
		if err != nil {
			t.Fatalf("HandleLine(%q) error = %v", name, err)
		}
		if res.Command.Write != loginPasswordPrompt || res.Command.Echo != session.EchoOff {
			t.Fatalf("HandleLine(%q) = %#v, want uniform password prompt with EchoOff", name, res.Command)
		}
	}

	// Nonexistent candidate reveals creation confirm only after password step (with EchoOn).
	resCreate, err := mgr.HandleLine(context.Background(), "c", "throwaway")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(resCreate.Command.Write, "하시겠습니까") || resCreate.Command.Echo != session.EchoOn {
		t.Fatalf("creation candidate after password = %#v, want creation confirm with EchoOn", resCreate.Command)
	}
}

// TestLoginDistributedIPAccountLockout (#23) verifies that failed password
// attempts spread across distinct source IPs still lock the targeted account.
func TestLoginDistributedIPAccountLockout(t *testing.T) {
	hash, err := legacycrypt.HashBcrypt("secret")
	if err != nil {
		t.Fatal(err)
	}
	loaded := worldload.NewWorld()
	_ = loaded.AddRoom(model.Room{ID: "room:plaza", DisplayName: "광장"})
	_ = loaded.AddPlayer(model.Player{ID: "player:target", DisplayName: "target", CreatureID: "c:t", RoomID: "room:plaza"})
	_ = loaded.AddCreature(model.Creature{
		ID: "c:t", Kind: model.CreatureKindPlayer, DisplayName: "target",
		PlayerID: "player:target", RoomID: "room:plaza", Properties: map[string]string{"legacyPasswordHash": hash},
	})
	world := state.NewWorld(loaded)
	defer world.Close()

	mgr := newServerLoginManager(world)
	for i := 0; i < maxAccountLoginFailures; i++ {
		sid := session.ID("dist-" + string(rune('a'+i)))
		ip := "198.51.100." + string(rune('1'+i))
		mgr.Start(sid, ip)
		if _, err := mgr.HandleLine(context.Background(), sid, "player:target"); err != nil {
			t.Fatal(err)
		}
		if _, err := mgr.HandleLine(context.Background(), sid, "wrong"); err != nil {
			t.Fatal(err)
		}
	}

	// Next attempt from yet another brand-new IP must be rejected by account lockout.
	mgr.Start("dist-blocked", "203.0.113.77")
	if _, err := mgr.HandleLine(context.Background(), "dist-blocked", "player:target"); err != nil {
		t.Fatal(err)
	}
	res, err := mgr.HandleLine(context.Background(), "dist-blocked", "secret")
	if err != nil {
		t.Fatal(err)
	}
	if !res.Command.Close || !strings.Contains(res.Command.Write, "로그인 시도가 너무 많습니다") {
		t.Fatalf("expected distributed-IP account lockout, got %#v", res.Command)
	}
}

// TestLoginDisableLegacyDESMode (#16/#22) verifies that bcrypt-only mode
// rejects legacy DES hashes while still authenticating bcrypt accounts.
func TestLoginDisableLegacyDESMode(t *testing.T) {
	desHash, err := legacycrypt.Hash("1234")
	if err != nil {
		t.Fatal(err)
	}
	bcryptHash, err := legacycrypt.HashBcrypt("1234")
	if err != nil {
		t.Fatal(err)
	}
	loaded := worldload.NewWorld()
	_ = loaded.AddRoom(model.Room{ID: "room:plaza", DisplayName: "광장"})
	_ = loaded.AddPlayer(model.Player{ID: "player:des", DisplayName: "des", CreatureID: "c:des", RoomID: "room:plaza"})
	_ = loaded.AddCreature(model.Creature{
		ID: "c:des", Kind: model.CreatureKindPlayer, DisplayName: "des",
		PlayerID: "player:des", RoomID: "room:plaza", Properties: map[string]string{"legacyPasswordHash": desHash},
	})
	_ = loaded.AddPlayer(model.Player{ID: "player:bc", DisplayName: "bc", CreatureID: "c:bc", RoomID: "room:plaza"})
	_ = loaded.AddCreature(model.Creature{
		ID: "c:bc", Kind: model.CreatureKindPlayer, DisplayName: "bc",
		PlayerID: "player:bc", RoomID: "room:plaza", Properties: map[string]string{"legacyPasswordHash": bcryptHash},
	})
	world := state.NewWorld(loaded)
	defer world.Close()

	mgr := newServerLoginManager(world)
	mgr.disableLegacyDES = true

	mgr.Start("s-des", "127.0.0.1")
	_, _ = mgr.HandleLine(context.Background(), "s-des", "player:des")
	resDES, err := mgr.HandleLine(context.Background(), "s-des", "1234")
	if err != nil {
		t.Fatal(err)
	}
	if resDES.ActorID != "" {
		t.Fatalf("DES account authenticated despite disableLegacyDES=true")
	}

	mgr.Start("s-bc", "127.0.0.1")
	_, _ = mgr.HandleLine(context.Background(), "s-bc", "player:bc")
	resBC, err := mgr.HandleLine(context.Background(), "s-bc", "1234")
	if err != nil {
		t.Fatal(err)
	}
	if resBC.ActorID != "player:bc" {
		t.Fatalf("bcrypt account failed under disableLegacyDES=true: %#v", resBC)
	}
}

func TestLoginManagerRemoveSessionPreventsLeak(t *testing.T) {
	world := newLoginNameTestWorld(t, model.PlayerID("무영문"), "무영문")
	mgr := newServerLoginManager(world)
	mgr.Start(session.ID("s-healthcheck"), "127.0.0.1")
	if len(mgr.sessions) != 1 {
		t.Fatalf("sessions len = %d, want 1", len(mgr.sessions))
	}
	mgr.RemoveSession(session.ID("s-healthcheck"))
	if len(mgr.sessions) != 0 {
		t.Fatalf("sessions len after RemoveSession = %d, want 0", len(mgr.sessions))
	}
}

func TestWSClientIPMappingPreservesRemoteHost(t *testing.T) {
	registerWSClientIP("127.0.0.1:59999", "203.0.113.42")
	defer unregisterWSClientIP("127.0.0.1:59999")

	if got, ok := resolveWSClientIP("127.0.0.1:59999"); !ok || got != "203.0.113.42" {
		t.Fatalf("resolveWSClientIP = (%q, %v), want (203.0.113.42, true)", got, ok)
	}
}

func TestExtractWSClientIPUsesRightmostTrustedHopOnly(t *testing.T) {
	reqLocal := &http.Request{
		RemoteAddr: "127.0.0.1:12345",
		Header: http.Header{
			"X-Forwarded-For": []string{"1.1.1.1, 203.0.113.5, 127.0.0.1"},
		},
	}
	if got := extractWSClientIP(reqLocal); got != "203.0.113.5" {
		t.Fatalf("extractWSClientIP(loopback) = %q, want 203.0.113.5", got)
	}

	reqExternal := &http.Request{
		RemoteAddr: "198.51.100.7:12345",
		Header: http.Header{
			"X-Forwarded-For": []string{"1.2.3.4"},
			"X-Real-Ip":       []string{"5.6.7.8"},
		},
	}
	if got := extractWSClientIP(reqExternal); got != "198.51.100.7" {
		t.Fatalf("extractWSClientIP(external) = %q, want 198.51.100.7", got)
	}
}

func TestWSAllowedOriginsHandlesIPv6AndScheme(t *testing.T) {
	allowed := wsAllowedOrigins("127.0.0.1:4041")
	if !wsOriginAllowed("http://[::1]:4041", allowed) {
		t.Fatal("expected IPv6 loopback origin to be allowed")
	}
	if wsOriginAllowed("javascript://localhost", allowed) {
		t.Fatal("expected non-http(s) origin to be rejected")
	}
}

func TestParseFlagsDefaultsLocalMetricsBind(t *testing.T) {
	var stderr bytes.Buffer
	cfg, err := parseFlags(nil, &stderr)
	if err != nil {
		t.Fatalf("parseFlags() error = %v", err)
	}
	if cfg.metricsListen != "127.0.0.1:2112" {
		t.Fatalf("metricsListen = %q, want 127.0.0.1:2112", cfg.metricsListen)
	}
}

func TestServerIsDMRequiresSubDMOrHigher(t *testing.T) {
	loaded := worldload.NewWorld()
	_ = loaded.AddRoom(model.Room{ID: "room:plaza", DisplayName: "광장"})
	for _, tc := range []struct {
		id    model.PlayerID
		class int
		want  bool
	}{
		{"player:caretaker", model.ClassCaretaker, false},
		{"player:bulsa", model.ClassBulsa, false},
		{"player:subdm", model.ClassSubDM, true},
		{"player:dm", model.ClassDM, true},
	} {
		cid := model.CreatureID("creature:" + string(tc.id))
		_ = loaded.AddPlayer(model.Player{ID: tc.id, DisplayName: string(tc.id), CreatureID: cid, RoomID: "room:plaza"})
		_ = loaded.AddCreature(model.Creature{
			ID: cid, Kind: model.CreatureKindPlayer, DisplayName: string(tc.id),
			PlayerID: tc.id, RoomID: "room:plaza", Stats: map[string]int{"class": tc.class},
		})
	}
	world := state.NewWorld(loaded)
	defer world.Close()

	for _, tc := range []struct {
		id   model.PlayerID
		want bool
	}{
		{"player:caretaker", false},
		{"player:bulsa", false},
		{"player:subdm", true},
		{"player:dm", true},
	} {
		got := serverIsDM(world, &enginecmd.Context{ActorID: string(tc.id)})
		if got != tc.want {
			t.Fatalf("serverIsDM(%s) = %v, want %v", tc.id, got, tc.want)
		}
	}
}

func TestServerLoginCrossAccountDoesNotResetFailureLockout(t *testing.T) {
	hash, err := legacycrypt.HashBcrypt("secret")
	if err != nil {
		t.Fatal(err)
	}
	loaded := worldload.NewWorld()
	_ = loaded.AddRoom(model.Room{ID: "room:plaza", DisplayName: "광장"})
	for _, id := range []model.PlayerID{"player:victim", "player:other"} {
		cid := model.CreatureID("creature:" + string(id))
		_ = loaded.AddPlayer(model.Player{ID: id, DisplayName: string(id), CreatureID: cid, RoomID: "room:plaza"})
		_ = loaded.AddCreature(model.Creature{
			ID: cid, Kind: model.CreatureKindPlayer, DisplayName: string(id),
			PlayerID: id, RoomID: "room:plaza", Properties: map[string]string{"legacyPasswordHash": hash},
		})
	}
	world := state.NewWorld(loaded)
	defer world.Close()
	mgr := newServerLoginManager(world)

	for i := 0; i < 5; i++ {
		sid := session.ID("v" + string(rune('1'+i)))
		mgr.Start(sid, "198.51.100.99")
		if _, err := mgr.HandleLine(context.Background(), sid, "player:victim"); err != nil {
			t.Fatal(err)
		}
		if _, err := mgr.HandleLine(context.Background(), sid, "wrong"); err != nil {
			t.Fatal(err)
		}
	}

	mgr.Start("other-ok", "198.51.100.99")
	if _, err := mgr.HandleLine(context.Background(), "other-ok", "player:other"); err != nil {
		t.Fatal(err)
	}
	res, err := mgr.HandleLine(context.Background(), "other-ok", "secret")
	if err != nil {
		t.Fatal(err)
	}
	if res.ActorID != "player:other" {
		t.Fatalf("login to other account failed: %#v", res)
	}

	mgr.Start("v6", "198.51.100.99")
	if _, err := mgr.HandleLine(context.Background(), "v6", "player:victim"); err != nil {
		t.Fatal(err)
	}
	lockedRes, err := mgr.HandleLine(context.Background(), "v6", "secret")
	if err != nil {
		t.Fatal(err)
	}
	if !lockedRes.Command.Close || !strings.Contains(lockedRes.Command.Write, "로그인 시도가 너무 많습니다") {
		t.Fatalf("expected victim lockout to remain active, got %#v", lockedRes)
	}
}

func TestServerSafeChildPathRejectsTraversal(t *testing.T) {
	dir := t.TempDir()
	for _, bad := range []string{"", ".", "..", "../evil", "a/b", `a\b`, "bad\x00name"} {
		if p, ok := serverSafeChildPath(dir, bad); ok {
			t.Fatalf("serverSafeChildPath(%q) unexpectedly succeeded: %q", bad, p)
		}
	}
	if p, ok := serverSafeChildPath(dir, "무한"); !ok || p == "" {
		t.Fatalf("serverSafeChildPath(valid) = (%q, %v), want ok", p, ok)
	}
}

func TestLoginExistingPlayerRecalculatesACAndTHACO(t *testing.T) {
	loaded := worldload.NewWorld()
	if err := loaded.AddRoom(model.Room{ID: "room:plaza", DisplayName: "광장"}); err != nil {
		t.Fatal(err)
	}
	hash, err := legacycrypt.HashBcrypt("secret")
	if err != nil {
		t.Fatal(err)
	}
	if err := loaded.AddPlayer(model.Player{
		ID:          "player:hero",
		DisplayName: "영웅",
		CreatureID:  "creature:hero",
		RoomID:      "room:plaza",
	}); err != nil {
		t.Fatal(err)
	}
	if err := loaded.AddCreature(model.Creature{
		ID:          "creature:hero",
		Kind:        model.CreatureKindPlayer,
		DisplayName: "영웅",
		PlayerID:    "player:hero",
		RoomID:      "room:plaza",
		Properties:  map[string]string{"legacyPasswordHash": hash},
		Stats:       map[string]int{"armor": 999, "thaco": 999},
	}); err != nil {
		t.Fatal(err)
	}
	world := state.NewWorld(loaded)
	defer world.Close()

	acCalls := 0
	thacoCalls := 0
	world.RecalculateACFunc = func(id model.CreatureID) error {
		if id == "creature:hero" {
			acCalls++
		}
		return nil
	}
	world.RecalculateTHACOFunc = func(id model.CreatureID) error {
		if id == "creature:hero" {
			thacoCalls++
		}
		return nil
	}

	mgr := newServerLoginManager(world)
	mgr.Start("s-recalc", "198.51.100.10")
	if _, err := mgr.HandleLine(context.Background(), "s-recalc", "player:hero"); err != nil {
		t.Fatal(err)
	}
	res, err := mgr.HandleLine(context.Background(), "s-recalc", "secret")
	if err != nil {
		t.Fatal(err)
	}
	if res.ActorID != "player:hero" {
		t.Fatalf("ActorID = %q, want player:hero", res.ActorID)
	}
	if acCalls != 1 || thacoCalls != 1 {
		t.Fatalf("login recalc calls = (AC:%d, THACO:%d), want (1, 1)", acCalls, thacoCalls)
	}
}
