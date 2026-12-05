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

// Decoder reads CDR / XCDR1 / XCDR2 primitives from a byte slice with alignment and DoS bounds checks.
type Decoder struct {
	rep    RepresentationID
	order  binary.ByteOrder
	maxAln int
	buf    []byte
	pos    int
	limits Limits
	depth  int
}

// NewDecoder creates a CDR decoder with DefaultLimits.
func NewDecoder(rep RepresentationID, buf []byte) *Decoder {
	return NewDecoderWithLimits(rep, buf, DefaultLimits())
}

// NewDecoderWithLimits creates a CDR decoder enforcing custom Limits.
func NewDecoderWithLimits(rep RepresentationID, buf []byte, limits Limits) *Decoder {
	return &Decoder{
		rep:    rep,
		order:  rep.ByteOrder(),
		maxAln: rep.MaxAlignment(),
		buf:    buf,
		limits: limits.normalized(),
	}
}

// Representation returns the decoder's RepresentationID.
func (d *Decoder) Representation() RepresentationID { return d.rep }

// IsXCDR2 reports whether the decoder uses XCDR2 alignment and delimiters.
func (d *Decoder) IsXCDR2() bool { return d.rep.IsXCDR2() }

// Limits returns the active security limits.
func (d *Decoder) Limits() Limits { return d.limits }

// Offset returns the current byte offset within the buffer.
func (d *Decoder) Offset() int { return d.pos }

// Remaining returns the number of unread bytes.
func (d *Decoder) Remaining() int { return len(d.buf) - d.pos }

// EnterNested tracks recursion depth for nested structs/sequences to prevent stack exhaustion.
func (d *Decoder) EnterNested() error {
	d.depth++
	if d.depth > d.limits.MaxDepth {
		return fmt.Errorf("%w: nesting depth %d exceeds max %d", ErrLimitExceeded, d.depth, d.limits.MaxDepth)
	}
	return nil
}

// LeaveNested decrements the nesting depth counter.
func (d *Decoder) LeaveNested() {
	if d.depth > 0 {
		d.depth--
	}
}

// Align advances pos to the next alignment boundary (capped by XCDR max alignment).
func (d *Decoder) Align(n int) error {
	if n <= 1 {
		return nil
	}
	if n > d.maxAln {
		n = d.maxAln
	}
	rem := d.pos % n
	if rem == 0 {
		return nil
	}
	pad := n - rem
	if d.Remaining() < pad {
		return ErrUnexpectedEOF
	}
	d.pos += pad
	return nil
}

// ReadBool reads a 1-byte CDR boolean.
func (d *Decoder) ReadBool() (bool, error) {
	if d.Remaining() < 1 {
		return false, ErrUnexpectedEOF
	}
	b := d.buf[d.pos]
	d.pos++
	switch b {
	case 0:
		return false, nil
	case 1:
		return true, nil
	default:
		return false, fmt.Errorf("%w: 0x%02x", ErrInvalidBool, b)
	}
}

// ReadUint8 reads an unsigned 8-bit integer.
func (d *Decoder) ReadUint8() (uint8, error) {
	if d.Remaining() < 1 {
		return 0, ErrUnexpectedEOF
	}
	v := d.buf[d.pos]
	d.pos++
	return v, nil
}

// ReadInt8 reads a signed 8-bit integer.
func (d *Decoder) ReadInt8() (int8, error) {
	v, err := d.ReadUint8()
	return int8(v), err // #nosec G115 -- two's complement wire representation.
}

// ReadUint16 reads an aligned 16-bit unsigned integer.
func (d *Decoder) ReadUint16() (uint16, error) {
	if err := d.Align(2); err != nil {
		return 0, err
	}
	if d.Remaining() < 2 {
		return 0, ErrUnexpectedEOF
	}
	v := d.order.Uint16(d.buf[d.pos : d.pos+2])
	d.pos += 2
	return v, nil
}

// ReadInt16 reads an aligned 16-bit signed integer.
func (d *Decoder) ReadInt16() (int16, error) {
	v, err := d.ReadUint16()
	return int16(v), err // #nosec G115 -- two's complement wire representation.
}

// ReadUint32 reads an aligned 32-bit unsigned integer.
func (d *Decoder) ReadUint32() (uint32, error) {
	if err := d.Align(4); err != nil {
		return 0, err
	}
	if d.Remaining() < 4 {
		return 0, ErrUnexpectedEOF
	}
	v := d.order.Uint32(d.buf[d.pos : d.pos+4])
	d.pos += 4
	return v, nil
}

// ReadInt32 reads an aligned 32-bit signed integer.
func (d *Decoder) ReadInt32() (int32, error) {
	v, err := d.ReadUint32()
	return int32(v), err // #nosec G115 -- two's complement wire representation.
}

// ReadUint64 reads an aligned 64-bit unsigned integer.
func (d *Decoder) ReadUint64() (uint64, error) {
	if err := d.Align(8); err != nil {
		return 0, err
	}
	if d.Remaining() < 8 {
		return 0, ErrUnexpectedEOF
	}
	v := d.order.Uint64(d.buf[d.pos : d.pos+8])
	d.pos += 8
	return v, nil
}

