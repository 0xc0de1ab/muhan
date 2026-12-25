package state

import (
	"fmt"
	"log/slog"
	"time"
)

// MarkBoardDirty marks a board (by its legacy dir name) as having runtime post changes
// (new post or delete toggle). Used for Package C JSON sidecar dirty flush.
func (w *World) MarkBoardDirty(boardDir string) {
	if w == nil || boardDir == "" {
		return
	}
	w.dirtyMu.Lock()
	if w.boardDirty == nil {
		w.boardDirty = make(map[string]int64)
	}
	if w.boardDirtySeq == nil {
		w.boardDirtySeq = make(map[string]uint64)
	}
	w.nextDirtySeq++
	w.boardDirty[boardDir] = time.Now().Unix()
	w.boardDirtySeq[boardDir] = w.nextDirtySeq
	w.dirtyMu.Unlock()
}

// QueueBoardSave enqueues board posts / family news sidecar save (C Package).
// Non-blocking best effort; falls back to direct SaveBoardPosts (family requires direct SaveFamilyNews from site with content).
func (w *World) QueueBoardSave(boardDir string, familyID int) {
	if w == nil {
		return
	}
	w.saveQueueMu.RLock()
	ch := w.saveQueue
	closed := w.saveClosed
	if !closed && ch != nil {
		select {
		case ch <- saveRequest{boardDir: boardDir, familyID: familyID}:
			w.saveQueueMu.RUnlock()
			return
		default:
			w.saveQueueMu.RUnlock()
			slog.Warn(fmt.Sprintf("[PERSIST] WARN QueueBoardSave fallback sync (queue full) for board=%s fam=%d", boardDir, familyID))
		}
	} else {
		w.saveQueueMu.RUnlock()
	}

	if boardDir != "" {
		if err := w.SaveBoardPosts(boardDir); err != nil {
			slog.Error(fmt.Sprintf("[PERSIST] ERROR fallback SaveBoardPosts %s: %v", boardDir, err))
		}
	}
	if familyID > 0 {
		w.syncVerifyFamilyNewsSaved(familyID)
	}
}
