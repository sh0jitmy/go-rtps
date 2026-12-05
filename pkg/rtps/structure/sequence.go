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

package structure

import (
	"fmt"

	"github.com/shjtmy/go-rtps/pkg/cdr"
)

// MaxBitmapBits is the OMG RTPS 2.3 Section 9.4.2.6 hard limit on SequenceNumberSet / FragmentNumberSet bitmaps.
const MaxBitmapBits = 256

// SequenceNumber is a 64-bit RTPS sequence number split into High (int32) and Low (uint32).
type SequenceNumber struct {
	High int32
	Low  uint32
}

// SequenceNumberUnknown is the sentinel unknown sequence number (-1, 0).
var SequenceNumberUnknown = SequenceNumber{High: -1, Low: 0}

// SeqFromInt64 creates a SequenceNumber from a 64-bit signed integer.
func SeqFromInt64(v int64) SequenceNumber {
	return SequenceNumber{
		High: int32(v >> 32),         // #nosec G115 -- RTPS 64-bit split representation.
		Low:  uint32(v & 0xFFFFFFFF), // #nosec G115 -- low 32 bits.
	}
}

// Value returns the combined 64-bit value.
func (s SequenceNumber) Value() int64 {
	return (int64(s.High) << 32) | int64(s.Low)
}

// Inc returns s + 1.
func (s SequenceNumber) Inc() SequenceNumber {
	return SeqFromInt64(s.Value() + 1)
}

// MarshalCDR encodes SequenceNumber as High(int32), Low(uint32).
func (s SequenceNumber) MarshalCDR(enc *cdr.Encoder) {
	enc.WriteInt32(s.High)
	enc.WriteUint32(s.Low)
}

// UnmarshalSequenceNumber decodes High(int32), Low(uint32).
func UnmarshalSequenceNumber(dec *cdr.Decoder) (SequenceNumber, error) {
	hi, err := dec.ReadInt32()
	if err != nil {
		return SequenceNumber{}, err
	}
	lo, err := dec.ReadUint32()
	if err != nil {
		return SequenceNumber{}, err
	}
	return SequenceNumber{High: hi, Low: lo}, nil
}

// SequenceNumberSet encodes a compact set of missing sequence numbers starting at Base.
type SequenceNumberSet struct {
	Base    SequenceNumber
	NumBits uint32
	Bitmap  []uint32 // Big-endian bit order within each uint32 per RTPS §9.4.2.6
}

// NewSequenceNumberSet builds a SequenceNumberSet from a base and list of missing sequence numbers.
func NewSequenceNumberSet(base SequenceNumber, missing []SequenceNumber) SequenceNumberSet {
	set := SequenceNumberSet{Base: base}
	var maxOffset uint32
	var validOffsets []uint32
	for _, seq := range missing {
		diff := seq.Value() - base.Value()
		if diff < 0 || diff >= MaxBitmapBits {
			continue
		}
		off := uint32(diff) // #nosec G115 -- checked in [0, 256).
		validOffsets = append(validOffsets, off)
		if off+1 > maxOffset {
			maxOffset = off + 1
		}
	}
	if maxOffset == 0 {
		return set
	}
	set.NumBits = maxOffset
	words := (maxOffset + 31) / 32
	set.Bitmap = make([]uint32, words)
	for _, off := range validOffsets {
		word := off / 32
		bit := 31 - (off % 32)
		set.Bitmap[word] |= 1 << bit
	}
	return set
}

// Missing returns all sequence numbers whose bit is set in the bitmap.
func (s SequenceNumberSet) Missing() []SequenceNumber {
	var out []SequenceNumber
	for i := uint32(0); i < s.NumBits; i++ {
		word := i / 32
		if int(word) >= len(s.Bitmap) {
			break
		}
		bit := 31 - (i % 32)
		if (s.Bitmap[word] & (1 << bit)) != 0 {
			out = append(out, SeqFromInt64(s.Base.Value()+int64(i)))
		}
	}
	return out
}

// MarshalCDR encodes SequenceNumberSet on wire.
func (s SequenceNumberSet) MarshalCDR(enc *cdr.Encoder) error {
	if s.NumBits > MaxBitmapBits {
		return fmt.Errorf("%w: SequenceNumberSet numBits %d > %d", cdr.ErrLimitExceeded, s.NumBits, MaxBitmapBits)
	}
	s.Base.MarshalCDR(enc)
	enc.WriteUint32(s.NumBits)
	words := (s.NumBits + 31) / 32
	for i := uint32(0); i < words; i++ {
		var w uint32
		if int(i) < len(s.Bitmap) {
			w = s.Bitmap[i]
		}
		enc.WriteUint32(w)
	}
	return nil
}

