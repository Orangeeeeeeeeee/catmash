package webvpn

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
	"time"
)

func TestCheckSessionAndLogout(t *testing.T) {
	var logoutCount atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			if _, err := r.Cookie("wv-session"); err != nil {
				http.Redirect(w, r, "/login", http.StatusFound)
				return
			}
			io.WriteString(w, `<html><body>个人信息</body></html>`)
		case "/logout":
			logoutCount.Add(1)
			http.SetCookie(w, &http.Cookie{Name: "wv-session", Value: "", Path: "/", MaxAge: -1})
			io.WriteString(w, "ok")
		case "/login":
			io.WriteString(w, `<html><body><form id="login"></form></body></html>`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()
	client, err := NewClient(ts.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	ok, err := client.CheckSession(ctx)
	if err != nil || ok {
		t.Fatalf("unauthenticated CheckSession ok=%v err=%v", ok, err)
	}
	u, err := url.Parse(ts.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	client.HTTPClient().Jar.SetCookies(u, []*http.Cookie{{Name: "wv-session", Value: "ok", Path: "/"}})
	ok, err = client.CheckSession(ctx)
	if err != nil || !ok {
		t.Fatalf("authenticated CheckSession ok=%v err=%v", ok, err)
	}
	if err := client.Logout(ctx); err != nil {
		t.Fatalf("Logout: %v", err)
	}
	ok, err = client.CheckSession(ctx)
	if err != nil || ok {
		t.Fatalf("post-logout CheckSession ok=%v err=%v", ok, err)
	}
	if logoutCount.Load() != 1 {
		t.Fatalf("logout count=%d", logoutCount.Load())
	}
}

func TestGatewayHTTPClientDoesNotFollowRedirect(t *testing.T) {
	var failedHits atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/http-18443/abc/wv/health":
			http.Redirect(w, r, "/wengine-vpn/failed", http.StatusFound)
		case "/wengine-vpn/failed":
			failedHits.Add(1)
			io.WriteString(w, "failed page")
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()
	client, err := NewClient(ts.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	resp, err := client.GatewayHTTPClient().Get(ts.URL + "/http-18443/abc/wv/health")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("status=%d want 302", resp.StatusCode)
	}
	if failedHits.Load() != 0 {
		t.Fatal("gateway client followed a redirect")
	}
}
