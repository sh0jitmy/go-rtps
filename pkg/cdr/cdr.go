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

// Package cdr implements OMG Common Data Representation (XCDR1 and XCDR2)
// serialization with strict bounds checking against untrusted network input.
package cdr

import (
	"crypto/md5" // #nosec G501 -- OMG RTPS 2.3 Section 9.6.3.8 mandates MD5 for key hashes exceeding 16 bytes.
	"encoding/binary"
	"errors"
	"fmt"
	"sync"
)

// RepresentationID identifies the OMG CDR / XCDR encapsulation scheme (2 bytes, big-endian on wire).
type RepresentationID uint16

const (
	// CDRBE is XCDR1 Big-Endian (0x0000).
	CDRBE RepresentationID = 0x0000
	// CDRLE is XCDR1 Little-Endian (0x0001).
	CDRLE RepresentationID = 0x0001
	// PLCDRBE is Parameter List XCDR1 Big-Endian (0x0002).
	PLCDRBE RepresentationID = 0x0002
	// PLCDRLE is Parameter List XCDR1 Little-Endian (0x0003).
	PLCDRLE RepresentationID = 0x0003

	// XCDR2BE is Plain XCDR2 Big-Endian (0x0006).
	XCDR2BE RepresentationID = 0x0006
	// XCDR2LE is Plain XCDR2 Little-Endian (0x0007).
	XCDR2LE RepresentationID = 0x0007
	// DCDR2BE is Delimited XCDR2 Big-Endian (0x0008), used for @appendable types in OpenDDS.
	DCDR2BE RepresentationID = 0x0008
	// DCDR2LE is Delimited XCDR2 Little-Endian (0x0009), used for @appendable types in OpenDDS.
	DCDR2LE RepresentationID = 0x0009
	// PLCDR2BE is Parameter List XCDR2 Big-Endian (0x000a), used for @mutable types.
	PLCDR2BE RepresentationID = 0x000a
	// PLCDR2LE is Parameter List XCDR2 Little-Endian (0x000b), used for @mutable types.
	PLCDR2LE RepresentationID = 0x000b
)

// EncapsulationHeaderSize is the 4-byte RTPS SerializedPayload encapsulation header.
const EncapsulationHeaderSize = 4

// Common errors returned by CDR encoding and decoding operations.
var (
	ErrUnexpectedEOF         = errors.New("cdr: unexpected end of buffer")
	ErrUnsupportedRep        = errors.New("cdr: unsupported representation id")
	ErrLimitExceeded         = errors.New("cdr: security limit exceeded")
	ErrInvalidString         = errors.New("cdr: string missing NUL terminator or zero length")
	ErrInvalidBool           = errors.New("cdr: invalid boolean byte value")
	ErrInvalidDelimiter      = errors.New("cdr: invalid XCDR2 delimited length")
	ErrUnclosedDelimitedBody = errors.New("cdr: unclosed delimited block")
)

// ByteOrder returns the binary.ByteOrder for this RepresentationID.
func (r RepresentationID) ByteOrder() binary.ByteOrder {
	switch r {
	case CDRBE, PLCDRBE, XCDR2BE, DCDR2BE, PLCDR2BE:
		return binary.BigEndian
	default:
		return binary.LittleEndian
	}
}

// IsLittleEndian reports whether the representation uses little-endian byte order.
func (r RepresentationID) IsLittleEndian() bool {
	return r.ByteOrder() == binary.LittleEndian
}

// IsXCDR2 reports whether the representation follows XCDR2 alignment rules (max 4-byte alignment).
func (r RepresentationID) IsXCDR2() bool {
	switch r {
	case XCDR2BE, XCDR2LE, DCDR2BE, DCDR2LE, PLCDR2BE, PLCDR2LE:
		return true
	default:
		return false
	}
}

// IsValid reports whether r is a recognized OMG CDR/XCDR representation identifier.
func (r RepresentationID) IsValid() bool {
	switch r {
	case CDRBE, CDRLE, PLCDRBE, PLCDRLE, XCDR2BE, XCDR2LE, DCDR2BE, DCDR2LE, PLCDR2BE, PLCDR2LE:
		return true
	default:
		return false
	}
}

// MaxAlignment returns 4 for XCDR2 and 8 for XCDR1.
func (r RepresentationID) MaxAlignment() int {
	if r.IsXCDR2() {
		return 4
	}
	return 8
}

// String returns a human-readable name of the representation.
func (r RepresentationID) String() string {
	switch r {
	case CDRBE:
		return "CDR_BE"
	case CDRLE:
		return "CDR_LE"
	case PLCDRBE:
		return "PL_CDR_BE"
	case PLCDRLE:
		return "PL_CDR_LE"
	case XCDR2BE:
		return "XCDR2_BE"
	case XCDR2LE:
		return "XCDR2_LE"
	case DCDR2BE:
		return "D_CDR2_BE"
	case DCDR2LE:
		return "D_CDR2_LE"
	case PLCDR2BE:
		return "PL_CDR2_BE"
	case PLCDR2LE:
		return "PL_CDR2_LE"
	default:
		return fmt.Sprintf("UNKNOWN(0x%04x)", uint16(r))
	}
}

