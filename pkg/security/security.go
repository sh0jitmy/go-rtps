// Copyright 2026 [Copyright Holder]
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.
//
// Author: [YOUR_NAME]

// Package security implements pluggable OMG DDS-Security v1.1 primitives
// (Authentication, Access Control, AES-256-GCM Cryptography, and Go 1.27 ML-DSA
// post-quantum signing) with zero CGo / OpenSSL dependencies.
package security

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/mldsa" // Go 1.27 standard library FIPS 204 post-quantum digital signatures
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/binary"
	"errors"
	"fmt"
	"math/big"
	"sync"
	"sync/atomic"
	"time"

	"github.com/shjtmy/go-rtps/pkg/rtps/messages"
	"github.com/shjtmy/go-rtps/pkg/rtps/structure"
)

var (
	ErrAuthFailed      = errors.New("security: participant authentication failed")
	ErrCertExpired     = errors.New("security: identity certificate expired or not yet valid")
	ErrAccessDenied    = errors.New("security: topic access denied by ACL")
	ErrCryptoInvalid   = errors.New("security: AEAD authentication tag verification failed")
	ErrReplayDetected  = errors.New("security: replay attack detected (duplicate or stale IV counter)")
	ErrInvalidKeyLen   = errors.New("security: symmetric master key must be 32 bytes (AES-256)")
	ErrMissingEnvelope = errors.New("security: missing SRTPS_PREFIX / SEC_BODY / SRTPS_POSTFIX envelope")
)

// TransformKindAES256GCM matches OMG DDS-Security v1.1 CRYPTO_TRANSFORMATION_KIND_AES256_GCM.
var TransformKindAES256GCM = [4]byte{0x00, 0x00, 0x00, 0x04}

// Action specifies an ACL operation.
type Action string

const (
	ActionPublish   Action = "publish"
	ActionSubscribe Action = "subscribe"
)

// AccessRule defines an allow rule for a participant identity or wildcard ("*").
type AccessRule struct {
	Subject  string // Certificate CommonName or "*"
	DomainID uint32
	Topic    string // Exact topic name or "*"
	Actions  []Action
}

// AccessController enforces Fail-Closed Domain/Topic Publish/Subscribe ACLs.
type AccessController struct {
	rules []AccessRule
}

// NewAccessController creates a Fail-Closed ACL evaluator.
func NewAccessController(rules ...AccessRule) *AccessController {
	return &AccessController{rules: append([]AccessRule(nil), rules...)}
}

// Authorize checks whether subject may perform action on (domainID, topic).
func (a *AccessController) Authorize(subject string, domainID uint32, topic string, action Action) error {
	if a == nil {
		return nil
	}
	for _, r := range a.rules {
		if r.Subject != "*" && r.Subject != subject {
			continue
		}
		if r.DomainID != domainID {
			continue
		}
		if r.Topic != "*" && r.Topic != topic {
			continue
		}
		for _, act := range r.Actions {
			if act == action {
				return nil
			}
		}
	}
	return fmt.Errorf("%w: subject=%q domain=%d topic=%q action=%s", ErrAccessDenied, subject, domainID, topic, action)
}

// Identity holds a participant's X.509 certificate, CA pool, and optional Go 1.27 ML-DSA-65 signing key.
type Identity struct {
	Cert     *x509.Certificate
	Key      *ecdsa.PrivateKey
	CAPool   *x509.CertPool
	PQKey    *mldsa.PrivateKey // Go 1.27 post-quantum ML-DSA signing key
	PQPubKey *mldsa.PublicKey
}

// GenerateSelfSignedIdentity creates an in-memory CA + Participant X.509 identity and Go 1.27 ML-DSA-65 keypair.
// Useful for local development, zero-dependency deployments, and automated security tests.
func GenerateSelfSignedIdentity(commonName string, validFor time.Duration) (*Identity, error) {
	if validFor <= 0 {
		validFor = 24 * time.Hour
	}
	ecKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("security: generate ecdsa key: %w", err)
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 62))
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	tmpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: commonName, Organization: []string{"go-rtps"}},
		NotBefore:             now.Add(-1 * time.Minute),
		NotAfter:              now.Add(validFor),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth, x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &ecKey.PublicKey, ecKey)
	if err != nil {
		return nil, fmt.Errorf("security: create cert: %w", err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, err
	}
	pool := x509.NewCertPool()
	pool.AddCert(cert)

	pqKey, err := mldsa.GenerateKey(mldsa.MLDSA65())
	if err != nil {
		return nil, fmt.Errorf("security: generate mldsa key: %w", err)
	}

	return &Identity{
		Cert:     cert,
		Key:      ecKey,
		CAPool:   pool,
		PQKey:    pqKey,
		PQPubKey: pqKey.PublicKey(),
	}, nil
}

