package tunnel

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gzvpn/internal/proto"
)

func TestHealthReturnsOnlyOK(t *testing.T) {
	_, _, hs := newTestServer(t)
	resp, err := http.Get(hs.URL + PathHealth)
	if err != nil {
		t.Fatalf("health request: %v", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(body)); got != `{"ok":true}` {
		t.Fatalf("health body=%q want {\"ok\":true}", got)
	}
}

func signedConfigGet(t *testing.T, baseURL, clientID, token string) *http.Response {
	t.Helper()
	headers, err := proto.NewSignedHeaders(proto.MacKey(token), http.MethodGet, PathConfig, nil, time.Now())
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	req, err := http.NewRequest(http.MethodGet, baseURL+PathConfig, nil)
	if err != nil {
		t.Fatal(err)
	}
	for k, values := range headers {
		for _, v := range values {
			req.Header.Add(k, v)
		}
	}
	req.Header.Set(HeaderClient, clientID)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("config request: %v", err)
	}
	return resp
}

func signedConfigRequest(t *testing.T, baseURL, clientID, token string) *http.Request {
	t.Helper()
	headers, err := proto.NewSignedHeaders(proto.MacKey(token), http.MethodGet, PathConfig, nil, time.Now())
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	req, err := http.NewRequest(http.MethodGet, baseURL+PathConfig, nil)
	if err != nil {
		t.Fatal(err)
	}
	for k, values := range headers {
		for _, v := range values {
			req.Header.Add(k, v)
		}
	}
	req.Header.Set(HeaderClient, clientID)
	return req
}

func TestReplayQuotaReturns429OnlyToOffendingClient(t *testing.T) {
	_, _, hs := newTestServer(t)
	// alice is in the test server config; build a second client into the
	// direct replay table below for isolation and use the HTTP path for
	// alice's 429.
	firstReq := signedConfigRequest(t, hs.URL, "alice", testToken)
	firstResp, err := http.DefaultClient.Do(firstReq)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, firstResp.Body)
	firstResp.Body.Close()
	if firstResp.StatusCode != http.StatusOK {
		t.Fatalf("request 0 status=%d want 200", firstResp.StatusCode)
	}
	for i := 1; i < maxReplayPerClient; i++ {
		resp := signedConfigGet(t, hs.URL, "alice", testToken)
		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("request %d status=%d want 200", i, resp.StatusCode)
		}
	}
	resp := signedConfigGet(t, hs.URL, "alice", testToken)
	_, _ = io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("over-quota status=%d want 429", resp.StatusCode)
	}
	if resp.Header.Get("Retry-After") == "" {
		t.Fatal("429 must carry Retry-After")
	}

	// Replaying an accepted nonce is a 401 even though the client bucket is
	// now full (duplicate detection precedes the quota check).
	replay, err := http.DefaultClient.Do(firstReq.Clone(firstReq.Context()))
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, replay.Body)
	replay.Body.Close()
	if replay.StatusCode != http.StatusUnauthorized {
		t.Fatalf("duplicate nonce status=%d want 401", replay.StatusCode)
	}

	// Direct table check: bob's bucket is independent of alice's full bucket.
	srv := &Server{now: time.Now, replay: make(map[string]*replayBucket)}
	for i := 0; i < maxReplayPerClient; i++ {
		if d := srv.checkReplay("alice", fmt.Sprintf("n%d", i)); d != replayOK {
			t.Fatalf("alice nonce %d decision=%v", i, d)
		}
	}
	if d := srv.checkReplay("alice", "over"); d != replayQuota {
		t.Fatalf("alice over-quota decision=%v want quota", d)
	}
	if d := srv.checkReplay("bob", "bob-1"); d != replayOK {
		t.Fatalf("bob unaffected decision=%v want OK", d)
	}
	if d := srv.checkReplay("alice", "n0"); d != replayDuplicate {
		t.Fatalf("duplicate alice decision=%v want duplicate", d)
	}
}

