package game

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"sync"
	"time"

	enginecmd "github.com/0xc0de1ab/muhan/internal/engine/command"
	"github.com/0xc0de1ab/muhan/internal/metrics"
	"github.com/0xc0de1ab/muhan/internal/persist/legacykr"
	"github.com/0xc0de1ab/muhan/internal/session"
	"github.com/0xc0de1ab/muhan/internal/textfmt"
	"github.com/0xc0de1ab/muhan/internal/world/model"
	"github.com/0xc0de1ab/muhan/internal/world/state"
)

var (
	ErrSessionNotFound     = errors.New("game: session not found")
	ErrSessionExists       = errors.New("game: session already registered")
	ErrSessionBackpressure = errors.New("game: session command channel full")
)

// periodicFlushInterval is how often (in seconds) TickAt persists dirty state.
const periodicFlushInterval = 300

type PromptFunc func(session.ID, *enginecmd.Context, enginecmd.Status) string

type ErrorFormatter func(error) string

type PromptPolicy func(enginecmd.Status, error) bool

type UnauthenticatedLineHandler func(context.Context, session.ID, string) (UnauthenticatedLineResult, error)

type UnauthenticatedLineResult struct {
	ActorID string
	Command session.Command
	Pending enginecmd.PendingLineHandler
	// Deferred, when set, is slow work (password hashing) that must not stall
	// the game loop. Run executes it on its own goroutine while that session's
	// later lines wait, so it must not touch game state. The completion it
	// returns runs back on the loop goroutine and yields the final result. The
	// other fields are ignored while Deferred is set.
	Deferred func() UnauthenticatedCompletion
}

// UnauthenticatedCompletion finishes deferred work on the loop goroutine. Unless
// the loop is shutting down it is always called, even if the session has closed
// in the meantime, so the handler can release its own bookkeeping.
type UnauthenticatedCompletion func() (UnauthenticatedLineResult, error)

// deferredCompletion is finished deferred work on its way back to Run.
type deferredCompletion struct {
	id session.ID
	// finish applies the outcome on the loop goroutine. It reports whether the
	// session is closed or closing, in which case its queued lines are dropped.
	finish func() (closed bool, err error)
}

// maxDeferredLines bounds the lines a session can queue behind its deferred work.
const maxDeferredLines = 64

type RoomBroadcastWorld interface {
	Player(model.PlayerID) (model.Player, bool)
}

type Option func(*Loop)

type Loop struct {
	dispatcher  enginecmd.Dispatcher
	prompt      PromptFunc
	promptFor   PromptPolicy
	formatErr   ErrorFormatter
	unauth      UnauthenticatedLineHandler
	values      map[string]any
	roomWorld   RoomBroadcastWorld
	world       *state.World
	groupMemory *GroupMemory

	// lastFlush is the tick time of the last periodic dirty flush. Only the
	// goroutine driving TickAt touches it.
	lastFlush int64

	// deferredDone carries finished deferred work back to the Run goroutine.
	deferredDone chan deferredCompletion

	mu            sync.RWMutex
	sessions      map[session.ID]binding
	pending       map[session.ID]enginecmd.PendingLineHandler
	lastInputTime map[session.ID]int64
	lastCommand   map[session.ID]string
	activeEffects map[model.CreatureID]map[string]int64
	// deferredLines has a key for each session whose deferred work is still
	// running; the value holds the lines that session sent in the meantime.
	deferredLines  map[session.ID][]string
	registeredAt   map[session.ID]int64
	preAuthTimeout int64
	onClose        func(session.ID)
	onForceClose   func(session.ID)
	onAuthenticate func(session.ID)
}

type binding struct {
	commands chan<- session.Command
	actorID  string
}

func NewLoop(dispatcher enginecmd.Dispatcher, opts ...Option) *Loop {
	l := &Loop{
		dispatcher:    dispatcher,
		sessions:      map[session.ID]binding{},
		pending:       map[session.ID]enginecmd.PendingLineHandler{},
		lastInputTime: map[session.ID]int64{},
		lastCommand:   map[session.ID]string{},
		activeEffects: map[model.CreatureID]map[string]int64{},
		deferredLines: map[session.ID][]string{},
		registeredAt:  map[session.ID]int64{},
		deferredDone:  make(chan deferredCompletion),
		formatErr: func(err error) string {
			if err == nil {
				return ""
			}
			return err.Error() + "\n"
		},
		promptFor: func(status enginecmd.Status, err error) bool {
			return status == enginecmd.StatusPrompt
		},
	}
	for _, opt := range opts {
		if opt != nil {
			opt(l)
		}
	}
	return l
}

func WithPrompt(prompt PromptFunc) Option {
	return func(l *Loop) {
		l.prompt = prompt
	}
}

func WithErrorFormatter(format ErrorFormatter) Option {
	return func(l *Loop) {
		l.formatErr = format
	}
}

func WithPromptPolicy(policy PromptPolicy) Option {
	return func(l *Loop) {
		l.promptFor = policy
	}
}

