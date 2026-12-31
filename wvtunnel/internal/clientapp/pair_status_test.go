package clientapp

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gzvpn/internal/tunnel"
)

func TestQueryPairStatusClassification(t *testing.T) {
	tests := []struct {
		name          string
		status        int
		body          string
		wantRetryable bool
		wantRetry     time.Duration
		check         func(t *testing.T, reply pairStatusReply, retryable bool, retry time.Duration, err error)
	}{
		{
			name:   "approved",
			status: http.StatusOK,
			body:   `{"approved":true,"token":"abcdefghijklmnop","virtual_ip":"10.200.0.9/24","pair_hint":"abcd1234"}`,
			check: func(t *testing.T, reply pairStatusReply, _ bool, _ time.Duration, err error) {
				if err != nil || !reply.Approved || reply.Token != "abcdefghijklmnop" || reply.VirtualIP != "10.200.0.9/24" || reply.PairHint != "abcd1234" {
					t.Fatalf("reply=%+v err=%v", reply, err)
				}
			},
		},
		{
			name:   "claim expired keeps waiting with hint",
			status: http.StatusGone,
			body:   `{"error":"pair_claim_expired","pair_hint":"hint1234"}`,
			check: func(t *testing.T, reply pairStatusReply, retryable bool, _ time.Duration, err error) {
				if err != nil || !reply.Expired || reply.PairHint != "hint1234" || retryable {
					t.Fatalf("reply=%+v retryable=%v err=%v", reply, retryable, err)
				}
			},
		},
		{
			name:          "pair code conflict is retryable",
			status:        http.StatusConflict,
			body:          `{"error":"pair_code_conflict"}`,
			wantRetryable: true,
			check: func(t *testing.T, _ pairStatusReply, retryable bool, _ time.Duration, err error) {
				if !errors.Is(err, errPairCodeConflict) || !retryable {
					t.Fatalf("err=%v retryable=%v", err, retryable)
				}
			},
		},
		{
			name:   "already paired is terminal with message",
			status: http.StatusConflict,
			body:   `{"error":"already_paired","message":"该设备已配对但配对码不匹配，请在路由器上重新批准或删除设备后重试"}`,
			check: func(t *testing.T, _ pairStatusReply, retryable bool, _ time.Duration, err error) {
				if !errors.Is(err, errPairAlreadyPaired) || retryable || !strings.Contains(err.Error(), "重新批准") {
					t.Fatalf("err=%v retryable=%v", err, retryable)
				}
			},
		},
		{
			name:          "429 with Retry-After is retryable",
			status:        http.StatusTooManyRequests,
			body:          `{"error":"rate_limited"}`,
			wantRetryable: true,
			wantRetry:     7 * time.Second,
			check: func(t *testing.T, _ pairStatusReply, retryable bool, retry time.Duration, err error) {
				if err == nil || !retryable || retry != 7*time.Second {
					t.Fatalf("err=%v retryable=%v retry=%v", err, retryable, retry)
				}
			},
		},
		{
			name:   "401 session expired is terminal",
			status: http.StatusUnauthorized,
			body:   `{"error":"unauthorized"}`,
			check: func(t *testing.T, _ pairStatusReply, retryable bool, _ time.Duration, err error) {
				if err == nil || retryable || !strings.Contains(err.Error(), "重新登录") {
					t.Fatalf("err=%v retryable=%v", err, retryable)
				}
			},
		},
		{
			name:          "404 during router restart is retryable",
			status:        http.StatusNotFound,
			body:          `not found`,
			wantRetryable: true,
			check: func(t *testing.T, _ pairStatusReply, retryable bool, _ time.Duration, err error) {
				if err == nil || !retryable {
					t.Fatalf("err=%v retryable=%v", err, retryable)
				}
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tc.status == http.StatusTooManyRequests {
					w.Header().Set("Retry-After", "7")
				}
				w.WriteHeader(tc.status)
				io.WriteString(w, tc.body)
			}))
			defer hs.Close()
			reply, retryable, retry, err := queryPairStatus(context.Background(), hs.Client(), hs.URL, strings.Repeat("a", 32))
			if tc.check != nil {
				tc.check(t, reply, retryable, retry, err)
			}
			if err == nil && retryable != tc.wantRetryable {
				t.Fatalf("retryable=%v want %v", retryable, tc.wantRetryable)
			}
			if tc.wantRetry != 0 && retry != tc.wantRetry {
				t.Fatalf("retryAfter=%v want %v", retry, tc.wantRetry)
			}
		})
	}
}