func TestReplayTTLAndGlobalEviction(t *testing.T) {
	now := time.Now()
	srv := &Server{now: func() time.Time { return now }, replay: make(map[string]*replayBucket)}
	// Fill the global table with 8 clients x 1024 entries.
	for c := 0; c < 8; c++ {
		id := fmt.Sprintf("client%d", c)
		for i := 0; i < maxReplayPerClient; i++ {
			if d := srv.checkReplay(id, fmt.Sprintf("%s-n%d", id, i)); d != replayOK {
				t.Fatalf("%s nonce %d decision=%v", id, i, d)
			}
		}
	}
	if srv.replayTotal != maxReplayEntries {
		t.Fatalf("replayTotal=%d want %d", srv.replayTotal, maxReplayEntries)
	}
	// Advance the clock so the fresh client's entry is strictly newer than
	// the 8,192 entries above. Without this, equal expiry times make the
	// global-victim choice depend on Go map iteration order, and the fresh
	// entry itself can be evicted nondeterministically.
	now = now.Add(time.Second)
	// A ninth client still gets OK: the globally oldest entry is evicted.
	if d := srv.checkReplay("fresh", "fresh-1"); d != replayOK {
		t.Fatalf("fresh client decision=%v want OK (global LRU eviction)", d)
	}
	if srv.replayTotal != maxReplayEntries {
		t.Fatalf("replayTotal after eviction=%d want %d", srv.replayTotal, maxReplayEntries)
	}
	// Exactly one client lost its oldest entry (the eviction victim is chosen
	// by expiry time, ties may resolve in any bucket order).
	victim := ""
	for c := 0; c < 8; c++ {
		id := fmt.Sprintf("client%d", c)
		if len(srv.replay[id].entries) == maxReplayPerClient-1 {
			victim = id
		}
	}
	if victim == "" {
		t.Fatal("global eviction must remove exactly one entry from some client bucket")
	}
	// The victim can insert a new nonce again; the fresh client's entry is a
	// duplicate until it expires.
	if d := srv.checkReplay(victim, "after-evict"); d != replayOK {
		t.Fatalf("victim %s after eviction decision=%v want OK", victim, d)
	}
	if d := srv.checkReplay("fresh", "fresh-1"); d != replayDuplicate {
		t.Fatalf("fresh duplicate decision=%v want duplicate", d)
	}
	// Entries expire after replayTTL: the same nonce is accepted again.
	now = now.Add(replayTTL + time.Second)
	if d := srv.checkReplay("fresh", "fresh-1"); d != replayOK {
		t.Fatalf("expired nonce decision=%v want OK", d)
	}
}

func TestPendingAggregationConflictAndTTL(t *testing.T) {
	srv, _, _ := newTestServer(t)
	now := time.Now()
	srv.now = func() time.Time { return now }
	hashA := strings.Repeat("a", 64)
	hashB := strings.Repeat("b", 64)
	hashC := strings.Repeat("c", 64)

	if res, err := srv.recordPending("dev1", hashA, "10.9.9.9:1234"); err != nil || res != pendingAccepted {
		t.Fatalf("new pending res=%v err=%v", res, err)
	}
	entries := loadPendingClients(srv.pendingFile)
	if len(entries) != 1 || entries[0].ID != "dev1" || entries[0].Count != 1 || entries[0].PairHash != hashA {
		t.Fatalf("new ID must be written immediately: %+v", entries)
	}

	// Subsequent polls for the same ID/hash aggregate in memory and are not
	// written on every request (write debounce).
	now = now.Add(time.Second)
	if res, err := srv.recordPending("dev1", hashA, "10.9.9.9:1234"); err != nil || res != pendingAccepted {
		t.Fatalf("second pending res=%v err=%v", res, err)
	}
	if entries = loadPendingClients(srv.pendingFile); entries[0].Count != 1 {
		t.Fatalf("debounced write expected disk count 1, got %d", entries[0].Count)
	}
	srv.pendingMu.Lock()
	cachedCount := srv.pendingCache["dev1"].Count
	srv.pendingMu.Unlock()
	if cachedCount != 2 {
		t.Fatalf("in-memory count=%d want 2", cachedCount)
	}

	// A different pair code for the same pending ID is rejected until TTL.
	if res, err := srv.recordPending("dev1", hashB, "10.9.9.9:1234"); err != nil || res != pendingConflict {
		t.Fatalf("conflicting hash res=%v err=%v want conflict", res, err)
	}

	// After the debounce interval the aggregated last_seen/count is flushed.
	now = now.Add(pendingWriteDebounce + time.Second)
	if res, err := srv.recordPending("dev1", hashA, "10.9.9.9:1234"); err != nil || res != pendingAccepted {
		t.Fatalf("post-debounce pending res=%v err=%v", res, err)
	}
	if entries = loadPendingClients(srv.pendingFile); entries[0].Count != 3 {
		t.Fatalf("post-debounce disk count=%d want 3", entries[0].Count)
	}

	// After PendingTTL the ID is purged and can be re-registered with a new hash.
	now = now.Add(PendingTTL + time.Second)
	if res, err := srv.recordPending("dev2", hashC, "10.9.9.9:1234"); err != nil || res != pendingAccepted {
		t.Fatalf("new after TTL res=%v err=%v", res, err)
	}
	entries = loadPendingClients(srv.pendingFile)
	if len(entries) != 1 || entries[0].ID != "dev2" || entries[0].PairHash != hashC {
		t.Fatalf("expired entry not purged: %+v", entries)
	}
}