func WithUnauthenticatedLineHandler(handler UnauthenticatedLineHandler) Option {
	return func(l *Loop) {
		l.unauth = handler
	}
}

func WithSessionCloseHandler(handler func(session.ID)) Option {
	return func(l *Loop) {
		l.onClose = handler
	}
}

// WithSessionForceCloseHandler registers a non-blocking callback invoked when
// a Close command cannot be queued because the session is stalled (#13), so
// the server can tear down the underlying TCP socket immediately without
// blocking the game loop.
func WithSessionForceCloseHandler(handler func(session.ID)) Option {
	return func(l *Loop) {
		l.onForceClose = handler
	}
}

// WithSessionAuthenticateHandler registers a callback invoked when an
// unauthenticated session binds to an authenticated actor (e.g. to raise its
// read timeout from pre-auth to authenticated, #21).
func WithSessionAuthenticateHandler(handler func(session.ID)) Option {
	return func(l *Loop) {
		l.onAuthenticate = handler
	}
}

// WithPreAuthTimeout disconnects unauthenticated sessions that remain at login
// longer than seconds (#21 Slowloris). Zero disables the timeout.
func WithPreAuthTimeout(seconds int64) Option {
	return func(l *Loop) {
		if seconds < 0 {
			seconds = 0
		}
		l.preAuthTimeout = seconds
	}
}

func WithCommandContextValues(values map[string]any) Option {
	return func(l *Loop) {
		if len(values) == 0 {
			return
		}
		if l.values == nil {
			l.values = map[string]any{}
		}
		for key, value := range values {
			l.values[key] = value
		}
	}
}

func WithRoomBroadcastWorld(world RoomBroadcastWorld) Option {
	return func(l *Loop) {
		l.roomWorld = world
	}
}

func WithGroupMemory(groupMemory *GroupMemory) Option {
	return func(l *Loop) {
		l.groupMemory = groupMemory
	}
}

func WithWorld(world *state.World) Option {
	return func(l *Loop) {
		l.world = world
		if world != nil {
			if world.RecalculateACFunc == nil {
				world.RecalculateACFunc = func(creatureID model.CreatureID) error {
					return l.RecalculateAC(creatureID)
				}
			}
			if world.RecalculateTHACOFunc == nil {
				world.RecalculateTHACOFunc = func(creatureID model.CreatureID) error {
					return l.RecalculateTHACO(creatureID)
				}
			}
			if world.UpdatePlayerStatusesFunc == nil {
				world.UpdatePlayerStatusesFunc = func(t int64) error {
					UpdatePlayerStatuses(l, t)
					return nil
				}
			}
			if world.UpdateActiveMonstersFunc == nil {
				world.UpdateActiveMonstersFunc = func(t int64) error {
					UpdateActiveMonsters(&loopUpdateActiveWorld{l: l, w: world}, t)
					return nil
				}
			}
			if world.UpdateRandomSpawnsFunc == nil {
				world.UpdateRandomSpawnsFunc = func(t int64) error {
					UpdateRandomSpawns(world, t)
					return nil
				}
			}
			if world.UpdateTimeClockFunc == nil {
				world.UpdateTimeClockFunc = func(t int64) error {
					UpdateTimeClock(world, t)
					return nil
				}
			}
			if world.UpdateTimedExitsFunc == nil {
				world.UpdateTimedExitsFunc = func(t int64) error {
					UpdateTimedExits(world, t)
					return nil
				}
			}
			if world.PursueAfterMoveFunc == nil {
				world.PursueAfterMoveFunc = func(playerID model.PlayerID, fromRoomID model.RoomID, handler string, now int64) ([]string, error) {
					return PursuePlayerAfterMove(&loopUpdateActiveWorld{l: l, w: world}, playerID, fromRoomID, handler, now)
				}
			}
			if world.UpdateShutdownFunc == nil {
				world.UpdateShutdownFunc = func(t int64) error {
					UpdateShutdown(&loopShutdownWorld{l: l, w: world}, t)
					return nil
				}
			}
		}
	}
}

