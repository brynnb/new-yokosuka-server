package httpapi

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"net/netip"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/brynnb/new-yokosuka-server/internal/ippolicy"
)

const (
	cutsceneReviewWindow     = time.Minute
	cutsceneReviewPerIPLimit = 12
	cutsceneReviewTotalLimit = 120
	cutsceneReviewMaxComment = 2000
	cutsceneReviewMaxTimeMS  = 24 * 60 * 60 * 1000
)

var cutsceneReviewSceneID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$`)
var cutsceneReviewReviewerID = regexp.MustCompile(`^[a-f0-9]{8}-[a-f0-9]{4}-4[a-f0-9]{3}-[89ab][a-f0-9]{3}-[a-f0-9]{12}$`)

type CutsceneReviewFeedbackStore interface {
	SaveCutsceneReviewFeedback(context.Context, string, int, string, []byte, string, string) (int64, error)
	SoftDeleteCutsceneReviewFeedback(context.Context, int64, []byte) (bool, error)
}

type CutsceneReviewHandler struct {
	store CutsceneReviewFeedbackStore
	now   func() time.Time

	mu          sync.Mutex
	windowStart time.Time
	total       int
	byIP        map[string]int
}

func NewCutsceneReviewHandler(database CutsceneReviewFeedbackStore) *CutsceneReviewHandler {
	return &CutsceneReviewHandler{store: database, now: time.Now}
}

func (h *CutsceneReviewHandler) allow(ip string) bool {
	// Consolidate IPv6 privacy addresses under one network for throttling.
	if addr, err := netip.ParseAddr(ip); err == nil && addr.Is6() {
		ip = netip.PrefixFrom(addr, 64).Masked().String()
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	now := h.now()
	if h.byIP == nil || now.Sub(h.windowStart) >= cutsceneReviewWindow {
		h.windowStart = now
		h.byIP = make(map[string]int)
		h.total = 0
	}
	// The aggregate bound also caps the number of in-memory keys per window.
	if h.total >= cutsceneReviewTotalLimit || h.byIP[ip] >= cutsceneReviewPerIPLimit {
		return false
	}
	h.byIP[ip]++
	h.total++
	return true
}

func (h *CutsceneReviewHandler) ServeHTTP(response http.ResponseWriter, request *http.Request) {
	response.Header().Set("Cache-Control", "no-store")
	if request.Method != http.MethodPost && request.Method != http.MethodDelete {
		response.Header().Set("Allow", "POST, DELETE")
		writeError(response, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	mediaType, _, err := mime.ParseMediaType(request.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		writeError(response, http.StatusUnsupportedMediaType, "use application/json")
		return
	}
	ip := ippolicy.RemoteIP(request)
	if !h.allow(ip) {
		response.Header().Set("Retry-After", "60")
		writeError(response, http.StatusTooManyRequests, "too many comments; try again in a moment")
		return
	}

	controller := http.NewResponseController(response)
	_ = controller.SetReadDeadline(time.Now().Add(requestTimeout))
	defer controller.SetReadDeadline(time.Time{})
	decoder := json.NewDecoder(http.MaxBytesReader(response, request.Body, 16*1024))
	decoder.DisallowUnknownFields()
	if request.Method == http.MethodDelete {
		h.deleteFeedback(response, request, decoder)
		return
	}
	var body struct {
		SceneID    string `json:"sceneId"`
		PositionMS *int   `json:"positionMs"`
		Comment    string `json:"comment"`
		ReviewerID string `json:"reviewerId"`
	}
	if err := decoder.Decode(&body); err != nil || decoder.Decode(new(any)) != io.EOF {
		writeError(response, http.StatusBadRequest, "invalid JSON body")
		return
	}
	comment := strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(body.Comment, "\r\n", "\n"), "\r", "\n"))
	if !cutsceneReviewSceneID.MatchString(body.SceneID) || body.PositionMS == nil ||
		*body.PositionMS < 0 || *body.PositionMS > cutsceneReviewMaxTimeMS || !validCutsceneReviewComment(comment) {
		writeError(response, http.StatusUnprocessableEntity, "provide a scene ID, a playback timestamp, and a comment of 1–2000 characters")
		return
	}
	// Older clients can still submit without a reviewer ID. It is a
	// moderation hint, never proof that the client owns a comment.
	if body.ReviewerID != "" && !cutsceneReviewReviewerID.MatchString(body.ReviewerID) {
		writeError(response, http.StatusUnprocessableEntity, "invalid reviewer ID")
		return
	}
	clientIP := ""
	if addr, err := netip.ParseAddr(ip); err == nil {
		clientIP = addr.WithZone("").Unmap().String()
	}

	ctx, cancel := context.WithTimeout(request.Context(), requestTimeout)
	defer cancel()
	// Anonymous reviewers prove ownership with a per-comment secret. Only its
	// digest is stored on the server; a receipt ID alone grants no access.
	var token [32]byte
	if _, err := rand.Read(token[:]); err != nil {
		writeError(response, http.StatusServiceUnavailable, "could not save feedback; please try again")
		return
	}
	digest := sha256.Sum256(token[:])
	id, err := h.store.SaveCutsceneReviewFeedback(ctx, body.SceneID, *body.PositionMS, comment, digest[:], body.ReviewerID, clientIP)
	if err != nil {
		writeError(response, http.StatusServiceUnavailable, "could not save feedback; please try again")
		return
	}
	writeJSON(response, http.StatusCreated, struct {
		ID          int64  `json:"id"`
		DeleteToken string `json:"deleteToken"`
	}{ID: id, DeleteToken: hex.EncodeToString(token[:])})
}

func (h *CutsceneReviewHandler) deleteFeedback(response http.ResponseWriter, request *http.Request, decoder *json.Decoder) {
	var body struct {
		ID          int64  `json:"id"`
		DeleteToken string `json:"deleteToken"`
	}
	if err := decoder.Decode(&body); err != nil || decoder.Decode(new(any)) != io.EOF {
		writeError(response, http.StatusBadRequest, "invalid JSON body")
		return
	}
	token, err := hex.DecodeString(body.DeleteToken)
	if body.ID <= 0 || err != nil || len(token) != 32 {
		writeError(response, http.StatusUnprocessableEntity, "provide a receipt ID and deletion token")
		return
	}
	digest := sha256.Sum256(token)
	ctx, cancel := context.WithTimeout(request.Context(), requestTimeout)
	defer cancel()
	found, err := h.store.SoftDeleteCutsceneReviewFeedback(ctx, body.ID, digest[:])
	if err != nil {
		writeError(response, http.StatusServiceUnavailable, "could not delete feedback; please try again")
		return
	}
	if !found {
		writeError(response, http.StatusNotFound, "comment not found or deletion not authorized")
		return
	}
	response.WriteHeader(http.StatusNoContent)
}

func validCutsceneReviewComment(comment string) bool {
	count := 0
	for _, char := range comment {
		count++
		if count > cutsceneReviewMaxComment || unicode.IsControl(char) && char != '\n' && char != '\t' {
			return false
		}
	}
	return count > 0
}
