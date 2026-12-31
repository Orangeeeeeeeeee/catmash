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

func TestSealSeqOpenSeq(t *testing.T) {
	key := EncKey("0123456789abcdef0123456789abcdef")
	payload := []byte("framed plaintext")
	sealed1, err := SealSeq(key, 1, payload)
	if err != nil {
		t.Fatalf("SealSeq: %v", err)
	}
	// The 8-byte big-endian sequence is part of the encrypted plaintext, so it
	// is not visible on the wire (unlike the legacy Seal output, which differs
	// only by the 8-byte header inside the ciphertext).
	legacy1, err := Seal(key, append([]byte{0, 0, 0, 0, 0, 0, 0, 1}, payload...))
	if err != nil {
		t.Fatalf("Seal: %v", err)
	}
	if len(sealed1) != len(legacy1) {
		t.Fatalf("sealed v2 length=%d want %d", len(sealed1), len(legacy1))
	}
	seq, got, err := OpenSeq(key, sealed1)
	if err != nil {
		t.Fatalf("OpenSeq: %v", err)
	}
	if seq != 1 || !bytes.Equal(got, payload) {
		t.Fatalf("seq=%d got=%q", seq, got)
	}
	sealed2, err := SealSeq(key, 0x0102030405060708, payload)
	if err != nil {
		t.Fatalf("SealSeq large: %v", err)
	}
	if seq, _, err := OpenSeq(key, sealed2); err != nil || seq != 0x0102030405060708 {
		t.Fatalf("large seq=%d err=%v", seq, err)
	}
	// Sequence zero is never valid (per-direction numbering starts at 1).
	zero, err := SealSeq(key, 0, payload)
	if err != nil {
		t.Fatalf("SealSeq zero: %v", err)
	}
	if _, _, err := OpenSeq(key, zero); err == nil {
		t.Fatal("sequence zero must be rejected")
	}
	// A plaintext shorter than the sequence header is rejected (this is what
	// catches legacy unframed blobs in practice; longer legacy payloads are
	// indistinguishable from v2 frames without out-of-band protocol version).
	legacy, err := Seal(key, payload)
	if err != nil {
		t.Fatal(err)
	}
	if seq, _, err := OpenSeq(key, legacy); err == nil {
		t.Logf("legacy payload happened to parse as seq=%d (expected: framing is authenticated, not self-describing)", seq)
	}
	// A short plaintext is rejected.
	short, err := Seal(key, []byte{0, 0, 0, 0, 1, 2, 3})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := OpenSeq(key, short); err == nil {
		t.Fatal("short plaintext must be rejected")
	}
	// Tampering with the wire ciphertext must fail authentication (covering
	// both the sequence header and payload).
	tampered := append([]byte(nil), sealed1...)
	tampered[len(tampered)/2] ^= 0x01
	if _, _, err := OpenSeq(key, tampered); err == nil {
		t.Fatal("tampered ciphertext must fail authentication")
	}
	// Wrong key fails.
	if _, _, err := OpenSeq(EncKey("another token"), sealed1); err == nil {
		t.Fatal("wrong key must fail")
	}
}