func (l *Loop) RegisterSession(id session.ID, commands chan<- session.Command, actorID string) error {
	if l == nil {
		return errors.New("game: nil loop")
	}
	if id == "" {
		return errors.New("game: session id is required")
	}
	if commands == nil {
		return errors.New("game: command channel is required")
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, ok := l.sessions[id]; ok {
		return fmt.Errorf("%w %q", ErrSessionExists, id)
	}
	l.sessions[id] = binding{commands: commands, actorID: actorID}
	now := time.Now().Unix()
	l.lastInputTime[id] = now
	if actorID == "" {
		l.registeredAt[id] = now
	}
	metrics.ActiveSessions.Inc()
	return nil
}

func (l *Loop) BindActor(id session.ID, actorID string) error {
	if l == nil {
		return errors.New("game: nil loop")
	}
	l.mu.Lock()
	b, ok := l.sessions[id]
	if !ok {
		l.mu.Unlock()
		return fmt.Errorf("%w %q", ErrSessionNotFound, id)
	}
	wasUnauth := b.actorID == ""
	b.actorID = actorID
	l.sessions[id] = b
	if actorID != "" {
		delete(l.registeredAt, id)
	}
	onAuth := l.onAuthenticate
	l.mu.Unlock()
	if wasUnauth && actorID != "" && onAuth != nil {
		onAuth(id)
	}
	return nil
}

func (l *Loop) UnregisterSession(id session.ID) {
	if l == nil {
		return
	}
	l.mu.Lock()
	b, exists := l.sessions[id]
	if !exists {
		l.mu.Unlock()
		return
	}
	delete(l.sessions, id)
	delete(l.pending, id)
	delete(l.lastInputTime, id)
	delete(l.lastCommand, id)
	delete(l.deferredLines, id)
	delete(l.registeredAt, id)
	stillActive := false
	if b.actorID != "" {
		for _, other := range l.sessions {
			if other.actorID == b.actorID {
				stillActive = true
				break
			}
		}
	}
	onClose := l.onClose
	groupMemory := l.groupMemory
	l.mu.Unlock()

	if b.actorID != "" && !stillActive {
		playerID := model.PlayerID(b.actorID)
		creatureID := model.CreatureID(playerID)
		if l.world != nil {
			if p, ok := l.world.Player(playerID); ok && !p.CreatureID.IsZero() {
				creatureID = p.CreatureID
			}
		}
		l.mu.Lock()
		delete(l.activeEffects, creatureID)
		delete(l.activeEffects, model.CreatureID(playerID))
		l.mu.Unlock()
		if groupMemory != nil {
			groupMemory.RemoveActor(b.actorID)
		}
	}

	if onClose != nil {
		onClose(id)
	}
	metrics.ActiveSessions.Dec()
}

func (l *Loop) Run(ctx context.Context, events <-chan session.Event) error {
	if ctx == nil {
		ctx = context.Background()
	}
	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			l.Tick()
		case done := <-l.deferredDone:
			if err := l.finishDeferred(ctx, done); err != nil {
				slog.Error(fmt.Sprintf("[LOOP] ERROR finishDeferred session=%s: %v", done.id, err))
			}
		case event, ok := <-events:
			if !ok {
				return nil
			}
			if err := l.handleEvent(ctx, event, true); err != nil {
				slog.Error(fmt.Sprintf("[LOOP] ERROR HandleEvent session=%s kind=%s: %v", event.SessionID, event.Kind, err))
			}
		}
	}
}

func (l *Loop) Tick() {
	l.TickAt(time.Now().Unix())
}

func (l *Loop) TickAt(t int64) {
	// Delegate ALL periodic world updates (active 1s, player 20s, random ~20s,
	// time 150s, exits 3600s, shutdown 30s) to TickWorld / the 6 Func hooks.
	// This ensures exact C update.c cadences (update_game -> update_users@20s etc).
	// Previously an unconditional UpdatePlayerStatuses here caused light decay,
	// wimpy checks and similar to run at 1Hz instead of 20s (fidelity bug for
	// object decay timing, poison/DoT, regen details).
	if l.world != nil {
		if err := l.world.TickWorld(t); err != nil {
			slog.Error(fmt.Sprintf("[LOOP] ERROR TickWorld t=%d: %v", t, err))
		}
	}

	// B: Periodic persistence of everything marked dirty.
	// Triggered by time elapsed since the previous flush, not by the exact second
	// t%300==0, so a late or skipped tick cannot skip a whole window. Every dirty
	// entry is flushed and stays dirty until its save succeeds, so a failed save
	// is retried on each flush instead of ageing out of a lookback window. The
	// file writes (two fsyncs each) run on the world's background saver, not
	// here; if the request cannot be queued it is retried on the next tick.
	if l.world != nil {
		if l.lastFlush == 0 {
			l.lastFlush = t
		}
		if t-l.lastFlush >= periodicFlushInterval && l.world.QueueFlushDirty() {
			l.lastFlush = t
		}
	}

	// #21 Slowloris protection: drop unauthenticated sessions that exceed the
	// login handshake deadline even if they trickle partial bytes.
	if l.preAuthTimeout > 0 {
		type expiredTarget struct {
			id       session.ID
			commands chan<- session.Command
		}
		var expired []expiredTarget
		l.mu.RLock()
		for id, b := range l.sessions {
			if b.actorID != "" {
				continue
			}
			if regAt, ok := l.registeredAt[id]; ok && t-regAt >= l.preAuthTimeout {
				expired = append(expired, expiredTarget{id: id, commands: b.commands})
			}
		}
		l.mu.RUnlock()
		for _, target := range expired {
			slog.Warn("[LOOP] WARN disconnecting pre-auth idle session", "session", target.id)
			_ = l.deliverCommand(context.Background(), target.id, target.commands, session.Command{
				Write: "\r\n로그인 시간이 초과되어 접속을 종료합니다.\r\n",
				Close: true,
				Echo:  session.EchoOn,
			})
		}
	}

	// Note: player statuses (incl. idle kicks, light decay on carried lightsources,
	// HP/MP natural regen + poison/DoT/harm rooms) now strictly at 20s via schedule,
	// matching C update_users + update_ply.
}

