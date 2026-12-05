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

package security_test

import (
	"crypto/rand"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/shjtmy/go-rtps/pkg/rtps/messages"
	"github.com/shjtmy/go-rtps/pkg/rtps/structure"
	"github.com/shjtmy/go-rtps/pkg/security"
)

func TestIdentityX509AndGo127MLDSA(t *testing.T) {
	t.Parallel()

	id, err := security.GenerateSelfSignedIdentity("robot-alpha", time.Hour)
	require.NoError(t, err)

	cn, err := id.VerifyPeer(id.Cert.Raw, time.Now().UTC())
	require.NoError(t, err)
	assert.Equal(t, "robot-alpha", cn)

	// Expired check.
	_, err = id.VerifyPeer(id.Cert.Raw, time.Now().UTC().Add(48*time.Hour))
	require.ErrorIs(t, err, security.ErrCertExpired)

	// Post-quantum ML-DSA-65 signature check.
	msg := []byte("rtps-handshake-challenge")
	sig, err := id.SignPostQuantum(msg)
	require.NoError(t, err)
	require.NoError(t, security.VerifyPostQuantum(id.PQPubKey, msg, sig))
	require.ErrorIs(t, security.VerifyPostQuantum(id.PQPubKey, []byte("tampered"), sig), security.ErrAuthFailed)
}

func TestAccessControllerFailClosed(t *testing.T) {
	t.Parallel()

	acl := security.NewAccessController(security.AccessRule{
		Subject:  "sensor-01",
		DomainID: 0,
		Topic:    "robotics/temp",
		Actions:  []security.Action{security.ActionPublish},
	})

	require.NoError(t, acl.Authorize("sensor-01", 0, "robotics/temp", security.ActionPublish))
	require.ErrorIs(t, acl.Authorize("sensor-01", 0, "robotics/temp", security.ActionSubscribe), security.ErrAccessDenied)
	require.ErrorIs(t, acl.Authorize("rogue", 0, "robotics/temp", security.ActionPublish), security.ErrAccessDenied)
}

func TestCryptoTransformEncryptTamperAndReplayDefense(t *testing.T) {
	t.Parallel()

	key := make([]byte, 32)
	_, err := rand.Read(key)
	require.NoError(t, err)

	tx, err := security.NewCryptoTransform(key)
	require.NoError(t, err)
	rx, err := security.NewCryptoTransform(key)
	require.NoError(t, err)

	hdr := messages.Header{
		Version:    structure.ProtocolVersion24,
		VendorID:   structure.VendorIDGoRTPS,
		GuidPrefix: structure.NewGuidPrefix(),
	}
	inner, err := (&messages.Message{
		Header: hdr,
		Submessages: []messages.Submessage{
			&messages.Data{LittleEndian: true, WriterSN: structure.SeqFromInt64(1), SerializedPayload: []byte{0, 7, 0, 0, 42}},
		},
	}).Marshal()
	require.NoError(t, err)

	wire, err := tx.ProtectMessage(hdr, inner)
	require.NoError(t, err)

	plain, err := rx.UnprotectMessage(wire)
	require.NoError(t, err)
	assert.Equal(t, inner, plain)

	// Replay of the exact same packet MUST be rejected.
	_, err = rx.UnprotectMessage(wire)
	require.ErrorIs(t, err, security.ErrReplayDetected)

	// Tampered ciphertext MUST fail AEAD tag check.
	wire2, err := tx.ProtectMessage(hdr, inner)
	require.NoError(t, err)
	wire2[len(wire2)-10] ^= 0xFF
	_, err = rx.UnprotectMessage(wire2)
	require.ErrorIs(t, err, security.ErrCryptoInvalid)
}