// VerifyPeer verifies a peer X.509 certificate against the local CA pool and validity window.
func (id *Identity) VerifyPeer(peerDER []byte, now time.Time) (string, error) {
	cert, err := x509.ParseCertificate(peerDER)
	if err != nil {
		return "", fmt.Errorf("%w: parse peer cert: %v", ErrAuthFailed, err)
	}
	if now.Before(cert.NotBefore) || now.After(cert.NotAfter) {
		return "", fmt.Errorf("%w: cn=%q valid=[%s..%s]", ErrCertExpired, cert.Subject.CommonName, cert.NotBefore.Format(time.RFC3339), cert.NotAfter.Format(time.RFC3339))
	}
	if _, err := cert.Verify(x509.VerifyOptions{
		Roots:       id.CAPool,
		CurrentTime: now,
		KeyUsages:   []x509.ExtKeyUsage{x509.ExtKeyUsageAny},
	}); err != nil {
		return "", fmt.Errorf("%w: verify chain: %v", ErrAuthFailed, err)
	}
	return cert.Subject.CommonName, nil
}

// SignPostQuantum signs msg using Go 1.27 FIPS 204 ML-DSA-65.
func (id *Identity) SignPostQuantum(msg []byte) ([]byte, error) {
	if id.PQKey == nil {
		return nil, fmt.Errorf("%w: ML-DSA private key not configured", ErrAuthFailed)
	}
	return id.PQKey.Sign(rand.Reader, msg, nil)
}

// VerifyPostQuantum verifies an ML-DSA-65 signature using pub.
func VerifyPostQuantum(pub *mldsa.PublicKey, msg, sig []byte) error {
	if pub == nil {
		return fmt.Errorf("%w: nil ML-DSA public key", ErrAuthFailed)
	}
	if err := mldsa.Verify(pub, msg, sig, nil); err != nil {
		return fmt.Errorf("%w: ML-DSA verify: %v", ErrAuthFailed, err)
	}
	return nil
}

// CryptoTransform implements OMG DDS-Security AES-256-GCM whole-RTPS-message protection
// using SRTPS_PREFIX / SEC_BODY / SRTPS_POSTFIX submessages with monotonic replay defense.
type CryptoTransform struct {
	aead       cipher.AEAD
	keyID      [4]byte
	sessionID  [4]byte
	txCounter  atomic.Uint64
	replayMu   sync.Mutex
	replayHigh map[structure.GuidPrefix]uint64
}

// NewCryptoTransform initializes an AES-256-GCM CryptoTransform from a 32-byte key.
func NewCryptoTransform(masterKey []byte) (*CryptoTransform, error) {
	if len(masterKey) != 32 {
		return nil, ErrInvalidKeyLen
	}
	blk, err := aes.NewCipher(masterKey)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(blk)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(masterKey)
	var keyID, sessID [4]byte
	copy(keyID[:], sum[0:4])
	if _, err := rand.Read(sessID[:]); err != nil {
		return nil, err
	}
	return &CryptoTransform{
		aead:       aead,
		keyID:      keyID,
		sessionID:  sessID,
		replayHigh: make(map[structure.GuidPrefix]uint64),
	}, nil
}

