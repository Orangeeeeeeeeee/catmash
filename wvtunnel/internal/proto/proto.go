// Package proto implements the authenticated, encrypted framing shared by the
// gateway and clients for the WebSocket tunnel that is carried through WebVPN.
package proto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	TokenBytes         = 32
	MaxPacketBytes     = 65535
	MaxBatchPlainBytes = 128 * 1024
	MaxBatchPackets    = 256
	HeaderTimestamp    = "X-GZ-Ts"
	HeaderNonce        = "X-GZ-Nonce"
	HeaderRequestSign  = "X-GZ-Sign"
	MaxAuthSkew        = 5 * time.Minute
)

func GenerateToken() (string, error) {
	b := make([]byte, TokenBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func deriveKey(token, label string) []byte {
	h := sha256.New()
	h.Write([]byte("gzvpn-v1\x00"))
	h.Write([]byte(label))
	h.Write([]byte{0})
	h.Write([]byte(token))
	return h.Sum(nil)
}

func EncKey(token string) []byte { return deriveKey(token, "enc") }
func MacKey(token string) []byte { return deriveKey(token, "mac") }

// Seal encrypts plaintext with AES-256-GCM. The random nonce is prepended to
// the returned ciphertext.
func Seal(key, plaintext []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	out := make([]byte, 0, len(nonce)+len(plaintext)+aead.Overhead())
	out = append(out, nonce...)
	out = aead.Seal(out, nonce, plaintext, nil)
	return out, nil
}

func Open(key, blob []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(blob) < aead.NonceSize()+aead.Overhead() {
		return nil, errors.New("密文长度无效")
	}
	nonce := blob[:aead.NonceSize()]
	plaintext, err := aead.Open(nil, nonce, blob[aead.NonceSize():], nil)
	if err != nil {
		return nil, fmt.Errorf("解密失败: %w", err)
	}
	return plaintext, nil
}

// SeqHeaderBytes is the size of the per-message sequence prefix added in
// protocol v2. Each WebSocket binary message carries 8-byte big-endian seq
// (starting at 1, independently per direction and connection) before the
// EncodeFrames payload, all inside the AES-GCM ciphertext.
const SeqHeaderBytes = 8

// SealSeq prefixes plaintext with the big-endian sequence number and encrypts
// the result with Seal. It implements the protocol v2 data-plane message.
func SealSeq(key []byte, seq uint64, plaintext []byte) ([]byte, error) {
	buf := make([]byte, SeqHeaderBytes+len(plaintext))
	binary.BigEndian.PutUint64(buf[:SeqHeaderBytes], seq)
	copy(buf[SeqHeaderBytes:], plaintext)
	return Seal(key, buf)
}

// OpenSeq decrypts a protocol v2 message and returns its sequence number and
// the frame payload. Callers must verify that seq equals their expected
// value; OpenSeq only rejects a missing or zero sequence number.
func OpenSeq(key, blob []byte) (uint64, []byte, error) {
	plain, err := Open(key, blob)
	if err != nil {
		return 0, nil, err
	}
	if len(plain) < SeqHeaderBytes {
		return 0, nil, errors.New("加密帧缺少序号")
	}
	seq := binary.BigEndian.Uint64(plain[:SeqHeaderBytes])
	if seq == 0 {
		return 0, nil, errors.New("加密帧序号无效")
	}
	return seq, plain[SeqHeaderBytes:], nil
}

// EncodeFrames serializes a batch of IP packets as repeated
// [uint16 big-endian length][packet] entries.
func EncodeFrames(packets [][]byte) ([]byte, error) {
	if len(packets) > MaxBatchPackets {
		return nil, fmt.Errorf("单批数据包过多: %d", len(packets))
	}
	total := 0
	for _, p := range packets {
		if len(p) == 0 || len(p) > MaxPacketBytes {
			return nil, fmt.Errorf("数据包长度无效: %d", len(p))
		}
		total += 2 + len(p)
	}
	if total > MaxBatchPlainBytes {
		return nil, fmt.Errorf("单批数据过大: %d", total)
	}
	out := make([]byte, 0, total)
	var length [2]byte
	for _, p := range packets {
		binary.BigEndian.PutUint16(length[:], uint16(len(p)))
		out = append(out, length[:]...)
		out = append(out, p...)
	}
	return out, nil
}

func DecodeFrames(data []byte) ([][]byte, error) {
	var packets [][]byte
	for offset := 0; offset < len(data); {
		if len(data)-offset < 2 {
			return nil, errors.New("帧长度字段不完整")
		}
		n := int(binary.BigEndian.Uint16(data[offset : offset+2]))
		offset += 2
		if n == 0 || n > MaxPacketBytes || len(data)-offset < n {
			return nil, errors.New("帧长度无效")
		}
		p := make([]byte, n)
		copy(p, data[offset:offset+n])
		offset += n
		packets = append(packets, p)
		if len(packets) > MaxBatchPackets {
			return nil, errors.New("单批数据包过多")
		}
	}
	return packets, nil
}

func requestSignText(method, uri string, ts int64, nonce string, body []byte) string {
	sum := sha256.Sum256(body)
	return fmt.Sprintf("%s\n%s\n%d\n%s\n%s", strings.ToUpper(method), uri, ts, nonce, hex.EncodeToString(sum[:]))
}

func SignRequest(macKey []byte, method, uri string, body []byte, ts int64, nonce string) string {
	mac := hmac.New(sha256.New, macKey)
	mac.Write([]byte(requestSignText(method, uri, ts, nonce, body)))
	return hex.EncodeToString(mac.Sum(nil))
}

// NewSignedHeaders returns the authentication headers for one request. The
// URI must be the exact path and query that the gateway sees after the WebVPN
// proxy strips its /http-port/<encoded-host>/ prefix.
func NewSignedHeaders(macKey []byte, method, uri string, body []byte, now time.Time) (http.Header, error) {
	nonceBytes := make([]byte, 16)
	if _, err := rand.Read(nonceBytes); err != nil {
		return nil, err
	}
	nonce := hex.EncodeToString(nonceBytes)
	ts := now.UnixMilli()
	header := make(http.Header)
	header.Set(HeaderTimestamp, strconv.FormatInt(ts, 10))
	header.Set(HeaderNonce, nonce)
	header.Set(HeaderRequestSign, SignRequest(macKey, method, uri, body, ts, nonce))
	return header, nil
}

func VerifyRequest(method, uri string, header http.Header, body, macKey []byte, now time.Time) (string, error) {
	tsText := header.Get(HeaderTimestamp)
	nonce := header.Get(HeaderNonce)
	signature := header.Get(HeaderRequestSign)
	if tsText == "" || nonce == "" || signature == "" {
		return "", errors.New("缺少鉴权头")
	}
	ts, err := strconv.ParseInt(tsText, 10, 64)
	if err != nil {
		return "", errors.New("时间戳无效")
	}
	delta := now.Sub(time.UnixMilli(ts))
	if delta > MaxAuthSkew || delta < -MaxAuthSkew {
		return "", errors.New("请求时间偏差过大")
	}
	if len(nonce) < 16 || len(nonce) > 128 {
		return "", errors.New("随机串无效")
	}
	want := SignRequest(macKey, method, uri, body, ts, nonce)
	if !hmac.Equal([]byte(want), []byte(strings.ToLower(signature))) {
		return "", errors.New("签名校验失败")
	}
	return nonce, nil
}
