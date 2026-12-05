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

package messages_test

import (
	"net"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/shjtmy/go-rtps/pkg/rtps/messages"
	"github.com/shjtmy/go-rtps/pkg/rtps/structure"
)

func TestRTPSMessageRoundTripAllSubmessages(t *testing.T) {
	t.Parallel()

	srcPrefix := structure.NewGuidPrefix()
	dstPrefix := structure.NewGuidPrefix()
	ts := structure.Time{Seconds: 1700000000, Fraction: 0x40000000}

	for _, le := range []bool{true, false} {
		name := "BE"
		if le {
			name = "LE"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			msg := &messages.Message{
				Header: messages.Header{
					Version:    structure.ProtocolVersion24,
					VendorID:   structure.VendorIDGoRTPS,
					GuidPrefix: srcPrefix,
				},
				Submessages: []messages.Submessage{
					&messages.InfoDestination{LittleEndian: le, GuidPrefix: dstPrefix},
					&messages.InfoTimestamp{LittleEndian: le, Timestamp: ts},
					&messages.InfoReply{
						LittleEndian:    le,
						UnicastLocators: []structure.Locator{structure.LocatorUDPv4(net.IPv4(127, 0, 0, 1), 7411)},
					},
					&messages.Data{
						LittleEndian: le,
						ReaderID:     structure.EntityIDUnknown,
						WriterID:     structure.EntityIDSPDPBuiltinParticipantWriter,
						WriterSN:     structure.SeqFromInt64(1),
						InlineQoS: messages.ParameterList{
							{ID: structure.PIDKeyHash, Value: make([]byte, 16)},
						},
						SerializedPayload: []byte{0x00, 0x07, 0x00, 0x00, 0x01, 0x02, 0x03, 0x04},
					},
					&messages.DataFrag{
						LittleEndian:      le,
						ReaderID:          structure.EntityIDUnknown,
						WriterID:          structure.NewUserEntityID(1, structure.EntityKindUserWriterNoKey),
						WriterSN:          structure.SeqFromInt64(2),
						FragmentStartNum:  1,
						FragmentsInSubmsg: 1,
						FragmentSize:      1024,
						SampleSize:        2048,
						SerializedPayload: []byte{0xAA, 0xBB, 0xCC, 0xDD},
					},
					&messages.Heartbeat{
						LittleEndian: le,
						Final:        true,
						ReaderID:     structure.EntityIDUnknown,
						WriterID:     structure.EntityIDSEDPBuiltinPublicationsWriter,
						FirstSN:      structure.SeqFromInt64(1),
						LastSN:       structure.SeqFromInt64(5),
						Count:        3,
					},
					&messages.AckNack{
						LittleEndian: le,
						ReaderID:     structure.EntityIDSEDPBuiltinPublicationsReader,
						WriterID:     structure.EntityIDSEDPBuiltinPublicationsWriter,
						ReaderSNSet:  structure.NewSequenceNumberSet(structure.SeqFromInt64(2), []structure.SequenceNumber{structure.SeqFromInt64(2), structure.SeqFromInt64(4)}),
						Count:        7,
					},
					&messages.Gap{
						LittleEndian: le,
						ReaderID:     structure.EntityIDUnknown,
						WriterID:     structure.EntityIDSEDPBuiltinPublicationsWriter,
						GapStart:     structure.SeqFromInt64(3),
						GapList:      structure.NewSequenceNumberSet(structure.SeqFromInt64(4), nil),
					},
					&messages.HeartbeatFrag{
						LittleEndian: le,
						ReaderID:     structure.EntityIDUnknown,
						WriterID:     structure.NewUserEntityID(1, structure.EntityKindUserWriterNoKey),
						WriterSN:     structure.SeqFromInt64(2),
						LastFragNum:  4,
						Count:        1,
					},
					&messages.NackFrag{
						LittleEndian:  le,
						ReaderID:      structure.NewUserEntityID(1, structure.EntityKindUserReaderNoKey),
						WriterID:      structure.NewUserEntityID(1, structure.EntityKindUserWriterNoKey),
						WriterSN:      structure.SeqFromInt64(2),
						FragmentState: structure.NewFragmentNumberSet(1, []structure.FragmentNumber{2}),
						Count:         2,
					},
					&messages.SecPrefix{LittleEndian: le, IsSRTPS: true, Header: messages.CryptoHeader{TransformKind: [4]byte{0, 0, 0, 4}}},
					&messages.SecBody{LittleEndian: le, Ciphertext: []byte{1, 2, 3, 4}},
					&messages.SecPostfix{LittleEndian: le, IsSRTPS: true},
					&messages.Pad{LittleEndian: le},
				},
			}

			raw, err := msg.Marshal()
			require.NoError(t, err)

			decoded, err := messages.UnmarshalMessage(raw)
			require.NoError(t, err)
			assert.Equal(t, msg.Header, decoded.Header)
			require.Len(t, decoded.Submessages, len(msg.Submessages))

			// Verify ReceiverContext state transitions carried onto DATA submessage.
			dataEntry := decoded.Submessages[3]
			assert.Equal(t, dstPrefix, dataEntry.Context.DestGuidPrefix)
			assert.True(t, dataEntry.Context.HaveTimestamp)
			assert.Equal(t, ts, dataEntry.Context.Timestamp)
			dataSub, ok := dataEntry.Submessage.(*messages.Data)
			require.True(t, ok)
			assert.Equal(t, int64(1), dataSub.WriterSN.Value())
			assert.Equal(t, []byte{0x00, 0x07, 0x00, 0x00, 0x01, 0x02, 0x03, 0x04}, dataSub.SerializedPayload)
		})
	}
}

func TestUnmarshalRejectsInvalidPackets(t *testing.T) {
	t.Parallel()

	_, err := messages.UnmarshalMessage([]byte("NOPE"))
	require.ErrorIs(t, err, messages.ErrTruncatedHeader)

	badMagic := make([]byte, 20)
	copy(badMagic, "XXXX")
	_, err = messages.UnmarshalMessage(badMagic)
	require.ErrorIs(t, err, messages.ErrInvalidMagic)
}

func FuzzDecodeMessage(f *testing.F) {
	seed, _ := (&messages.Message{
		Header: messages.Header{Version: structure.ProtocolVersion24, VendorID: structure.VendorIDGoRTPS},
		Submessages: []messages.Submessage{
			&messages.Data{LittleEndian: true, WriterSN: structure.SeqFromInt64(1), SerializedPayload: []byte{0, 1, 0, 0}},
		},
	}).Marshal()
	f.Add(seed)
	f.Add([]byte("RTPS\x02\x04\x01\x7f0123456789ab\x15\x01\xFF\xFF"))
	f.Add([]byte{})

	f.Fuzz(func(t *testing.T, data []byte) {
		_, _ = messages.UnmarshalMessage(data)
	})
}