// Limits defines defensive bounds enforced during decoding to prevent OOM and amplification attacks.
type Limits struct {
	MaxPayloadBytes int
	MaxStringLen    int
	MaxSequenceLen  int
	MaxDepth        int
}

// DefaultLimits returns conservative production-safe decoding bounds.
func DefaultLimits() Limits {
	return Limits{
		MaxPayloadBytes: 16 * 1024 * 1024, // 16 MiB
		MaxStringLen:    1024 * 1024,      // 1 MiB
		MaxSequenceLen:  65536,            // 64K elements
		MaxDepth:        32,
	}
}

func (l Limits) normalized() Limits {
	def := DefaultLimits()
	if l.MaxPayloadBytes <= 0 {
		l.MaxPayloadBytes = def.MaxPayloadBytes
	}
	if l.MaxStringLen <= 0 {
		l.MaxStringLen = def.MaxStringLen
	}
	if l.MaxSequenceLen <= 0 {
		l.MaxSequenceLen = def.MaxSequenceLen
	}
	if l.MaxDepth <= 0 {
		l.MaxDepth = def.MaxDepth
	}
	return l
}

// Marshaler is implemented by IDL/MSG-generated types for zero-reflection CDR encoding.
type Marshaler interface {
	MarshalCDR(enc *Encoder) error
}

// Unmarshaler is implemented by IDL/MSG-generated types for zero-reflection CDR decoding.
type Unmarshaler interface {
	UnmarshalCDR(dec *Decoder) error
}

// TopicType is implemented by DDS topic types generated by rtps-idl.
type TopicType interface {
	Marshaler
	Unmarshaler
	TypeName() string
}

// KeyedType is optionally implemented by topic types with @key fields.
type KeyedType interface {
	TopicType
	KeyHash() ([16]byte, error)
}

var encoderBufPool = sync.Pool{
	New: func() any {
		b := make([]byte, 0, 512)
		return &b
	},
}

// EncodePayload encodes v into a complete RTPS SerializedPayload including the 4-byte encapsulation header.
func EncodePayload(rep RepresentationID, v Marshaler) ([]byte, error) {
	if !rep.IsValid() {
		return nil, fmt.Errorf("%w: 0x%04x", ErrUnsupportedRep, uint16(rep))
	}
	bp := encoderBufPool.Get().(*[]byte)
	buf := (*bp)[:0]

	// 4-byte encapsulation header: RepID (BE) + 2 zero option bytes.
	buf = binary.BigEndian.AppendUint16(buf, uint16(rep))
	buf = append(buf, 0x00, 0x00)

	enc := NewEncoder(rep, buf)
	enc.origin = EncapsulationHeaderSize
	if err := v.MarshalCDR(enc); err != nil {
		*bp = buf[:0]
		encoderBufPool.Put(bp)
		return nil, err
	}

	out := make([]byte, len(enc.buf))
	copy(out, enc.buf)

	if cap(enc.buf) <= 64*1024 {
		*bp = enc.buf[:0]
		encoderBufPool.Put(bp)
	}
	return out, nil
}

// DecodePayload parses the 4-byte encapsulation header and decodes v with DefaultLimits.
func DecodePayload(raw []byte, v Unmarshaler) (RepresentationID, error) {
	return DecodePayloadWithLimits(raw, v, DefaultLimits())
}

// DecodePayloadWithLimits parses the 4-byte encapsulation header and decodes v under custom security limits.
func DecodePayloadWithLimits(raw []byte, v Unmarshaler, limits Limits) (RepresentationID, error) {
	lim := limits.normalized()
	if len(raw) > lim.MaxPayloadBytes {
		return 0, fmt.Errorf("%w: payload size %d exceeds max %d", ErrLimitExceeded, len(raw), lim.MaxPayloadBytes)
	}
	if len(raw) < EncapsulationHeaderSize {
		return 0, fmt.Errorf("%w: payload shorter than 4-byte encapsulation header", ErrUnexpectedEOF)
	}
	rep := RepresentationID(binary.BigEndian.Uint16(raw[0:2]))
	if !rep.IsValid() {
		return 0, fmt.Errorf("%w: 0x%04x", ErrUnsupportedRep, uint16(rep))
	}

	dec := NewDecoderWithLimits(rep, raw[EncapsulationHeaderSize:], lim)
	if err := v.UnmarshalCDR(dec); err != nil {
		return rep, err
	}
	return rep, nil
}

// ComputeKeyHash computes the RTPS 2.3 Section 9.6.3.8 16-byte KeyHash from big-endian CDR-encoded key bytes.
func ComputeKeyHash(rawKey []byte) [16]byte {
	var out [16]byte
	if len(rawKey) <= 16 {
		copy(out[:], rawKey)
		return out
	}
	// #nosec G401 -- OMG RTPS 2.3 Section 9.6.3.8 specifies MD5 for key hashes > 16 bytes.
	return md5.Sum(rawKey)
}
