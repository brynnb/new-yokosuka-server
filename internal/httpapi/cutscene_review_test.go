package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type savedCutsceneComment struct {
	sceneID  string
	position int
	comment  string
	reviewer string
	ip       string
}

type fakeCutsceneReviewStore struct {
	saved   []savedCutsceneComment
	err     error
	hash    []byte
	deleted bool
}

func (s *fakeCutsceneReviewStore) SaveCutsceneReviewFeedback(_ context.Context, sceneID string, position int, comment string, hash []byte, reviewer, ip string) (int64, error) {
	s.saved = append(s.saved, savedCutsceneComment{sceneID, position, comment, reviewer, ip})
	s.hash = hash
	return 42, s.err
}

func (s *fakeCutsceneReviewStore) SoftDeleteCutsceneReviewFeedback(_ context.Context, id int64, hash []byte) (bool, error) {
	if id != 42 || !bytes.Equal(s.hash, hash) {
		return false, nil
	}
	s.deleted = true
	return true, nil
}

const cutsceneReviewValidBody = `{"sceneId":"review:s1.tatq.first-visit","positionMs":0,"comment":"  Japanese 日本語\r\n<literal>  "}`

func cutsceneReviewRequest(h *CutsceneReviewHandler, method, mimeType, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "/api/cutscene-review/feedback", strings.NewReader(body))
	r.Header.Set("Content-Type", mimeType)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestCutsceneReviewFeedbackCreatesAnonymousPrivateComment(t *testing.T) {
	db := &fakeCutsceneReviewStore{}
	h := NewCutsceneReviewHandler(db)
	w := cutsceneReviewRequest(h, http.MethodPost, "application/json; charset=utf-8", cutsceneReviewValidBody)
	var receipt struct {
		ID          int64  `json:"id"`
		DeleteToken string `json:"deleteToken"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &receipt); w.Code != http.StatusCreated || err != nil || receipt.ID != 42 {
		t.Fatalf("response = %d: %s", w.Code, w.Body.String())
	}
	token, err := hex.DecodeString(receipt.DeleteToken)
	digest := sha256.Sum256(token)
	if err != nil || len(token) != 32 || !bytes.Equal(db.hash, digest[:]) {
		t.Fatal("the database must receive the digest of the comment's deletion token")
	}
	want := savedCutsceneComment{"review:s1.tatq.first-visit", 0, "Japanese 日本語\n<literal>", "", "192.0.2.1"}
	if w.Header().Get("Cache-Control") != "no-store" || len(db.saved) != 1 || db.saved[0] != want {
		t.Fatalf("cache header=%v saved=%#v; want one private comment %#v", w.Header(), db.saved, want)
	}
	w = cutsceneReviewRequest(h, http.MethodGet, "", "")
	if w.Code != http.StatusMethodNotAllowed || w.Header().Get("Allow") != "POST, DELETE" {
		t.Fatalf("unexpected public list response: %d", w.Code)
	}
	for _, tc := range []struct {
		id     int64
		token  string
		status int
	}{
		{42, "", http.StatusUnprocessableEntity},
		{42, strings.Repeat("0", 64), http.StatusNotFound},
		{43, receipt.DeleteToken, http.StatusNotFound},
		{42, receipt.DeleteToken, http.StatusNoContent},
		{42, receipt.DeleteToken, http.StatusNoContent},
	} {
		body, _ := json.Marshal(map[string]any{"id": tc.id, "deleteToken": tc.token})
		w := cutsceneReviewRequest(h, http.MethodDelete, "application/json", string(body))
		if w.Code != tc.status || db.deleted != (tc.status == http.StatusNoContent) {
			t.Fatalf("delete response = %d, deleted = %v; want %d", w.Code, db.deleted, tc.status)
		}
	}
}

func TestCutsceneReviewFeedbackStoresReviewerAndTrustedIPPrivately(t *testing.T) {
	const reviewer = "12345678-1234-4abc-8def-123456789abc"
	for _, tc := range []struct{ peer, forwarded, want string }{
		{"127.0.0.1:1234", "2001:db8::1", "2001:db8::1"},
		{"192.0.2.1:1234", "203.0.113.10", "192.0.2.1"},
		{"127.0.0.1:1234", "203.0.113.10, 203.0.113.20", "127.0.0.1"},
	} {
		db := &fakeCutsceneReviewStore{}
		body := strings.TrimSuffix(cutsceneReviewValidBody, "}") + `,"reviewerId":"` + reviewer + `"}`
		r := httptest.NewRequest(http.MethodPost, "/api/cutscene-review/feedback", strings.NewReader(body))
		r.RemoteAddr = tc.peer
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Forwarded-For", tc.forwarded)
		w := httptest.NewRecorder()
		NewCutsceneReviewHandler(db).ServeHTTP(w, r)
		if w.Code != http.StatusCreated || len(db.saved) != 1 || db.saved[0].ip != tc.want || db.saved[0].reviewer != reviewer {
			t.Fatalf("peer %s: status=%d, stored=%+v", tc.peer, w.Code, db.saved)
		}
		if strings.Contains(w.Body.String(), reviewer) || strings.Contains(w.Body.String(), tc.want) {
			t.Fatal("moderation metadata unexpectedly returned in receipt")
		}
	}
}

func TestCutsceneReviewFeedbackValidatesPayloadBeforeStore(t *testing.T) {
	jsonComment := func(comment string) string {
		data, _ := json.Marshal(map[string]any{"sceneId": "S1-000", "positionMs": 5000, "comment": comment})
		return string(data)
	}
	for _, tc := range []struct {
		name, mime, body string
		status           int
	}{
		{"plain posting", "text/plain", cutsceneReviewValidBody, 415},
		{"extra object", "application/json", cutsceneReviewValidBody + ` {}`, 400},
		{"extra key", "application/json", `{"sceneId":"S1-000","positionMs":0,"comment":"Hi","reviewer":"no"}`, 400},
		{"client supplies IP", "application/json", `{"sceneId":"S1-000","positionMs":0,"comment":"Hi","clientIp":"192.0.2.10"}`, 400},
		{"bad reviewer", "application/json", `{"sceneId":"S1-000","positionMs":0,"comment":"Hi","reviewerId":"arbitrary"}`, 422},
		{"size", "application/json", jsonComment(strings.Repeat("a", 17000)), 400},
		{"fractional timestamp", "application/json", `{"sceneId":"S1-000","positionMs":1.5,"comment":"Hi"}`, 400},
		{"missing timestamp", "application/json", `{"sceneId":"S1-000","comment":"Hi"}`, 422},
		{"negative timestamp", "application/json", `{"sceneId":"S1-000","positionMs":-1,"comment":"Hi"}`, 422},
		{"unreasonable timestamp", "application/json", `{"sceneId":"S1-000","positionMs":99999999,"comment":"Hi"}`, 422},
		{"bad scene ID", "application/json", `{"sceneId":"../private","positionMs":1,"comment":"Hi"}`, 422},
		{"empty comment", "application/json", jsonComment(" \n\t "), 422},
		{"control character", "application/json", jsonComment("no\x00thanks"), 422},
		{"too many characters", "application/json", jsonComment(strings.Repeat("界", 2001)), 422},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := &fakeCutsceneReviewStore{}
			w := cutsceneReviewRequest(NewCutsceneReviewHandler(db), http.MethodPost, tc.mime, tc.body)
			if w.Code != tc.status || len(db.saved) != 0 {
				t.Fatalf("response = %d: %s; saved = %d", w.Code, w.Body.String(), len(db.saved))
			}
		})
	}
}

func TestCutsceneReviewFeedbackBoundsTrafficAndRecovers(t *testing.T) {
	db := &fakeCutsceneReviewStore{}
	h := NewCutsceneReviewHandler(db)
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	h.now = func() time.Time { return now }
	for attempt := 0; attempt < cutsceneReviewPerIPLimit; attempt++ {
		w := cutsceneReviewRequest(h, http.MethodPost, "application/json", cutsceneReviewValidBody)
		if w.Code != http.StatusCreated {
			t.Fatalf("attempt %d = %d", attempt, w.Code)
		}
	}
	if w := cutsceneReviewRequest(h, http.MethodPost, "application/json", cutsceneReviewValidBody); w.Code != http.StatusTooManyRequests || w.Header().Get("Retry-After") != "60" {
		t.Fatalf("limited response = %d: %s", w.Code, w.Body.String())
	}
	if len(db.saved) != cutsceneReviewPerIPLimit {
		t.Fatalf("rate-limited writes reached the database: %d", len(db.saved))
	}
	for i := 0; i < cutsceneReviewTotalLimit-cutsceneReviewPerIPLimit; i++ {
		if !h.allow(string(rune(i))) {
			t.Fatalf("aggregate limit reached too early at %d", i)
		}
	}
	if h.allow("203.0.113.2") || len(h.byIP) > cutsceneReviewTotalLimit {
		t.Fatal("aggregate request cap did not bound throttle memory")
	}
	now = now.Add(time.Minute)
	if w := cutsceneReviewRequest(h, http.MethodPost, "application/json", cutsceneReviewValidBody); w.Code != http.StatusCreated || len(h.byIP) != 1 {
		t.Fatalf("new window response = %d: %s", w.Code, w.Body.String())
	}
}

func TestCutsceneReviewFeedbackDoesNotExposeDatabaseError(t *testing.T) {
	db := &fakeCutsceneReviewStore{err: errors.New("internal failure detail")}
	w := cutsceneReviewRequest(NewCutsceneReviewHandler(db), http.MethodPost, "application/json", cutsceneReviewValidBody)
	if w.Code != http.StatusServiceUnavailable || strings.Contains(w.Body.String(), "internal failure detail") {
		t.Fatalf("database error response = %d: %s", w.Code, w.Body.String())
	}
}
