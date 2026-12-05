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

package messages

import (
	"fmt"

	"github.com/shjtmy/go-rtps/pkg/cdr"
	"github.com/shjtmy/go-rtps/pkg/rtps/structure"
)

// Data represents an RTPS DATA submessage (0x15).
type Data struct {
	LittleEndian      bool
	ReaderID          structure.EntityID
	WriterID          structure.EntityID
	WriterSN          structure.SequenceNumber
	InlineQoS         ParameterList
	SerializedPayload []byte // Includes 4-byte encapsulation header
	IsKeyOnly         bool
}

func (d *Data) Kind() SubmessageKind { return SubmessageData }

func (d *Data) Flags() uint8 {
	var f uint8
	if d.LittleEndian {
		f |= FlagEndianness
	}
	if len(d.InlineQoS) > 0 {
		f |= FlagInlineQos
	}
	if len(d.SerializedPayload) > 0 {
		if d.IsKeyOnly {
			f |= FlagKey
		} else {
			f |= FlagData
		}
	}
	return f
}

func (d *Data) MarshalBody(enc *cdr.Encoder) error {
	enc.WriteUint16(0)  // extraFlags
	enc.WriteUint16(16) // octetsToInlineQos (fixed 16 bytes: readerId + writerId + writerSN)
	enc.WriteBytes(d.ReaderID[:])
	enc.WriteBytes(d.WriterID[:])
	d.WriterSN.MarshalCDR(enc)
	if len(d.InlineQoS) > 0 {
		if err := d.InlineQoS.MarshalCDR(enc); err != nil {
			return err
		}
	}
	if len(d.SerializedPayload) > 0 {
		enc.WriteBytes(d.SerializedPayload)
	}
	return nil
}

// DataFrag represents an RTPS DATA_FRAG submessage (0x16) for large payloads exceeding MTU.
type DataFrag struct {
	LittleEndian      bool
	ReaderID          structure.EntityID
	WriterID          structure.EntityID
	WriterSN          structure.SequenceNumber
	FragmentStartNum  structure.FragmentNumber
	FragmentsInSubmsg uint16
	FragmentSize      uint16
	SampleSize        uint32
	InlineQoS         ParameterList
	SerializedPayload []byte
	IsKeyOnly         bool
}

func (d *DataFrag) Kind() SubmessageKind { return SubmessageDataFrag }

func (d *DataFrag) Flags() uint8 {
	var f uint8
	if d.LittleEndian {
		f |= FlagEndianness
	}
	if len(d.InlineQoS) > 0 {
		f |= FlagInlineQos
	}
	if d.IsKeyOnly {
		f |= FlagKey
	}
	return f
}

func (d *DataFrag) MarshalBody(enc *cdr.Encoder) error {
	enc.WriteUint16(0)  // extraFlags
	enc.WriteUint16(28) // octetsToInlineQos
	enc.WriteBytes(d.ReaderID[:])
	enc.WriteBytes(d.WriterID[:])
	d.WriterSN.MarshalCDR(enc)
	enc.WriteUint32(uint32(d.FragmentStartNum))
	enc.WriteUint16(d.FragmentsInSubmsg)
	enc.WriteUint16(d.FragmentSize)
	enc.WriteUint32(d.SampleSize)
	if len(d.InlineQoS) > 0 {
		if err := d.InlineQoS.MarshalCDR(enc); err != nil {
			return err
		}
	}
	enc.WriteBytes(d.SerializedPayload)
	return nil
}

// Heartbeat represents an RTPS HEARTBEAT submessage (0x07).
type Heartbeat struct {
	LittleEndian bool
	Final        bool
	Liveliness   bool
	ReaderID     structure.EntityID
	WriterID     structure.EntityID
	FirstSN      structure.SequenceNumber
	LastSN       structure.SequenceNumber
	Count        structure.Count
}

func (h *Heartbeat) Kind() SubmessageKind { return SubmessageHeartbeat }

func (h *Heartbeat) Flags() uint8 {
	var f uint8
	if h.LittleEndian {
		f |= FlagEndianness
	}
	if h.Final {
		f |= FlagFinal
	}
	if h.Liveliness {
		f |= FlagLiveliness
	}
	return f
}

func (h *Heartbeat) MarshalBody(enc *cdr.Encoder) error {
	enc.WriteBytes(h.ReaderID[:])
	enc.WriteBytes(h.WriterID[:])
	h.FirstSN.MarshalCDR(enc)
	h.LastSN.MarshalCDR(enc)
	enc.WriteInt32(int32(h.Count))
	return nil
}

// HeartbeatFrag represents an RTPS HEARTBEAT_FRAG submessage (0x13).
type HeartbeatFrag struct {
	LittleEndian bool
	ReaderID     structure.EntityID
	WriterID     structure.EntityID
	WriterSN     structure.SequenceNumber
	LastFragNum  structure.FragmentNumber
	Count        structure.Count
}

func (h *HeartbeatFrag) Kind() SubmessageKind { return SubmessageHeartbeatFrag }

func (h *HeartbeatFrag) Flags() uint8 {
	if h.LittleEndian {
		return FlagEndianness
	}
	return 0
}