func TestWaitForPairingUsesStableCodeAndLogsHint(t *testing.T) {
	var codes []string
	requests := 0
	hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("id") != "win11" {
			http.Error(w, "bad id", http.StatusBadRequest)
			return
		}
		codes = append(codes, r.Header.Get(tunnel.HeaderPairCode))
		requests++
		if requests < 3 {
			io.WriteString(w, `{"approved":false,"pair_hint":"hint1234"}`)
			return
		}
		io.WriteString(w, `{"approved":true,"token":"abcdefghijklmnop","virtual_ip":"10.200.0.9/24","pair_hint":"hint1234"}`)
	}))
	defer hs.Close()
	var logBuf bytes.Buffer
	logger := log.New(&logBuf, "", 0)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	token, vip, err := waitForPairing(ctx, hs.Client(), hs.URL+"/wv/", "win11", time.Millisecond, 2*time.Second, logger)
	if err != nil || token != "abcdefghijklmnop" || vip != "10.200.0.9/24" {
		t.Fatalf("token=%q vip=%q err=%v", token, vip, err)
	}
	if len(codes) != 3 {
		t.Fatalf("pair requests=%d want 3", len(codes))
	}
	for i, code := range codes {
		if len(code) < 32 {
			t.Fatalf("request %d pair code=%q too short", i, code)
		}
		if code != codes[0] {
			t.Fatalf("request %d pair code changed: %q vs %q", i, code, codes[0])
		}
	}
	logged := logBuf.String()
	for _, want := range []string{"pair_hint=hint1234", "win11", "核对"} {
		if !strings.Contains(logged, want) {
			t.Fatalf("pairing log missing %q: %s", want, logged)
		}
	}
}

func TestWaitForPairingContinuesAfter410(t *testing.T) {
	requests := 0
	hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if requests == 1 {
			w.WriteHeader(http.StatusGone)
			io.WriteString(w, `{"error":"pair_claim_expired","pair_hint":"deadbeef"}`)
			return
		}
		io.WriteString(w, `{"approved":true,"token":"abcdefghijklmnop","virtual_ip":"10.200.0.9/24","pair_hint":"deadbeef"}`)
	}))
	defer hs.Close()
	var logBuf bytes.Buffer
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	token, _, err := waitForPairing(ctx, hs.Client(), hs.URL+"/wv/", "win11", time.Millisecond, 2*time.Second, log.New(&logBuf, "", 0))
	if err != nil || token != "abcdefghijklmnop" {
		t.Fatalf("token=%q err=%v", token, err)
	}
	if requests != 2 {
		t.Fatalf("requests=%d want 2 (410 then approved)", requests)
	}
	logged := logBuf.String()
	for _, want := range []string{"配对请求已过期", "deadbeef"} {
		if !strings.Contains(logged, want) {
			t.Fatalf("log missing %q: %s", want, logged)
		}
	}
}

func TestWaitForPairingKeepsCodeOnConflict(t *testing.T) {
	var codes []string
	var logBuf bytes.Buffer
	hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		codes = append(codes, r.Header.Get(tunnel.HeaderPairCode))
		if len(codes) == 1 {
			w.WriteHeader(http.StatusConflict)
			io.WriteString(w, `{"error":"pair_code_conflict"}`)
			return
		}
		io.WriteString(w, `{"approved":true,"token":"abcdefghijklmnop","virtual_ip":"10.200.0.9/24"}`)
	}))
	defer hs.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	token, _, err := waitForPairing(ctx, hs.Client(), hs.URL+"/wv/", "win11", time.Millisecond, 2*time.Second, log.New(&logBuf, "", 0))
	if err != nil || token != "abcdefghijklmnop" {
		t.Fatalf("token=%q err=%v", token, err)
	}
	if len(codes) != 2 || len(codes[0]) < 32 || len(codes[1]) < 32 {
		t.Fatalf("codes=%v", codes)
	}
	if codes[0] != codes[1] {
		t.Fatalf("pair code must stay the same after pair_code_conflict: %q -> %q", codes[0], codes[1])
	}
	logged := logBuf.String()
	for _, want := range []string{"另一个配对请求占用", "保持配对码"} {
		if !strings.Contains(logged, want) {
			t.Fatalf("conflict log missing %q: %s", want, logged)
		}
	}
}

