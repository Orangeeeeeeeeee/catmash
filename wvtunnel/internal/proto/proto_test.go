package proto

import (
	"bytes"
	"net/http"
	"testing"
	"time"
)

func TestSealOpen(t *testing.T) {
	key := EncKey("0123456789abcdef0123456789abcdef")
	plain := []byte("hello tunnel")
	sealed, err := Seal(key, plain)
	if err != nil {
		t.Fatalf("Seal: %v", err)
	}
	got, err := Open(key, sealed)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if !bytes.Equal(got, plain) {
		t.Fatalf("got %q want %q", got, plain)
	}
	sealed[len(sealed)-1] ^= 0xff
	if _, err := Open(key, sealed); err == nil {
		t.Fatal("tampered ciphertext must fail")
	}
	if _, err := Open(EncKey("another token"), sealed); err == nil {
		t.Fatal("wrong key must fail")
	}
}

func TestEncodeDecodeFrames(t *testing.T) {
	packets := [][]byte{[]byte("one"), bytes.Repeat([]byte{0x42}, 100), []byte("three")}
	encoded, err := EncodeFrames(packets)
	if err != nil {
		t.Fatalf("EncodeFrames: %v", err)
	}
	got, err := DecodeFrames(encoded)
	if err != nil {
		t.Fatalf("DecodeFrames: %v", err)
	}
	if len(got) != len(packets) {
		t.Fatalf("len=%d want %d", len(got), len(packets))
	}
	for i := range packets {
		if !bytes.Equal(got[i], packets[i]) {
			t.Fatalf("packet %d mismatch", i)
		}
	}
	if _, err := EncodeFrames([][]byte{nil}); err == nil {
		t.Fatal("empty frame must be rejected")
	}
	tooBig := make([]byte, MaxBatchPlainBytes+1)
	if _, err := EncodeFrames([][]byte{tooBig}); err == nil {
		t.Fatal("oversized batch must be rejected")
	}
	bad := append([]byte{0x00, 0x10}, make([]byte, 4)...)
	if _, err := DecodeFrames(bad); err == nil {
		t.Fatal("truncated frame must be rejected")
	}
}

func TestRequestSignatures(t *testing.T) {
	macKey := MacKey("0123456789abcdef0123456789abcdef")
	now := time.Unix(1_800_000_000, 0)
	var body []byte
	headers, err := NewSignedHeaders(macKey, http.MethodGet, "/wv/ws", body, now)
	if err != nil {
		t.Fatalf("NewSignedHeaders: %v", err)
	}
	nonce, err := VerifyRequest(http.MethodGet, "/wv/ws", headers, body, macKey, now.Add(time.Minute))
	if err != nil {
		t.Fatalf("VerifyRequest: %v", err)
	}
	if nonce == "" {
		t.Fatal("missing nonce")
	}
	if _, err := VerifyRequest(http.MethodGet, "/wv/ws", headers, []byte("changed"), macKey, now); err == nil {
		t.Fatal("changed body must fail")
	}
	if _, err := VerifyRequest(http.MethodGet, "/wv/other", headers, body, macKey, now); err == nil {
		t.Fatal("changed URI must fail")
	}
	if _, err := VerifyRequest(http.MethodGet, "/wv/ws", headers, body, macKey, now.Add(10*time.Minute)); err == nil {
		t.Fatal("stale timestamp must fail")
	}
}
