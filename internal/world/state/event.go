package state

import "github.com/0xc0de1ab/muhan/internal/world/model"

func (w *World) ShutdownSchedule() (ltime int64, interval int64) {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.shutdownLTime, w.shutdownInterval
}

func (w *World) LastShutdownUpdate() int64 {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.lastShutdownUpdate
}

func (w *World) SetLastShutdownUpdate(t int64) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.lastShutdownUpdate = t
}

func (w *World) GetLightTimer(creatureID model.CreatureID, key string) (int64, bool) {
	w.mu.RLock()
	defer w.mu.RUnlock()
	if m := w.lightTimers[creatureID]; m != nil {
		v, ok := m[key]
		return v, ok
	}
	return 0, false
}

func (w *World) SetLightTimer(creatureID model.CreatureID, key string, expires int64) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.lightTimers == nil {
		w.lightTimers = map[model.CreatureID]map[string]int64{}
	}
	m := w.lightTimers[creatureID]
	if m == nil {
		m = map[string]int64{}
		w.lightTimers[creatureID] = m
	}
	m[key] = expires
}

func (w *World) GetTrapState(roomID model.RoomID) TrapState {
	w.mu.RLock()
	defer w.mu.RUnlock()
	if w.trapStates == nil {
		return TrapState{}
	}
	return w.trapStates[roomID]
}

func (w *World) SetTrapState(roomID model.RoomID, st TrapState) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.trapStates == nil {
		w.trapStates = map[model.RoomID]TrapState{}
	}
	w.trapStates[roomID] = st
}