// HandleEvent processes one event to completion on the calling goroutine,
// running any deferred unauthenticated work inline.
func (l *Loop) HandleEvent(ctx context.Context, event session.Event) error {
	return l.handleEvent(ctx, event, false)
}

// handleEvent processes one event. With async set (Run), deferred
// unauthenticated work runs on its own goroutine and completes via deferredDone.
func (l *Loop) handleEvent(ctx context.Context, event session.Event, async bool) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if l == nil {
		return errors.New("game: nil loop")
	}

	switch event.Kind {
	case session.EventLine:
		return l.handleLine(ctx, event, async)
	case session.EventClosed:
		l.UnregisterSession(event.SessionID)
		return nil
	case session.EventError:
		l.UnregisterSession(event.SessionID)
		return nil
	default:
		return fmt.Errorf("game: unknown session event kind %q", event.Kind)
	}
}

func (l *Loop) handleLine(ctx context.Context, event session.Event, async bool) error {
	l.mu.Lock()
	l.lastInputTime[event.SessionID] = time.Now().Unix()
	if queued, busy := l.deferredLines[event.SessionID]; busy {
		// Deferred work for this session is still running: keep its input in
		// order behind that work instead of handling it against stale state.
		if len(queued) < maxDeferredLines {
			l.deferredLines[event.SessionID] = append(queued, event.Line)
		}
		l.mu.Unlock()
		return nil
	}
	l.mu.Unlock()

	b, ok := l.sessionBinding(event.SessionID)
	if !ok {
		return fmt.Errorf("%w %q", ErrSessionNotFound, event.SessionID)
	}
	if b.actorID == "" && l.unauth != nil {
		result, err := l.unauth(ctx, event.SessionID, event.Line)
		if err == nil && result.Deferred != nil {
			if async {
				l.startDeferredUnauthenticated(ctx, event.SessionID, result.Deferred)
				return nil
			}
			result, err = result.Deferred()()
		}
		return l.applyUnauthenticatedResult(ctx, event.SessionID, b, result, err)
	}

	if pending, ok := l.pendingLineHandler(event.SessionID); ok {
		commandCtx := l.newCommandContext(ctx, event.SessionID, b.actorID)
		return l.runLine(ctx, event.SessionID, b, commandCtx, async, func() (enginecmd.Status, error) {
			return pending(commandCtx, event.Line)
		})
	}

	commandCtx := l.newCommandContext(ctx, event.SessionID, b.actorID)
	if l.legacyHexLineEnabled(b.actorID) {
		commandCtx.WriteString(legacyHexLine(event.Line))
	}

	line, repeated := l.resolveLegacyLastCommand(event.SessionID, event.Line)
	if repeated && line == "" {
		return l.sendCommandResult(ctx, event.SessionID, b.commands, commandCtx, enginecmd.StatusPrompt, nil)
	}

	return l.runLine(ctx, event.SessionID, b, commandCtx, async, func() (enginecmd.Status, error) {
		return l.dispatcher.DispatchLine(commandCtx, line)
	})
}

// runLine runs one authenticated line handler against commandCtx and sends its
// result. With async set the handler may call enginecmd.DeferWork; that work
// then runs off the loop goroutine and its completion sends a second result.
func (l *Loop) runLine(ctx context.Context, id session.ID, b binding, commandCtx *enginecmd.Context, async bool, run func() (enginecmd.Status, error)) error {
	var deferred func() enginecmd.DeferredCompletion
	if async {
		commandCtx.Values[enginecmd.ContextDeferWorkKey] = func(work func() enginecmd.DeferredCompletion) {
			deferred = work
		}
	}
	wasAlive := l.hasLivingCreature(b.actorID)
	status, err := run()
	l.finalizeUnexpectedPlayerDeath(b.actorID, wasAlive, status)
	sendErr := l.sendCommandResult(ctx, id, b.commands, commandCtx, status, err)
	if deferred != nil {
		l.startDeferredCommand(ctx, id, deferred)
	}
	return sendErr
}

func (l *Loop) applyUnauthenticatedResult(ctx context.Context, id session.ID, b binding, result UnauthenticatedLineResult, err error) error {
	out := result.Command.Write
	if err != nil && l.formatErr != nil {
		out += l.formatErr(err)
	}
	cmd := result.Command
	cmd.Write = out
	if result.ActorID != "" {
		if bindErr := l.BindActor(id, result.ActorID); bindErr != nil {
			return bindErr
		}
	}
	if result.Pending != nil {
		l.setPendingLineHandler(id, result.Pending)
	}
	if isNoopCommand(cmd) {
		return nil
	}
	if err := l.deliverCommand(ctx, id, b.commands, cmd); errors.Is(err, ErrSessionBackpressure) {
		return nil
	} else {
		return err
	}
}

