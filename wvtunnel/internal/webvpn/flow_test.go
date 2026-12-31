package webvpn

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
)

type fakePrompter struct {
	mu      sync.Mutex
	captcha []string
	lastMsg []string
	confirm bool
}

func (p *fakePrompter) Captcha(_ context.Context, _ []byte, lastMessage string) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.captcha = append(p.captcha, "abcd")
	p.lastMsg = append(p.lastMsg, lastMessage)
	return "abcd", nil
}

func (p *fakePrompter) ConfirmLogin(context.Context, string) (bool, error) {
	return p.confirm, nil
}

func newFakeWebVPN(t *testing.T) (*httptest.Server, *int) {
	t.Helper()
	var mu sync.Mutex
	loginCount := 0
	confirmed := 0
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/login":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = io.WriteString(w, `<input type="hidden" name="_csrf" value="csrf-1"><input type="hidden" name="captcha_id" value="cap-1"><input type="hidden" name="needCaptcha" value="false">`)
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/captcha/"):
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write([]byte("fake-png"))
		case r.Method == http.MethodPost && r.URL.Path == "/do-login":
			_ = r.ParseForm()
			loginCount++
			if r.PostForm.Get("captcha") == "" {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"success": false, "error": "INVALID_ACCOUNT",
					"message": "[local]:用户名或密码错误；还剩4次机会",
				})
				return
			}
			if r.PostForm.Get("captcha") != "abcd" || r.PostForm.Get("username") != "u1" {
				t.Errorf("unexpected form: %v", r.PostForm)
				http.Error(w, "bad form", http.StatusBadRequest)
				return
			}
			if !strings.HasPrefix(r.PostForm.Get("password"), "77726476706e6973617765736f6d6521") {
				t.Errorf("password was not encrypted: %q", r.PostForm.Get("password"))
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "url": "/"})
		case r.Method == http.MethodPost && r.URL.Path == "/do-confirm-login":
			confirmed++
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "url": "/"})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(ts.Close)
	return ts, &loginCount
}

func TestLoginInteractiveRetriesWithCaptcha(t *testing.T) {
	ts, _ := newFakeWebVPN(t)
	client, err := NewClient(ts.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	p := &fakePrompter{}
	if err := client.LoginInteractive(context.Background(), "u1", "Test@123", p); err != nil {
		t.Fatal(err)
	}
	if len(p.captcha) != 1 || len(p.lastMsg) != 1 {
		t.Fatalf("prompter calls: captcha=%d lastMsg=%d", len(p.captcha), len(p.lastMsg))
	}
	if p.lastMsg[0] != "用户名或密码错误；还剩4次机会" {
		t.Fatalf("last message = %q", p.lastMsg[0])
	}
}

func TestLoginInteractiveConfirmLogin(t *testing.T) {
	var mu sync.Mutex
	confirmSeen := false
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/login":
			_, _ = io.WriteString(w, `<input type="hidden" name="_csrf" value="csrf-1"><input type="hidden" name="captcha_id" value="cap-1">`)
		case r.Method == http.MethodPost && r.URL.Path == "/do-login":
			_ = r.ParseForm()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": false, "error": "NEED_CONFIRM", "message": "[local]:该账号已经登录",
			})
		case r.Method == http.MethodPost && r.URL.Path == "/do-confirm-login":
			confirmSeen = true
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "url": "/"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()
	client, err := NewClient(ts.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	p := &fakePrompter{confirm: true}
	if err := client.LoginInteractive(context.Background(), "u1", "Test@123", p); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if !confirmSeen {
		t.Fatal("confirm endpoint was not called")
	}
}

var _ = url.Values{}