// ProtectMessage encrypts an entire RTPS wire packet into an SRTPS-protected RTPS packet
// carrying SRTPS_PREFIX + SEC_BODY + SRTPS_POSTFIX submessages (matching OpenDDS DDS-Security framing).
func (c *CryptoTransform) ProtectMessage(header messages.Header, plaintextRTPS []byte) ([]byte, error) {
	counter := c.txCounter.Add(1)
	var ivSuffix [8]byte
	binary.BigEndian.PutUint64(ivSuffix[:], counter)

	var nonce [12]byte
	copy(nonce[0:4], c.sessionID[:])
	copy(nonce[4:12], ivSuffix[:])

	ch := messages.CryptoHeader{
		TransformKind:  TransformKindAES256GCM,
		TransformKeyID: c.keyID,
		SessionID:      c.sessionID,
		InitVectorSfx:  ivSuffix,
	}

	// Bind RTPS header + CryptoHeader as AEAD Additional Authenticated Data (AAD).
	aad := buildAAD(header, ch)
	sealed := c.aead.Seal(nil, nonce[:], plaintextRTPS, aad)
	tagOffset := len(sealed) - c.aead.Overhead()
	ciphertext := sealed[:tagOffset]
	var tag [16]byte
	copy(tag[:], sealed[tagOffset:])

	wrapped := &messages.Message{
		Header: header,
		Submessages: []messages.Submessage{
			&messages.SecPrefix{LittleEndian: true, IsSRTPS: true, Header: ch},
			&messages.SecBody{LittleEndian: true, Ciphertext: ciphertext},
			&messages.SecPostfix{LittleEndian: true, IsSRTPS: true, CommonMAC: tag},
		},
	}
	return wrapped.Marshal()
}

// UnprotectMessage verifies the SRTPS envelope, checks replay monotonicity, authenticates AEAD tag,
// and returns the original inner RTPS packet bytes.
func (c *CryptoTransform) UnprotectMessage(raw []byte) ([]byte, error) {
	dec, err := messages.UnmarshalMessage(raw)
	if err != nil {
		return nil, err
	}
	if len(dec.Submessages) < 3 {
		return nil, ErrMissingEnvelope
	}
	prefix, ok1 := dec.Submessages[0].Submessage.(*messages.SecPrefix)
	body, ok2 := dec.Submessages[1].Submessage.(*messages.SecBody)
	postfix, ok3 := dec.Submessages[2].Submessage.(*messages.SecPostfix)
	if !ok1 || !ok2 || !ok3 || !prefix.IsSRTPS || !postfix.IsSRTPS {
		return nil, ErrMissingEnvelope
	}
	if prefix.Header.TransformKind != TransformKindAES256GCM || prefix.Header.TransformKeyID != c.keyID {
		return nil, ErrCryptoInvalid
	}

	var nonce [12]byte
	copy(nonce[0:4], prefix.Header.SessionID[:])
	copy(nonce[4:12], prefix.Header.InitVectorSfx[:])

	aad := buildAAD(dec.Header, prefix.Header)
	combined := make([]byte, 0, len(body.Ciphertext)+len(postfix.CommonMAC))
	combined = append(combined, body.Ciphertext...)
	combined = append(combined, postfix.CommonMAC[:]...)

	plaintext, err := c.aead.Open(nil, nonce[:], combined, aad)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrCryptoInvalid, err)
	}

	// Enforce monotonic replay protection per source GuidPrefix AFTER AEAD authentication succeeds.
	seq := binary.BigEndian.Uint64(prefix.Header.InitVectorSfx[:])
	c.replayMu.Lock()
	last := c.replayHigh[dec.Header.GuidPrefix]
	if seq <= last {
		c.replayMu.Unlock()
		return nil, fmt.Errorf("%w: seq=%d <= last=%d", ErrReplayDetected, seq, last)
	}
	c.replayHigh[dec.Header.GuidPrefix] = seq
	c.replayMu.Unlock()

	return plaintext, nil
}

func buildAAD(h messages.Header, ch messages.CryptoHeader) []byte {
	aad := make([]byte, 0, 40)
	aad = h.Marshal(aad)
	aad = append(aad, ch.TransformKind[:]...)
	aad = append(aad, ch.TransformKeyID[:]...)
	aad = append(aad, ch.SessionID[:]...)
	aad = append(aad, ch.InitVectorSfx[:]...)
	return aad
}

// Config bundles optional DDS-Security plugins for a DomainParticipant.
type Config struct {
	Identity         *Identity
	AccessController *AccessController
	Crypto           *CryptoTransform
	RequireCrypto    bool
}