// startDeferred runs work off the loop goroutine and hands the finish function
// it returns back to Run. Until then the session's further lines queue in
// deferredLines.
func (l *Loop) startDeferred(ctx context.Context, id session.ID, work func() func() (closed bool, err error)) {
	l.mu.Lock()
	l.deferredLines[id] = nil
	l.mu.Unlock()
	go func() {
		finish := work()
		select {
		case l.deferredDone <- deferredCompletion{id: id, finish: finish}:
		case <-ctx.Done():
		}
	}()
}

func (l *Loop) startDeferredUnauthenticated(ctx context.Context, id session.ID, work func() UnauthenticatedCompletion) {
	l.startDeferred(ctx, id, func() func() (bool, error) {
		complete := work()
		return func() (bool, error) {
			// Complete even if the session has closed: see UnauthenticatedCompletion.
			result, err := complete()
			b, ok := l.sessionBinding(id)
			if !ok {
				return true, nil
			}
			return result.Command.Close, l.applyUnauthenticatedResult(ctx, id, b, result, err)
		}
	})
}

func (l *Loop) startDeferredCommand(ctx context.Context, id session.ID, work func() enginecmd.DeferredCompletion) {
	l.startDeferred(ctx, id, func() func() (bool, error) {
		complete := work()
		return func() (bool, error) {
			b, ok := l.sessionBinding(id)
			if !ok {
				return true, nil // session closed while the work was running
			}
			commandCtx := l.newCommandContext(ctx, id, b.actorID)
			status, err := complete(commandCtx)
			return status == enginecmd.StatusDisconnect, l.sendCommandResult(ctx, id, b.commands, commandCtx, status, err)
		}
	})
}

// finishDeferred applies finished deferred work on the loop goroutine, then
// replays the lines the session sent while it was running.
func (l *Loop) finishDeferred(ctx context.Context, done deferredCompletion) error {
	closed, err := done.finish()

	l.mu.Lock()
	queued := l.deferredLines[done.id]
	delete(l.deferredLines, done.id)
	l.mu.Unlock()

	if err != nil || closed {
		return err
	}
	for _, line := range queued {
		// A replayed line may start deferred work again; handleLine then
		// re-queues the lines after it, preserving their order.
		if err := l.handleLine(ctx, session.Event{SessionID: done.id, Kind: session.EventLine, Line: line}, true); err != nil {
			return err
		}
	}
	return nil
}

func (l *Loop) hasLivingCreature(actorID string) bool {
	if l == nil || l.world == nil || strings.TrimSpace(actorID) == "" {
		return false
	}
	p, ok := l.world.Player(model.PlayerID(actorID))
	if !ok || p.CreatureID.IsZero() {
		return false
	}
	c, ok := l.world.Creature(p.CreatureID)
	if !ok {
		return false
	}
	return c.Stats["hpCurrent"] > 0
}

func (l *Loop) finalizeUnexpectedPlayerDeath(actorID string, wasAlive bool, status enginecmd.Status) {
	if !wasAlive || status == enginecmd.StatusDisconnect || l == nil || l.world == nil || strings.TrimSpace(actorID) == "" {
		return
	}
	playerID := model.PlayerID(actorID)
	p, ok := l.world.Player(playerID)
	if !ok || p.CreatureID.IsZero() {
		return
	}
	c, ok := l.world.Creature(p.CreatureID)
	if !ok || c.Stats["hpCurrent"] > 0 {
		return
	}
	_ = l.world.PlayerDeath(playerID, "")
}

func (l *Loop) legacyHexLineEnabled(actorID string) bool {
	if l == nil || l.world == nil || strings.TrimSpace(actorID) == "" {
		return false
	}
	playerID := model.PlayerID(actorID)
	if player, ok := l.world.Player(playerID); ok {
		if legacyMetadataFlag(player.Metadata, "PHEXLN") {
			return true
		}
		if !player.CreatureID.IsZero() {
			if creature, ok := l.world.Creature(player.CreatureID); ok {
				return legacyCreatureFlag(creature, "PHEXLN")
			}
		}
		return false
	}
	creature, ok := l.world.Creature(model.CreatureID(actorID))
	return ok && legacyCreatureFlag(creature, "PHEXLN")
}

func legacyHexLine(line string) string {
	encoded, err := legacykr.EncodeEUCKR(line)
	if err != nil {
		encoded = []byte(line)
	}
	var b strings.Builder
	for _, c := range encoded {
		fmt.Fprintf(&b, "%02X", c)
	}
	b.WriteByte('\n')
	return b.String()
}

func legacyCreatureFlag(creature model.Creature, name string) bool {
	return creatureHasAnyFlag(creature, name)
}

