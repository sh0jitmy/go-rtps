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

package cdr

import (
	"encoding/binary"
	"fmt"
	"math"
)

// Encoder writes CDR / XCDR1 / XCDR2 primitives to a byte buffer with alignment tracking.
type Encoder struct {
	rep    RepresentationID
	order  binary.ByteOrder
	maxAln int
	origin int
	buf    []byte
}

// NewEncoder creates a new CDR encoder writing into buf (appending to existing bytes).
func NewEncoder(rep RepresentationID, buf []byte) *Encoder {
	return &Encoder{
		rep:    rep,
		order:  rep.ByteOrder(),
		maxAln: rep.MaxAlignment(),
		origin: len(buf),
		buf:    buf,
	}
}

// Representation returns the encoder's RepresentationID.
func (e *Encoder) Representation() RepresentationID { return e.rep }

// IsXCDR2 reports whether the encoder uses XCDR2 alignment and delimiters.
func (e *Encoder) IsXCDR2() bool { return e.rep.IsXCDR2() }

// Bytes returns the encoded byte slice.
func (e *Encoder) Bytes() []byte { return e.buf }

// Len returns the number of bytes written since origin.
func (e *Encoder) Len() int { return len(e.buf) - e.origin }

// Align pads the buffer with zero bytes to the requested boundary (capped by XCDR max alignment).
func (e *Encoder) Align(n int) {
	if n <= 1 {
		return
	}
	if n > e.maxAln {
		n = e.maxAln
	}
	rel := len(e.buf) - e.origin
	rem := rel % n
	if rem == 0 {
		return
	}
	pad := n - rem
	for range pad {
		e.buf = append(e.buf, 0)
	}
}

// WriteBool writes a 1-byte CDR boolean (0 or 1).
func (e *Encoder) WriteBool(v bool) {
	if v {
		e.buf = append(e.buf, 1)
	} else {
		e.buf = append(e.buf, 0)
	}
}

// WriteUint8 writes an unsigned 8-bit integer.
func (e *Encoder) WriteUint8(v uint8) {
	e.buf = append(e.buf, v)
}

// WriteInt8 writes a signed 8-bit integer.
func (e *Encoder) WriteInt8(v int8) {
	e.buf = append(e.buf, byte(v)) // #nosec G115 -- two's complement wire representation.
}

// WriteUint16 writes an aligned 16-bit unsigned integer.
func (e *Encoder) WriteUint16(v uint16) {
	e.Align(2)
	var tmp [2]byte
	e.order.PutUint16(tmp[:], v)
	e.buf = append(e.buf, tmp[:]...)
}

// WriteInt16 writes an aligned 16-bit signed integer.
func (e *Encoder) WriteInt16(v int16) {
	e.WriteUint16(uint16(v)) // #nosec G115 -- two's complement wire representation.
}

// WriteUint32 writes an aligned 32-bit unsigned integer.
func (e *Encoder) WriteUint32(v uint32) {
	e.Align(4)
	var tmp [4]byte
	e.order.PutUint32(tmp[:], v)
	e.buf = append(e.buf, tmp[:]...)
}

// WriteInt32 writes an aligned 32-bit signed integer.
func (e *Encoder) WriteInt32(v int32) {
	e.WriteUint32(uint32(v)) // #nosec G115 -- two's complement wire representation.
}

// WriteUint64 writes an aligned 64-bit unsigned integer.
func (e *Encoder) WriteUint64(v uint64) {
	e.Align(8)
	var tmp [8]byte
	e.order.PutUint64(tmp[:], v)
	e.buf = append(e.buf, tmp[:]...)
}

// WriteInt64 writes an aligned 64-bit signed integer.
func (e *Encoder) WriteInt64(v int64) {
	e.WriteUint64(uint64(v)) // #nosec G115 -- two's complement wire representation.
}

// WriteFloat32 writes an aligned IEEE-754 32-bit float.
func (e *Encoder) WriteFloat32(v float32) {
	e.WriteUint32(math.Float32bits(v))
}

// WriteFloat64 writes an aligned IEEE-754 64-bit float.
func (e *Encoder) WriteFloat64(v float64) {
	e.WriteUint64(math.Float64bits(v))
}

// WriteBytes writes raw bytes without length prefix.
func (e *Encoder) WriteBytes(b []byte) {
	e.buf = append(e.buf, b...)
}

// WriteOctetSeq writes a CDR sequence<octet> (uint32 length + raw bytes).
func (e *Encoder) WriteOctetSeq(b []byte) error {
	if len(b) > math.MaxUint32 {
		return fmt.Errorf("%w: octet sequence too large", ErrLimitExceeded)
	}
	e.WriteUint32(uint32(len(b))) // #nosec G115 -- checked against math.MaxUint32.
	e.buf = append(e.buf, b...)
	return nil
}

// WriteString writes a CDR string (uint32 length including trailing NUL + UTF-8 bytes + 0x00).
func (e *Encoder) WriteString(s string) error {
	if len(s)+1 > math.MaxUint32 {
		return fmt.Errorf("%w: string length overflow", ErrLimitExceeded)
	}
	e.WriteUint32(uint32(len(s) + 1)) // #nosec G115 -- checked against math.MaxUint32.
	e.buf = append(e.buf, s...)
	e.buf = append(e.buf, 0)
	return nil
}

// WriteBoundedString validates len(s) <= maxLen (when maxLen > 0) before encoding.
func (e *Encoder) WriteBoundedString(s string, maxLen int) error {
	if maxLen > 0 && len(s) > maxLen {
		return fmt.Errorf("%w: string length %d exceeds bound %d", ErrLimitExceeded, len(s), maxLen)
	}
	return e.WriteString(s)
}

// BeginDelimited reserves a 4-byte XCDR2 DHEADER (used for @appendable structs in D_CDR2/XCDR2).
// Returns a token that must be passed to EndDelimited.
func (e *Encoder) BeginDelimited() int {
	e.Align(4)
	pos := len(e.buf)
	e.buf = append(e.buf, 0, 0, 0, 0)
	return pos
}

// EndDelimited backfills the 4-byte XCDR2 DHEADER reserved by BeginDelimited.
func (e *Encoder) EndDelimited(headerPos int) error {
	if headerPos < e.origin || headerPos+4 > len(e.buf) {
		return ErrInvalidDelimiter
	}
	bodyLen := len(e.buf) - (headerPos + 4)
	if bodyLen > math.MaxUint32 {
		return fmt.Errorf("%w: delimited block too large", ErrLimitExceeded)
	}
	e.order.PutUint32(e.buf[headerPos:headerPos+4], uint32(bodyLen)) // #nosec G115 -- checked against math.MaxUint32.
	return nil
}