func TestPendingRateLimitNewIDsAndSameIDRetry(t *testing.T) {
	srv, _, _ := newTestServer(t)
	now := time.Now()
	srv.now = func() time.Time { return now }
	hash := strings.Repeat("d", 64)
	for i := 0; i < pendingNewPerIPLimit; i++ {
		if res, err := srv.recordPending(fmt.Sprintf("dev%d", i), hash, "1.2.3.4:5555"); err != nil || res != pendingAccepted {
			t.Fatalf("new id %d res=%v err=%v", i, res, err)
		}
	}
	if res, err := srv.recordPending("dev-over", hash, "1.2.3.4:5555"); err != nil || res != pendingRateLimited {
		t.Fatalf("over per-IP limit res=%v err=%v want rate limited", res, err)
	}
	// Retrying an already-admitted ID in the same window does not consume a new slot.
	if res, err := srv.recordPending("dev0", hash, "1.2.3.4:5555"); err != nil || res != pendingAccepted {
		t.Fatalf("retry of admitted id res=%v err=%v want accepted", res, err)
	}
}

func TestPendingPairCodeConflictHTTP(t *testing.T) {
	_, _, hs := newTestServer(t)
	codeA := "0123456789abcdef0123456789abcdef"
	codeB := "fedcba9876543210fedcba9876543210"
	status, body := pairStatusWithCode(t, hs.URL, "dev-http", codeA)
	if status != http.StatusOK || body["approved"] != false {
		t.Fatalf("first pending status=%d body=%v", status, body)
	}
	status, body = pairStatusWithCode(t, hs.URL, "dev-http", codeB)
	if status != http.StatusConflict || body["error"] != "pair_code_conflict" || body["pair_hint"] != nil {
		t.Fatalf("code conflict status=%d body=%v", status, body)
	}
	// The first code's hint identifies the pending request.
	status, body = pairStatusWithCode(t, hs.URL, "dev-http", codeA)
	if status != http.StatusOK || body["pair_hint"] != pairHintFor(hashPairCode(codeA)) {
		t.Fatalf("pending hint status=%d body=%v", status, body)
	}
}

func TestPendingRateLimitHTTP(t *testing.T) {
	_, _, hs := newTestServer(t)
	code := "0123456789abcdef0123456789abcdef"
	var lastStatus int
	var lastBody map[string]any
	for i := 0; i < pendingNewPerIPLimit+1; i++ {
		lastStatus, lastBody = pairStatusWithCode(t, hs.URL, fmt.Sprintf("rate-%d", i), code)
	}
	if lastStatus != http.StatusTooManyRequests {
		t.Fatalf("last status=%d want 429", lastStatus)
	}
	if lastBody["error"] != "rate_limited" {
		t.Fatalf("body=%v", lastBody)
	}
	// A different Source IP is not affected by the first IP's limit.
	srv, _, _ := newTestServer(t)
	now := time.Now()
	srv.now = func() time.Time { return now }
	hash := strings.Repeat("e", 64)
	for i := 0; i < pendingNewPerIPLimit; i++ {
		if res, err := srv.recordPending(fmt.Sprintf("ipA-%d", i), hash, "1.1.1.1:1000"); err != nil || res != pendingAccepted {
			t.Fatalf("ipA id %d res=%v err=%v", i, res, err)
		}
	}
	if res, err := srv.recordPending("ipB-0", hash, "2.2.2.2:1000"); err != nil || res != pendingAccepted {
		t.Fatalf("other IP res=%v err=%v want accepted", res, err)
	}
}