func legacyMetadataFlag(metadata model.Metadata, name string) bool {
	return hasAnyNormalizedFlag(metadata.Tags, name)
}

func legacyTruthyProperty(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", "0", "false", "no", "off":
		return false
	default:
		return true
	}
}

func (l *Loop) resolveLegacyLastCommand(id session.ID, line string) (string, bool) {
	if l == nil {
		return line, false
	}
	l.mu.Lock()
	defer l.mu.Unlock()

	repeated := false
	resolved := line
	switch {
	case line == "!":
		repeated = true
		resolved = l.lastCommand[id]
	case strings.HasPrefix(line, "!"):
		repeated = true
		resolved = legacyTruncateLastCommand(l.lastCommand[id]+line[1:], 79)
	}

	if resolved != "" {
		l.lastCommand[id] = legacyLastCommandText(resolved)
	}
	return resolved, repeated
}

func legacyLastCommandText(line string) string {
	return legacyTruncateLastCommand(strings.TrimLeft(line, " "), 79)
}

func legacyTruncateLastCommand(text string, limit int) string {
	if limit <= 0 {
		return ""
	}
	var b strings.Builder
	used := 0
	for _, r := range text {
		part := string(r)
		size := len(part)
		if encoded, err := legacykr.EncodeEUCKR(part); err == nil {
			size = len(encoded)
		}
		if used+size > limit {
			break
		}
		b.WriteRune(r)
		used += size
	}
	return b.String()
}

func (l *Loop) sendCommandResult(ctx context.Context, id session.ID, commands chan<- session.Command, commandCtx *enginecmd.Context, status enginecmd.Status, err error) error {
	out := commandCtx.OutputString()
	if err != nil && l.formatErr != nil {
		out += l.formatErr(err)
	}

	cmd := session.Command{
		Write: out,
		Close: status == enginecmd.StatusDisconnect,
		Echo:  commandContextEchoMode(commandCtx),
	}
	if l.prompt != nil && l.promptFor != nil && l.promptFor(status, err) {
		cmd.Prompt = l.prompt(id, commandCtx, status)
	}
	if isNoopCommand(cmd) {
		return nil
	}
	if err := l.deliverCommand(ctx, id, commands, cmd); errors.Is(err, ErrSessionBackpressure) {
		return nil
	} else {
		return err
	}
}

func (l *Loop) setPendingLineHandler(id session.ID, handler enginecmd.PendingLineHandler) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if handler == nil {
		delete(l.pending, id)
		return
	}
	l.pending[id] = handler
}

func (l *Loop) pendingLineHandler(id session.ID) (enginecmd.PendingLineHandler, bool) {
	if l == nil {
		return nil, false
	}
	l.mu.RLock()
	defer l.mu.RUnlock()
	handler, ok := l.pending[id]
	return handler, ok
}

func (l *Loop) HasPendingLineHandler(id session.ID) bool {
	_, ok := l.pendingLineHandler(id)
	return ok
}

func isNoopCommand(cmd session.Command) bool {
	return cmd.Write == "" && cmd.Prompt == "" && !cmd.Close && cmd.SetCallback == nil && cmd.Echo == session.EchoUnchanged
}

// deliverCommand attempts a strictly non-blocking send to a session's command
// channel (#13). If the channel is full (slow/stuck reader), it never stalls
// the game loop: for Close commands it immediately invokes onForceClose and
// unregisters the session so disconnect signals are never lost.
func (l *Loop) deliverCommand(ctx context.Context, id session.ID, commands chan<- session.Command, cmd session.Command) error {
	err := sendCommand(ctx, commands, cmd)
	if errors.Is(err, ErrSessionBackpressure) {
		slog.Warn("[LOOP] WARN dropping command to stalled session channel", "session", id, "close", cmd.Close)
		if cmd.Close {
			l.forceCloseSession(id)
		}
	}
	return err
}

func (l *Loop) forceCloseSession(id session.ID) {
	if l == nil {
		return
	}
	l.mu.RLock()
	forceClose := l.onForceClose
	l.mu.RUnlock()
	if forceClose != nil {
		forceClose(id)
	}
	l.UnregisterSession(id)
}

func sendCommand(ctx context.Context, commands chan<- session.Command, cmd session.Command) error {
	if ctx == nil {
		ctx = context.Background()
	}
	select {
	case commands <- cmd:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	default:
		return ErrSessionBackpressure
	}
}

type loopShutdownWorld struct {
	l *Loop
	w *state.World
}

func (a *loopShutdownWorld) ShutdownSchedule() (ltime int64, interval int64) {
	return a.w.ShutdownSchedule()
}

func (a *loopShutdownWorld) LastShutdownUpdate() int64 {
	return a.w.LastShutdownUpdate()
}

func (a *loopShutdownWorld) SetLastShutdownUpdate(t int64) {
	a.w.SetLastShutdownUpdate(t)
}

func (a *loopShutdownWorld) BroadcastAll(message string) error {
	return a.w.BroadcastAll(message)
}

