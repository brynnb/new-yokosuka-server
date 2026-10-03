package httpapi

import (
	"context"
	"errors"
	"log"
	"net/http"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/protocol"
	"github.com/brynnb/new-yokosuka-server/internal/store"
	"github.com/brynnb/new-yokosuka-server/internal/worldstate"
)

func (h *AccountHandler) playMode(w http.ResponseWriter, r *http.Request, ctx context.Context, accountID, characterID int64, action string) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var body struct {
		Mode     string `json:"mode"`
		Revision int64  `json:"revision"`
	}
	if err := decodeBody(w, r, &body); err != nil || body.Revision < 0 ||
		(action == "play-mode" && body.Mode != store.StoryMode && body.Mode != store.FreeRoamMode) {
		writeError(w, http.StatusBadRequest, "invalid play mode request")
		return
	}
	if h.locationSynchronizer != nil {
		if err := h.locationSynchronizer.SyncAccountLocations(ctx, accountID); err != nil {
			writeError(w, http.StatusServiceUnavailable, "could not save your current position; retry")
			return
		}
	}
	var character store.Character
	var err error
	if action == "play-mode" {
		character, err = h.store.ChangePlayMode(ctx, accountID, characterID, body.Mode, body.Revision)
	} else {
		character, err = h.store.CompleteOpening(ctx, accountID, characterID, body.Revision)
	}
	if err != nil {
		switch {
		case errors.Is(err, store.ErrRevisionConflict):
			writeError(w, http.StatusConflict, "play mode changed in another session; reload")
		case errors.Is(err, store.ErrModeBusy):
			writeError(w, http.StatusConflict, err.Error())
		default:
			log.Printf("play mode change: %v", err)
			writeError(w, http.StatusServiceUnavailable, "play mode could not be saved; retry")
		}
		return
	}
	if action == "play-mode" {
		if runtime, ok := h.locationSynchronizer.(interface{ DisconnectOldMode(int64, int64, int64) }); ok {
			runtime.DisconnectOldMode(accountID, characterID, character.ModeRevision)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"character": character})
}

// Used before world loading, including after an intro before its WebSocket
// connects. Public /api/world-state must not replace a personal story clock.
func (h *AccountHandler) storyWorldState(character store.Character) any {
	if character.PlayMode != store.StoryMode {
		return nil
	}
	if runtime, ok := h.locationSynchronizer.(interface {
		PersonalWorldState(store.Character) protocol.WorldState
	}); ok {
		return runtime.PersonalWorldState(character)
	}
	return worldstate.NewPersonalClock(time.UnixMilli(character.StoryTimeMs)).Snapshot()
}