func (h *HeartbeatFrag) MarshalBody(enc *cdr.Encoder) error {
	enc.WriteBytes(h.ReaderID[:])
	enc.WriteBytes(h.WriterID[:])
	h.WriterSN.MarshalCDR(enc)
	enc.WriteUint32(uint32(h.LastFragNum))
	enc.WriteInt32(int32(h.Count))
	return nil
}

// AckNack represents an RTPS ACKNACK submessage (0x06).
type AckNack struct {
	LittleEndian bool
	Final        bool
	ReaderID     structure.EntityID
	WriterID     structure.EntityID
	ReaderSNSet  structure.SequenceNumberSet
	Count        structure.Count
}

func (a *AckNack) Kind() SubmessageKind { return SubmessageAckNack }

func (a *AckNack) Flags() uint8 {
	var f uint8
	if a.LittleEndian {
		f |= FlagEndianness
	}
	if a.Final {
		f |= FlagFinal
	}
	return f
}

func (a *AckNack) MarshalBody(enc *cdr.Encoder) error {
	enc.WriteBytes(a.ReaderID[:])
	enc.WriteBytes(a.WriterID[:])
	if err := a.ReaderSNSet.MarshalCDR(enc); err != nil {
		return err
	}
	enc.WriteInt32(int32(a.Count))
	return nil
}

// NackFrag represents an RTPS NACK_FRAG submessage (0x12).
type NackFrag struct {
	LittleEndian  bool
	ReaderID      structure.EntityID
	WriterID      structure.EntityID
	WriterSN      structure.SequenceNumber
	FragmentState structure.FragmentNumberSet
	Count         structure.Count
}

func (n *NackFrag) Kind() SubmessageKind { return SubmessageNackFrag }

func (n *NackFrag) Flags() uint8 {
	if n.LittleEndian {
		return FlagEndianness
	}
	return 0
}

func (n *NackFrag) MarshalBody(enc *cdr.Encoder) error {
	enc.WriteBytes(n.ReaderID[:])
	enc.WriteBytes(n.WriterID[:])
	n.WriterSN.MarshalCDR(enc)
	if err := n.FragmentState.MarshalCDR(enc); err != nil {
		return err
	}
	enc.WriteInt32(int32(n.Count))
	return nil
}

// Gap represents an RTPS GAP submessage (0x08).
type Gap struct {
	LittleEndian bool
	ReaderID     structure.EntityID
	WriterID     structure.EntityID
	GapStart     structure.SequenceNumber
	GapList      structure.SequenceNumberSet
}

func (g *Gap) Kind() SubmessageKind { return SubmessageGap }

func (g *Gap) Flags() uint8 {
	if g.LittleEndian {
		return FlagEndianness
	}
	return 0
}

func (g *Gap) MarshalBody(enc *cdr.Encoder) error {
	enc.WriteBytes(g.ReaderID[:])
	enc.WriteBytes(g.WriterID[:])
	g.GapStart.MarshalCDR(enc)
	return g.GapList.MarshalCDR(enc)
}

// InfoTimestamp represents an RTPS INFO_TS submessage (0x09).
type InfoTimestamp struct {
	LittleEndian bool
	Invalidate   bool
	Timestamp    structure.Time
}

func (it *InfoTimestamp) Kind() SubmessageKind { return SubmessageInfoTS }

func (it *InfoTimestamp) Flags() uint8 {
	var f uint8
	if it.LittleEndian {
		f |= FlagEndianness
	}
	if it.Invalidate {
		f |= FlagInvalidate
	}
	return f
}

func (it *InfoTimestamp) MarshalBody(enc *cdr.Encoder) error {
	if !it.Invalidate {
		enc.WriteInt32(it.Timestamp.Seconds)
		enc.WriteUint32(it.Timestamp.Fraction)
	}
	return nil
}

// InfoDestination represents an RTPS INFO_DST submessage (0x0E).
type InfoDestination struct {
	LittleEndian bool
	GuidPrefix   structure.GuidPrefix
}

func (id *InfoDestination) Kind() SubmessageKind { return SubmessageInfoDST }

func (id *InfoDestination) Flags() uint8 {
	if id.LittleEndian {
		return FlagEndianness
	}
	return 0
}

func (id *InfoDestination) MarshalBody(enc *cdr.Encoder) error {
	enc.WriteBytes(id.GuidPrefix[:])
	return nil
}

// InfoSource represents an RTPS INFO_SRC submessage (0x0C).
type InfoSource struct {
	LittleEndian bool
	Version      structure.ProtocolVersion
	VendorID     structure.VendorID
	GuidPrefix   structure.GuidPrefix
}

func (is *InfoSource) Kind() SubmessageKind { return SubmessageInfoSRC }

func (is *InfoSource) Flags() uint8 {
	if is.LittleEndian {
		return FlagEndianness
	}
	return 0
}

func (is *InfoSource) MarshalBody(enc *cdr.Encoder) error {
	enc.WriteUint32(0) // unused
	enc.WriteUint8(is.Version.Major)
	enc.WriteUint8(is.Version.Minor)
	enc.WriteBytes(is.VendorID[:])
	enc.WriteBytes(is.GuidPrefix[:])
	return nil
}

