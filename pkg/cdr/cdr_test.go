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

package cdr_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/shjtmy/go-rtps/pkg/cdr"
)

type sampleStruct struct {
	Flag    bool
	I8      int8
	U8      uint8
	I16     int16
	U16     uint16
	I32     int32
	U32     uint32
	I64     int64
	U64     uint64
	F32     float32
	F64     float64
	Label   string
	Payload []byte
}

func (s *sampleStruct) MarshalCDR(enc *cdr.Encoder) error {
	enc.WriteBool(s.Flag)
	enc.WriteInt8(s.I8)
	enc.WriteUint8(s.U8)
	enc.WriteInt16(s.I16)
	enc.WriteUint16(s.U16)
	enc.WriteInt32(s.I32)
	enc.WriteUint32(s.U32)
	enc.WriteInt64(s.I64)
	enc.WriteUint64(s.U64)
	enc.WriteFloat32(s.F32)
	enc.WriteFloat64(s.F64)
	if err := enc.WriteBoundedString(s.Label, 128); err != nil {
		return err
	}
	return enc.WriteOctetSeq(s.Payload)
}

func (s *sampleStruct) UnmarshalCDR(dec *cdr.Decoder) error {
	var err error
	if s.Flag, err = dec.ReadBool(); err != nil {
		return err
	}
	if s.I8, err = dec.ReadInt8(); err != nil {
		return err
	}
	if s.U8, err = dec.ReadUint8(); err != nil {
		return err
	}
	if s.I16, err = dec.ReadInt16(); err != nil {
		return err
	}
	if s.U16, err = dec.ReadUint16(); err != nil {
		return err
	}
	if s.I32, err = dec.ReadInt32(); err != nil {
		return err
	}
	if s.U32, err = dec.ReadUint32(); err != nil {
		return err
	}
	if s.I64, err = dec.ReadInt64(); err != nil {
		return err
	}
	if s.U64, err = dec.ReadUint64(); err != nil {
		return err
	}
	if s.F32, err = dec.ReadFloat32(); err != nil {
		return err
	}
	if s.F64, err = dec.ReadFloat64(); err != nil {
		return err
	}
	if s.Label, err = dec.ReadBoundedString(128); err != nil {
		return err
	}
	s.Payload, err = dec.ReadOctetSeq(1024)
	return err
}

func TestEncodeDecodeRoundTripAllRepresentations(t *testing.T) {
	t.Parallel()

	in := sampleStruct{
		Flag:    true,
		I8:      -42,
		U8:      200,
		I16:     -12345,
		U16:     54321,
		I32:     -987654321,
		U32:     1234567890,
		I64:     -1234567890123456,
		U64:     9876543210987654,
		F32:     3.25,
		F64:     2.718281828459045,
		Label:   "opendds-interop",
		Payload: []byte{0xDE, 0xAD, 0xBE, 0xEF},
	}

	reps := []cdr.RepresentationID{
		cdr.CDRBE, cdr.CDRLE, cdr.XCDR2BE, cdr.XCDR2LE, cdr.DCDR2BE, cdr.DCDR2LE,
	}

	for _, rep := range reps {
		t.Run(rep.String(), func(t *testing.T) {
			t.Parallel()
			raw, err := cdr.EncodePayload(rep, &in)
			require.NoError(t, err)
			require.GreaterOrEqual(t, len(raw), cdr.EncapsulationHeaderSize)

			var out sampleStruct
			gotRep, err := cdr.DecodePayload(raw, &out)
			require.NoError(t, err)
			assert.Equal(t, rep, gotRep)
			assert.Equal(t, in, out)
		})
	}
}