func (a *loopShutdownWorld) SaveAllPlayers() error {
	return a.w.SaveAllPlayers()
}

func (a *loopShutdownWorld) ResaveAllRooms(permOnly bool) error {
	return a.w.ResaveAllRooms(permOnly)
}

func (a *loopShutdownWorld) FlushActivePlayersAndBanks() error {
	// Delegate to world's FlushActive which is now the single reliable shutdown flush path
	// (players + banks + full room floor objects incl. runtime non-perm).
	return a.w.FlushActivePlayersAndBanks()
}

func (a *loopShutdownWorld) FlushDirtyBoardsAndFamilyNews(since int64) error {
	return a.w.FlushDirtyBoardsAndFamilyNews(since)
}

func (a *loopShutdownWorld) DisconnectAll() {
	a.l.mu.Lock()
	defer a.l.mu.Unlock()
	for _, b := range a.l.sessions {
		select {
		case b.commands <- session.Command{Close: true}:
		default:
		}
	}
}

var TerminateFunc = func() {
	os.Exit(0)
}

func (a *loopShutdownWorld) Terminate() {
	TerminateFunc()
}

func (l *Loop) SessionLastInputTime(sessionID session.ID) (int64, bool) {
	l.mu.RLock()
	defer l.mu.RUnlock()
	t, ok := l.lastInputTime[sessionID]
	return t, ok
}

func (l *Loop) DisconnectSession(sessionID session.ID) error {
	l.mu.RLock()
	defer l.mu.RUnlock()
	b, ok := l.sessions[sessionID]
	if !ok {
		return fmt.Errorf("session %s not found", sessionID)
	}
	select {
	case b.commands <- session.Command{Close: true}:
		return nil
	default:
		return fmt.Errorf("failed to send close command to session %s", sessionID)
	}
}

func (l *Loop) WriteToSession(sessionID session.ID, text string, isPrompt bool) error {
	l.mu.RLock()
	defer l.mu.RUnlock()
	b, ok := l.sessions[sessionID]
	if !ok {
		return fmt.Errorf("session %s not found", sessionID)
	}
	cmd := session.Command{Write: text}
	select {
	case b.commands <- cmd:
		return nil
	default:
		return fmt.Errorf("failed to send command to session %s", sessionID)
	}
}

func (l *Loop) Creature(creatureID model.CreatureID) (model.Creature, bool) {
	if l.world == nil {
		return model.Creature{}, false
	}
	return l.world.Creature(creatureID)
}

func (l *Loop) Player(playerID model.PlayerID) (model.Player, bool) {
	if l.world == nil {
		return model.Player{}, false
	}
	return l.world.Player(playerID)
}

func (l *Loop) SetCreatureStat(creatureID model.CreatureID, name string, val int) error {
	if l.world == nil {
		return fmt.Errorf("world is nil")
	}
	return l.world.SetCreatureStat(creatureID, name, val)
}

func (l *Loop) RecalculateAC(creatureID model.CreatureID) error {
	c, ok := l.Creature(creatureID)
	if !ok {
		return fmt.Errorf("creature %s not found", creatureID)
	}
	ac := computeAC(c, l)
	return l.SetCreatureStat(creatureID, "armor", ac)
}

func (l *Loop) RecalculateTHACO(creatureID model.CreatureID) error {
	c, ok := l.Creature(creatureID)
	if !ok {
		return fmt.Errorf("creature %s not found", creatureID)
	}
	thaco := computeTHACO(c, l)
	return l.SetCreatureStat(creatureID, "thaco", thaco)
}

func (l *Loop) UpdateCreatureTags(creatureID model.CreatureID, add, remove []string) (model.Creature, error) {
	if l.world == nil {
		return model.Creature{}, fmt.Errorf("world is nil")
	}
	return l.world.UpdateCreatureTags(creatureID, add, remove)
}

func (l *Loop) UpdatePlayerTags(playerID model.PlayerID, add, remove []string) (model.Player, error) {
	if l.world == nil {
		return model.Player{}, fmt.Errorf("world is nil")
	}
	return l.world.UpdatePlayerTags(playerID, add, remove)
}

func (l *Loop) UseCreatureCooldown(creatureID model.CreatureID, key string, nowUnix int64, intervalSeconds int64) (int64, bool, error) {
	if l.world == nil {
		return 0, false, fmt.Errorf("world is nil")
	}
	return l.world.UseCreatureCooldown(creatureID, key, nowUnix, intervalSeconds)
}

func (l *Loop) SetCreatureCooldown(creatureID model.CreatureID, key string, nowUnix int64, intervalSeconds int64) error {
	if l.world == nil {
		return fmt.Errorf("world is nil")
	}
	return l.world.SetCreatureCooldown(creatureID, key, nowUnix, intervalSeconds)
}

func (l *Loop) Room(roomID model.RoomID) (model.Room, bool) {
	if l.world == nil {
		return model.Room{}, false
	}
	return l.world.Room(roomID)
}

