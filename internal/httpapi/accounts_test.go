package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/brynnb/new-yokosuka-server/internal/ippolicy"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

func TestAuthenticationThrottleUsesValidatedVisitorIP(t *testing.T) {
	h := &AccountHandler{}
	proxy, _ := ippolicy.NewCloudflareProxy("172.64.0.0/13")
	handler := proxy.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !h.allowAuthAttempt(r) {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	for attempt := 0; attempt < 12; attempt++ {
		r := httptest.NewRequest("POST", "/api/auth/guest", nil)
		r.RemoteAddr = "127.0.0.1:1234"
		r.Header.Set("X-Forwarded-For", "172.64.192.1")
		client, want := "192.0.2.1", http.StatusNoContent
		if attempt == 10 {
			want = http.StatusTooManyRequests
		} else if attempt == 11 {
			client = "192.0.2.2"
		}
		r.Header.Set("CF-Connecting-IP", client)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("attempt %d: status %d, want %d", attempt, w.Code, want)
		}
	}
}

func TestAuthenticationResponseContainsAccountWithoutCharacters(t *testing.T) {
	handler := &AccountHandler{}
	response := handler.responseForAccount(store.Account{})
	if _, exists := response["account"]; !exists {
		t.Fatal("authentication response is missing account")
	}
	if _, exists := response["characters"]; exists {
		t.Fatal("authentication response must not contain characters")
	}
}

func TestCharacterNameValidationMessages(t *testing.T) {
	tests := []struct {
		name    string
		message string
	}{
		{"Al", "Name must be between 3 and 24 characters."},
		{"A_name", "Names may contain letters, one internal space, and one internal hyphen."},
		{"-dsf-s-fs-fs", "Names may contain letters, one internal space, and one internal hyphen."},
		{"Alex Van Dyke", "Names may contain letters, one internal space, and one internal hyphen."},
		{"Ryo", "That name is not allowed. Please choose another name."},
		{"Ine-san", "That name is not allowed. Please choose another name."},
		{"Ass", "That name is not allowed. Please choose another name."},
		{"Assumption", ""},
		{"Shitara", ""},
		{"Harasaki", ""},
		{"Avery Smith-Jones", ""},
	}
	for _, current := range tests {
		t.Run(current.name, func(t *testing.T) {
			if got := characterNameValidationError(current.name); got != current.message {
				t.Fatalf("validation error = %q, want %q", got, current.message)
			}
		})
	}
}