func TestXCDR1vsXCDR2AlignmentDifference(t *testing.T) {
	t.Parallel()

	// uint32 (4B) followed by uint64 (8B):
	// XCDR1 pads 4 bytes so uint64 sits at offset 8 -> total 16 bytes.
	// XCDR2 caps alignment at 4 bytes so uint64 sits at offset 4 -> total 12 bytes.
	enc1 := cdr.NewEncoder(cdr.CDRLE, nil)
	enc1.WriteUint32(1)
	enc1.WriteUint64(2)
	assert.Len(t, enc1.Bytes(), 16)

	enc2 := cdr.NewEncoder(cdr.XCDR2LE, nil)
	enc2.WriteUint32(1)
	enc2.WriteUint64(2)
	assert.Len(t, enc2.Bytes(), 12)
}

func TestDelimitedXCDR2(t *testing.T) {
	t.Parallel()

	enc := cdr.NewEncoder(cdr.DCDR2LE, nil)
	tok := enc.BeginDelimited()
	enc.WriteUint32(0x11223344)
	require.NoError(t, enc.WriteString("hello"))
	require.NoError(t, enc.EndDelimited(tok))
	enc.WriteUint16(0xABCD)

	dec := cdr.NewDecoder(cdr.DCDR2LE, enc.Bytes())
	sub, err := dec.ReadDelimited()
	require.NoError(t, err)

	v, err := sub.ReadUint32()
	require.NoError(t, err)
	assert.Equal(t, uint32(0x11223344), v)

	s, err := sub.ReadString()
	require.NoError(t, err)
	assert.Equal(t, "hello", s)

	// Parent decoder advanced past delimited block.
	tail, err := dec.ReadUint16()
	require.NoError(t, err)
	assert.Equal(t, uint16(0xABCD), tail)
}

func TestDefensiveLimitsRejectCraftedInput(t *testing.T) {
	t.Parallel()

	// Craft a huge sequence length (0x7FFFFFFF) with only 4 bytes in buffer.
	enc := cdr.NewEncoder(cdr.XCDR2LE, nil)
	enc.WriteUint32(0x7FFFFFFF)
	dec := cdr.NewDecoder(cdr.XCDR2LE, enc.Bytes())
	_, err := dec.ReadOctetSeq(0)
	require.ErrorIs(t, err, cdr.ErrLimitExceeded)

	// Craft payload exceeding MaxPayloadBytes.
	var s sampleStruct
	_, err = cdr.DecodePayloadWithLimits(make([]byte, 128), &s, cdr.Limits{MaxPayloadBytes: 64})
	require.ErrorIs(t, err, cdr.ErrLimitExceeded)

	// Craft unsupported RepresentationID.
	_, err = cdr.DecodePayload([]byte{0xFF, 0xFF, 0x00, 0x00}, &s)
	require.ErrorIs(t, err, cdr.ErrUnsupportedRep)

	// Craft invalid boolean value.
	decBool := cdr.NewDecoder(cdr.CDRLE, []byte{0x02})
	_, err = decBool.ReadBool()
	require.ErrorIs(t, err, cdr.ErrInvalidBool)
}

func TestComputeKeyHash(t *testing.T) {
	t.Parallel()

	short := cdr.ComputeKeyHash([]byte{1, 2, 3, 4})
	assert.Equal(t, [16]byte{1, 2, 3, 4}, short)

	long := cdr.ComputeKeyHash([]byte("this-key-is-definitely-longer-than-sixteen-bytes"))
	assert.NotEqual(t, [16]byte{}, long)
}

func FuzzDecodeXCDR(f *testing.F) {
	seed, _ := cdr.EncodePayload(cdr.XCDR2LE, &sampleStruct{Label: "seed", Payload: []byte{1, 2}})
	f.Add(seed)
	f.Add([]byte{0x00, 0x01, 0x00, 0x00, 0xFF, 0xFF, 0xFF, 0xFF})
	f.Add([]byte{})

	f.Fuzz(func(t *testing.T, data []byte) {
		var out sampleStruct
		_, _ = cdr.DecodePayloadWithLimits(data, &out, cdr.Limits{
			MaxPayloadBytes: 4096,
			MaxStringLen:    512,
			MaxSequenceLen:  256,
			MaxDepth:        8,
		})
	})
}