func (l *Loop) AllRoomIDs() []model.RoomID {
	if l.world == nil {
		return nil
	}
	return l.world.AllRoomIDs()
}

func (l *Loop) MovePlayerToRoom(playerID model.PlayerID, roomID model.RoomID) error {
	if l.world == nil {
		return fmt.Errorf("world is nil")
	}
	return l.world.MovePlayerToRoom(playerID, roomID)
}

func (l *Loop) BroadcastRoom(roomID model.RoomID, excludeSessionID session.ID, text string) error {
	return l.RoomBroadcast(context.Background(), roomID, excludeSessionID, text)
}

func (l *Loop) BroadcastAll(text string) error {
	ansi, _ := l.values[enginecmd.ContextANSIKey].(bool)
	bright, _ := l.values[enginecmd.ContextANSIBrightKey].(bool)
	rendered := textfmt.RenderLegacyColors(text, textfmt.Options{ANSI: ansi, Bright: bright})
	return l.Broadcast(context.Background(), session.Command{Write: rendered})
}

func (l *Loop) SetObjectProperty(objectID model.ObjectInstanceID, key string, value string) (model.ObjectInstance, error) {
	if l.world == nil {
		return model.ObjectInstance{}, fmt.Errorf("world is nil")
	}
	return l.world.SetObjectProperty(objectID, key, value)
}

func (l *Loop) Object(objectID model.ObjectInstanceID) (model.ObjectInstance, bool) {
	if l.world == nil {
		return model.ObjectInstance{}, false
	}
	return l.world.Object(objectID)
}

func (l *Loop) ObjectPrototype(id model.PrototypeID) (model.ObjectPrototype, bool) {
	if l.world == nil {
		return model.ObjectPrototype{}, false
	}
	return l.world.ObjectPrototype(id)
}

func (l *Loop) SavePlayer(playerID model.PlayerID) error {
	if l.world == nil {
		return nil
	}
	return l.world.SavePlayer(playerID)
}

func (l *Loop) PlayerDeath(playerID model.PlayerID, attackerID model.CreatureID) error {
	if l.world == nil {
		return nil
	}
	return l.world.PlayerDeath(playerID, attackerID)
}

func (l *Loop) GetEffectExpiration(creatureID model.CreatureID, tag string) (int64, bool) {
	if l.world != nil {
		return l.world.GetEffectExpiration(creatureID, tag)
	}
	l.mu.RLock()
	defer l.mu.RUnlock()
	m, ok := l.activeEffects[creatureID]
	if !ok {
		return 0, false
	}
	expires, ok := m[tag]
	return expires, ok
}

func (l *Loop) SetEffectExpiration(creatureID model.CreatureID, tag string, expires int64) {
	if l.world != nil {
		l.world.SetEffectExpiration(creatureID, tag, expires)
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	m, ok := l.activeEffects[creatureID]
	if !ok {
		m = map[string]int64{}
		l.activeEffects[creatureID] = m
	}
	m[tag] = expires
}

func (l *Loop) DeleteEffectExpiration(creatureID model.CreatureID, tag string) {
	if l.world != nil {
		l.world.DeleteEffectExpiration(creatureID, tag)
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	m, ok := l.activeEffects[creatureID]
	if ok {
		delete(m, tag)
		if len(m) == 0 {
			delete(l.activeEffects, creatureID)
		}
	}
}

func (l *Loop) SessionActor(sessionID session.ID) (model.CreatureID, model.PlayerID, bool) {
	l.mu.RLock()
	defer l.mu.RUnlock()
	b, ok := l.sessions[sessionID]
	if !ok || b.actorID == "" {
		return "", "", false
	}
	playerID := model.PlayerID(b.actorID)
	if l.world != nil {
		if p, ok := l.world.Player(playerID); ok && !p.CreatureID.IsZero() {
			return p.CreatureID, playerID, true
		}
	}
	return model.CreatureID(playerID), playerID, true
}

func (l *Loop) DispatchCommand(sessionID session.ID, playerID model.PlayerID, line string) error {
	l.mu.RLock()
	b, ok := l.sessions[sessionID]
	l.mu.RUnlock()
	if !ok {
		return fmt.Errorf("session not found: %s", sessionID)
	}

	commandCtx := l.newCommandContext(context.Background(), sessionID, string(playerID))
	wasAlive := l.hasLivingCreature(string(playerID))
	status, err := l.dispatcher.DispatchLine(commandCtx, line)
	l.finalizeUnexpectedPlayerDeath(string(playerID), wasAlive, status)
	return l.sendCommandResult(context.Background(), sessionID, b.commands, commandCtx, status, err)
}

type loopUpdateActiveWorld struct {
	l *Loop
	w *state.World
}

func (w *loopUpdateActiveWorld) DispatchCommand(sessionID session.ID, playerID model.PlayerID, line string) error {
	return w.l.DispatchCommand(sessionID, playerID, line)
}

// UpdateActiveMonsters is implemented in update_active.go