// InfoReply represents an RTPS INFO_REPLY submessage (0x0F).
type InfoReply struct {
	LittleEndian     bool
	UnicastLocators  []structure.Locator
	MulticastLocator []structure.Locator
}

func (ir *InfoReply) Kind() SubmessageKind { return SubmessageInfoReply }

func (ir *InfoReply) Flags() uint8 {
	var f uint8
	if ir.LittleEndian {
		f |= FlagEndianness
	}
	if len(ir.MulticastLocator) > 0 {
		f |= 1 << 1
	}
	return f
}

func (ir *InfoReply) MarshalBody(enc *cdr.Encoder) error {
	enc.WriteUint32(uint32(len(ir.UnicastLocators))) // #nosec G115 -- locator count is small.
	for _, l := range ir.UnicastLocators {
		l.MarshalCDR(enc)
	}
	if len(ir.MulticastLocator) > 0 {
		enc.WriteUint32(uint32(len(ir.MulticastLocator))) // #nosec G115 -- locator count is small.
		for _, l := range ir.MulticastLocator {
			l.MarshalCDR(enc)
		}
	}
	return nil
}

// Pad represents an RTPS PAD submessage (0x01).
type Pad struct {
	LittleEndian bool
}

func (p *Pad) Kind() SubmessageKind { return SubmessagePad }
func (p *Pad) Flags() uint8 {
	if p.LittleEndian {
		return FlagEndianness
	}
	return 0
}
func (p *Pad) MarshalBody(*cdr.Encoder) error { return nil }

// CryptoHeader represents the OMG DDS-Security CryptoHeader (TransformIdentifier + IV/SessionID).
type CryptoHeader struct {
	TransformKind  [4]byte // e.g. AES256-GCM = {0,0,0,4}
	TransformKeyID [4]byte
	SessionID      [4]byte
	InitVectorSfx  [8]byte
}

// SecPrefix represents DDS-Security SEC_PREFIX (0x31) or SRTPS_PREFIX (0x33).
type SecPrefix struct {
	LittleEndian bool
	IsSRTPS      bool
	Header       CryptoHeader
}

func (s *SecPrefix) Kind() SubmessageKind {
	if s.IsSRTPS {
		return SubmessageSRTPSPrefix
	}
	return SubmessageSecPrefix
}

func (s *SecPrefix) Flags() uint8 {
	if s.LittleEndian {
		return FlagEndianness
	}
	return 0
}

func (s *SecPrefix) MarshalBody(enc *cdr.Encoder) error {
	enc.WriteBytes(s.Header.TransformKind[:])
	enc.WriteBytes(s.Header.TransformKeyID[:])
	enc.WriteBytes(s.Header.SessionID[:])
	enc.WriteBytes(s.Header.InitVectorSfx[:])
	return nil
}

// SecBody represents DDS-Security SEC_BODY (0x30) carrying encrypted ciphertext.
type SecBody struct {
	LittleEndian bool
	Ciphertext   []byte
}

func (s *SecBody) Kind() SubmessageKind { return SubmessageSecBody }
func (s *SecBody) Flags() uint8 {
	if s.LittleEndian {
		return FlagEndianness
	}
	return 0
}
func (s *SecBody) MarshalBody(enc *cdr.Encoder) error {
	return enc.WriteOctetSeq(s.Ciphertext)
}

// SecPostfix represents DDS-Security SEC_POSTFIX (0x32) or SRTPS_POSTFIX (0x34) carrying the GCM/GMAC tag.
type SecPostfix struct {
	LittleEndian bool
	IsSRTPS      bool
	CommonMAC    [16]byte
}

func (s *SecPostfix) Kind() SubmessageKind {
	if s.IsSRTPS {
		return SubmessageSRTPSPostfix
	}
	return SubmessageSecPostfix
}

func (s *SecPostfix) Flags() uint8 {
	if s.LittleEndian {
		return FlagEndianness
	}
	return 0
}

func (s *SecPostfix) MarshalBody(enc *cdr.Encoder) error {
	enc.WriteBytes(s.CommonMAC[:])
	enc.WriteUint32(0) // receiver_specific_macs count = 0
	return nil
}

// RawSubmessage preserves unrecognized/vendor-specific submessages cleanly per RTPS §9.4.5.1.
type RawSubmessage struct {
	SubKind  SubmessageKind
	SubFlags uint8
	Body     []byte
}

func (r *RawSubmessage) Kind() SubmessageKind { return r.SubKind }
func (r *RawSubmessage) Flags() uint8         { return r.SubFlags }
func (r *RawSubmessage) MarshalBody(enc *cdr.Encoder) error {
	enc.WriteBytes(r.Body)
	return nil
}

func readEntityID(dec *cdr.Decoder) (structure.EntityID, error) {
	raw, err := dec.ReadBytes(4)
	if err != nil {
		return structure.EntityID{}, fmt.Errorf("read entity id: %w", err)
	}
	var eid structure.EntityID
	copy(eid[:], raw)
	return eid, nil
}