// UnmarshalSequenceNumberSet decodes SequenceNumberSet with strict RTPS 256-bit DoS defense.
func UnmarshalSequenceNumberSet(dec *cdr.Decoder) (SequenceNumberSet, error) {
	base, err := UnmarshalSequenceNumber(dec)
	if err != nil {
		return SequenceNumberSet{}, err
	}
	numBits, err := dec.ReadUint32()
	if err != nil {
		return SequenceNumberSet{}, err
	}
	if numBits > MaxBitmapBits {
		return SequenceNumberSet{}, fmt.Errorf("%w: SequenceNumberSet numBits %d > %d", cdr.ErrLimitExceeded, numBits, MaxBitmapBits)
	}
	words := (numBits + 31) / 32
	var bitmap []uint32
	if words > 0 {
		bitmap = make([]uint32, words)
		for i := uint32(0); i < words; i++ {
			w, err := dec.ReadUint32()
			if err != nil {
				return SequenceNumberSet{}, err
			}
			bitmap[i] = w
		}
	}
	return SequenceNumberSet{Base: base, NumBits: numBits, Bitmap: bitmap}, nil
}

// FragmentNumber identifies a 1-based fragment within a DATA_FRAG sequence.
type FragmentNumber uint32

// FragmentNumberSet encodes missing fragments starting at Base.
type FragmentNumberSet struct {
	Base    FragmentNumber
	NumBits uint32
	Bitmap  []uint32
}

// NewFragmentNumberSet constructs a FragmentNumberSet from a base and missing fragment numbers.
func NewFragmentNumberSet(base FragmentNumber, missing []FragmentNumber) FragmentNumberSet {
	set := FragmentNumberSet{Base: base}
	var maxOffset uint32
	var offsets []uint32
	for _, fn := range missing {
		if fn < base {
			continue
		}
		off := uint32(fn - base)
		if off >= MaxBitmapBits {
			continue
		}
		offsets = append(offsets, off)
		if off+1 > maxOffset {
			maxOffset = off + 1
		}
	}
	if maxOffset == 0 {
		return set
	}
	set.NumBits = maxOffset
	set.Bitmap = make([]uint32, (maxOffset+31)/32)
	for _, off := range offsets {
		set.Bitmap[off/32] |= 1 << (31 - (off % 32))
	}
	return set
}

// Missing returns all fragment numbers flagged in the bitmap.
func (f FragmentNumberSet) Missing() []FragmentNumber {
	var out []FragmentNumber
	for i := uint32(0); i < f.NumBits; i++ {
		if int(i/32) >= len(f.Bitmap) {
			break
		}
		if (f.Bitmap[i/32] & (1 << (31 - (i % 32)))) != 0 {
			out = append(out, f.Base+FragmentNumber(i))
		}
	}
	return out
}

// MarshalCDR encodes FragmentNumberSet on wire.
func (f FragmentNumberSet) MarshalCDR(enc *cdr.Encoder) error {
	if f.NumBits > MaxBitmapBits {
		return fmt.Errorf("%w: FragmentNumberSet numBits %d > %d", cdr.ErrLimitExceeded, f.NumBits, MaxBitmapBits)
	}
	enc.WriteUint32(uint32(f.Base))
	enc.WriteUint32(f.NumBits)
	words := (f.NumBits + 31) / 32
	for i := uint32(0); i < words; i++ {
		var w uint32
		if int(i) < len(f.Bitmap) {
			w = f.Bitmap[i]
		}
		enc.WriteUint32(w)
	}
	return nil
}

// UnmarshalFragmentNumberSet decodes FragmentNumberSet with strict 256-bit cap.
func UnmarshalFragmentNumberSet(dec *cdr.Decoder) (FragmentNumberSet, error) {
	base, err := dec.ReadUint32()
	if err != nil {
		return FragmentNumberSet{}, err
	}
	numBits, err := dec.ReadUint32()
	if err != nil {
		return FragmentNumberSet{}, err
	}
	if numBits > MaxBitmapBits {
		return FragmentNumberSet{}, fmt.Errorf("%w: FragmentNumberSet numBits %d > %d", cdr.ErrLimitExceeded, numBits, MaxBitmapBits)
	}
	words := (numBits + 31) / 32
	var bitmap []uint32
	if words > 0 {
		bitmap = make([]uint32, words)
		for i := uint32(0); i < words; i++ {
			w, err := dec.ReadUint32()
			if err != nil {
				return FragmentNumberSet{}, err
			}
			bitmap[i] = w
		}
	}
	return FragmentNumberSet{Base: FragmentNumber(base), NumBits: numBits, Bitmap: bitmap}, nil
}