func TestWaitForPairingRecoversAfterPendingExpires(t *testing.T) {
	var codes []string
	hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		codes = append(codes, r.Header.Get(tunnel.HeaderPairCode))
		if len(codes) <= 2 {
			// 旧 pending 仍占用该设备 ID。
			w.WriteHeader(http.StatusConflict)
			io.WriteString(w, `{"error":"pair_code_conflict","message":"该设备 ID 正被另一个配对请求占用，请稍后重试"}`)
			return
		}
		// 旧 pending 过期后，同一个 pairCode 的请求被自动接受并获批。
		io.WriteString(w, `{"approved":true,"token":"abcdefghijklmnop","virtual_ip":"10.200.0.9/24","pair_hint":"abcd1234"}`)
	}))
	defer hs.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	token, vip, err := waitForPairing(ctx, hs.Client(), hs.URL+"/wv/", "win11", time.Millisecond, 2*time.Second, log.New(io.Discard, "", 0))
	if err != nil || token != "abcdefghijklmnop" || vip != "10.200.0.9/24" {
		t.Fatalf("token=%q vip=%q err=%v", token, vip, err)
	}
	if len(codes) != 3 {
		t.Fatalf("requests=%d want 3", len(codes))
	}
	for i := range codes {
		if codes[i] != codes[0] {
			t.Fatalf("pair code changed at request %d: %q vs %q", i, codes[i], codes[0])
		}
	}
}

func TestWaitForPairingConflictTimeout(t *testing.T) {
	var codes []string
	hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		codes = append(codes, r.Header.Get(tunnel.HeaderPairCode))
		w.WriteHeader(http.StatusConflict)
		io.WriteString(w, `{"error":"pair_code_conflict"}`)
	}))
	defer hs.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_, _, err := waitForPairing(ctx, hs.Client(), hs.URL+"/wv/", "win11", 5*time.Millisecond, 120*time.Millisecond, log.New(io.Discard, "", 0))
	if err == nil {
		t.Fatal("persistent pair_code_conflict must eventually time out")
	}
	if !strings.Contains(err.Error(), "等待路由器审批超时") || !strings.Contains(err.Error(), "占用") {
		t.Fatalf("timeout error should report the conflict condition: %v", err)
	}
	if len(codes) < 2 {
		t.Fatalf("requests=%d want >=2 retries before timeout", len(codes))
	}
	for i := range codes {
		if codes[i] != codes[0] {
			t.Fatalf("pair code changed at request %d: %q vs %q", i, codes[i], codes[0])
		}
	}
}

func TestWaitForPairingStopsOnAlreadyPaired(t *testing.T) {
	requests := 0
	hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		w.WriteHeader(http.StatusConflict)
		io.WriteString(w, `{"error":"already_paired","message":"该设备已配对但配对码不匹配，请在路由器上重新批准或删除设备后重试"}`)
	}))
	defer hs.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	start := time.Now()
	_, _, err := waitForPairing(ctx, hs.Client(), hs.URL+"/wv/", "win11", time.Millisecond, 2*time.Second, log.New(io.Discard, "", 0))
	if err == nil || !strings.Contains(err.Error(), "重新批准") {
		t.Fatalf("err=%v", err)
	}
	if requests != 1 {
		t.Fatalf("requests=%d want 1 (already_paired must not be polled again)", requests)
	}
	if time.Since(start) > time.Second {
		t.Fatal("already_paired should return immediately, not wait for timeout")
	}
}