// ReadInt64 reads an aligned 64-bit signed integer.
func (d *Decoder) ReadInt64() (int64, error) {
	v, err := d.ReadUint64()
	return int64(v), err // #nosec G115 -- two's complement wire representation.
}

// ReadFloat32 reads an aligned IEEE-754 32-bit float.
func (d *Decoder) ReadFloat32() (float32, error) {
	v, err := d.ReadUint32()
	if err != nil {
		return 0, err
	}
	return math.Float32frombits(v), nil
}

// ReadFloat64 reads an aligned IEEE-754 64-bit float.
func (d *Decoder) ReadFloat64() (float64, error) {
	v, err := d.ReadUint64()
	if err != nil {
		return 0, err
	}
	return math.Float64frombits(v), nil
}

// ReadBytes reads exactly n raw bytes into a newly allocated copy.
func (d *Decoder) ReadBytes(n int) ([]byte, error) {
	if n < 0 || n > d.limits.MaxPayloadBytes {
		return nil, fmt.Errorf("%w: read length %d exceeds max %d", ErrLimitExceeded, n, d.limits.MaxPayloadBytes)
	}
	if d.Remaining() < n {
		return nil, ErrUnexpectedEOF
	}
	out := make([]byte, n)
	copy(out, d.buf[d.pos:d.pos+n])
	d.pos += n
	return out, nil
}

// ReadSequenceLen reads and validates a CDR sequence length against both schema bound and security limits.
// minElemBytes is the minimum encoded byte size of a single element (used to reject impossible lengths before allocation).
func (d *Decoder) ReadSequenceLen(schemaMax int, minElemBytes int) (int, error) {
	rawLen, err := d.ReadUint32()
	if err != nil {
		return 0, err
	}
	limit := d.limits.MaxSequenceLen
	if schemaMax > 0 && schemaMax < limit {
		limit = schemaMax
	}
	if limit < 0 || uint64(rawLen) > uint64(limit) { // #nosec G115 -- limit >= 0 verified above.
		return 0, fmt.Errorf("%w: sequence length %d exceeds limit %d", ErrLimitExceeded, rawLen, limit)
	}
	n := int(rawLen)
	if minElemBytes > 0 && n > d.Remaining()/minElemBytes {
		return 0, fmt.Errorf("%w: sequence length %d exceeds remaining %d bytes", ErrUnexpectedEOF, n, d.Remaining())
	}
	return n, nil
}

// ReadOctetSeq reads a CDR sequence<octet> with defensive bounds checks.
func (d *Decoder) ReadOctetSeq(schemaMax int) ([]byte, error) {
	n, err := d.ReadSequenceLen(schemaMax, 1)
	if err != nil {
		return nil, err
	}
	return d.ReadBytes(n)
}

// ReadString reads a NUL-terminated CDR string enforcing MaxStringLen.
func (d *Decoder) ReadString() (string, error) {
	return d.ReadBoundedString(0)
}

// ReadBoundedString reads a NUL-terminated CDR string enforcing both schemaMax and MaxStringLen.
func (d *Decoder) ReadBoundedString(schemaMax int) (string, error) {
	rawLen, err := d.ReadUint32()
	if err != nil {
		return "", err
	}
	if rawLen == 0 {
		// Some legacy writers emit 0 for empty string; treat 0 as empty string safely.
		return "", nil
	}
	limit := d.limits.MaxStringLen
	if schemaMax > 0 && schemaMax < limit {
		limit = schemaMax
	}
	// rawLen includes the NUL terminator.
	if limit < 0 || uint64(rawLen-1) > uint64(limit) { // #nosec G115 -- limit >= 0 verified above.
		return "", fmt.Errorf("%w: string length %d exceeds limit %d", ErrLimitExceeded, rawLen-1, limit)
	}
	n := int(rawLen)
	if d.Remaining() < n {
		return "", ErrUnexpectedEOF
	}
	slice := d.buf[d.pos : d.pos+n]
	d.pos += n
	if slice[n-1] != 0 {
		return "", ErrInvalidString
	}
	return string(slice[:n-1]), nil
}

// ReadDelimited creates a sub-decoder bounded by an XCDR2 4-byte DHEADER and advances the parent past it.
func (d *Decoder) ReadDelimited() (*Decoder, error) {
	if err := d.EnterNested(); err != nil {
		return nil, err
	}
	bodyLen, err := d.ReadUint32()
	if err != nil {
		d.LeaveNested()
		return nil, err
	}
	rem := d.Remaining()
	if rem < 0 || uint64(bodyLen) > uint64(rem) { // #nosec G115 -- rem >= 0 verified above.
		d.LeaveNested()
		return nil, fmt.Errorf("%w: delimited length %d exceeds remaining %d", ErrInvalidDelimiter, bodyLen, rem)
	}
	n := int(bodyLen)
	sub := &Decoder{
		rep:    d.rep,
		order:  d.order,
		maxAln: d.maxAln,
		buf:    d.buf[d.pos : d.pos+n],
		limits: d.limits,
		depth:  d.depth,
	}
	d.pos += n
	d.LeaveNested()
	return sub, nil
}