func TestAllowedPeersRejectsUnauthorizedSource(t *testing.T) {
	dev := newFakeDevice()
	srv, err := NewServer(ServerConfig{
		Listen:       "127.0.0.1:0",
		TUNAddr:      "10.200.0.1/24",
		PendingFile:  filepath.Join(t.TempDir(), "pending.json"),
		AllowedPeers: []string{"10.0.0.0/8"},
		Policy:       Policy{Version: 1, Routes: []string{"192.168.1.0/24"}, MTU: 1400},
	}, dev, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	hs := httptest.NewServer(srv.Handler())
	defer func() {
		hs.Close()
		dev.Close()
	}()
	resp, err := http.Get(hs.URL + PathHealth)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("disallowed peer status=%d want 403", resp.StatusCode)
	}

	srv2, err := NewServer(ServerConfig{
		Listen:       "127.0.0.1:0",
		TUNAddr:      "10.200.0.1/24",
		PendingFile:  filepath.Join(t.TempDir(), "pending.json"),
		AllowedPeers: []string{"127.0.0.0/8"},
		Policy:       Policy{Version: 1, Routes: []string{"192.168.1.0/24"}, MTU: 1400},
	}, dev, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatalf("NewServer allowed: %v", err)
	}
	hs2 := httptest.NewServer(srv2.Handler())
	defer hs2.Close()
	resp2, err := http.Get(hs2.URL + PathHealth)
	if err != nil {
		t.Fatal(err)
	}
	resp2.Body.Close()
	if resp2.StatusCode != http.StatusOK {
		t.Fatalf("allowed peer status=%d want 200", resp2.StatusCode)
	}
}

func TestPairStatusMismatchDoesNotLeakHint(t *testing.T) {
	_, _, hs := newTestServer(t)
	code, body := pairStatusWithCode(t, hs.URL, "alice", "0123456789abcdef0123456789abcdef")
	if code != http.StatusConflict {
		t.Fatalf("mismatched claim status=%d want 409", code)
	}
	if _, ok := body["pair_hint"]; ok {
		t.Fatalf("mismatch response leaked pair_hint: %v", body)
	}
	raw, _ := json.Marshal(body)
	if strings.Contains(string(raw), "token") {
		t.Fatalf("mismatch response leaked credentials: %s", raw)
	}
}

func TestWithFileLockFailsClosed(t *testing.T) {
	called := false
	err := withFileLock(filepath.Join(t.TempDir(), "missing-dir", "pending.json"), func() error {
		called = true
		return nil
	})
	if err == nil {
		t.Fatal("lock acquisition in a missing directory must fail")
	}
	if called {
		t.Fatal("callback must not run when the lock cannot be acquired")
	}
}

func TestPendingWriteFailureIsFailClosed(t *testing.T) {
	srv, _, _ := newTestServer(t)
	srv.pendingFile = filepath.Join(t.TempDir(), "missing-dir", "pending.json")
	srv.pendingLoaded = false
	srv.pendingCache = make(map[string]*pendingEntry)
	srv.pendingSeen = make(map[string]time.Time)
	srv.pendingNewIP = make(map[string]int)
	srv.pendingCnt = 0
	res, err := srv.recordPending("dev-lock-fail", strings.Repeat("e", 64), "10.9.9.9:1234")
	if res != pendingError || err == nil {
		t.Fatalf("recordPending res=%v err=%v, want pendingError with failure", res, err)
	}
	srv.pendingMu.Lock()
	defer srv.pendingMu.Unlock()
	if _, ok := srv.pendingCache["dev-lock-fail"]; ok {
		t.Fatal("failed first write must roll back the in-memory entry")
	}
	if srv.pendingCnt != 0 {
		t.Fatalf("failed first write must roll back rate-limit accounting, cnt=%d", srv.pendingCnt)
	}
}
