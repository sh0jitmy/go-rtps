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
	"encoding/binary"
	"fmt"

	"github.com/shjtmy/go-rtps/pkg/cdr"
	"github.com/shjtmy/go-rtps/pkg/rtps/structure"
)

// ReceiverContext tracks OMG RTPS §8.3.4 Receiver state while iterating submessages in a packet.
type ReceiverContext struct {
	SourceVersion    structure.ProtocolVersion
	SourceVendorID   structure.VendorID
	SourceGuidPrefix structure.GuidPrefix
	DestGuidPrefix   structure.GuidPrefix
	HaveTimestamp    bool
	Timestamp        structure.Time
	ReplyLocators    []structure.Locator
}

// DecodedSubmessage pairs a decoded Submessage with the active ReceiverContext at the time it was encountered.
type DecodedSubmessage struct {
	Context    ReceiverContext
	Submessage Submessage
}

// DecodedMessage is the output of UnmarshalMessage.
type DecodedMessage struct {
	Header      Header
	Submessages []DecodedSubmessage
}

// UnmarshalMessage parses an RTPS wire packet with strict DoS bounds and RTPS §8.3.4 Receiver state transitions.
func UnmarshalMessage(raw []byte) (*DecodedMessage, error) {
	if len(raw) > MaxMessageSize {
		return nil, fmt.Errorf("%w: %d > %d", ErrMessageTooLarge, len(raw), MaxMessageSize)
	}
	hdr, err := UnmarshalHeader(raw)
	if err != nil {
		return nil, err
	}

	ctx := ReceiverContext{
		SourceVersion:    hdr.Version,
		SourceVendorID:   hdr.VendorID,
		SourceGuidPrefix: hdr.GuidPrefix,
	}

	out := &DecodedMessage{Header: hdr}
	pos := HeaderSize

	for count := 0; pos < len(raw); count++ {
		if count >= MaxSubmessagesPerPacket {
			return nil, ErrTooManySubmessages
		}
		if len(raw)-pos < SubmessageHeaderSize {
			return nil, ErrTruncatedSubmessage
		}
		kind := SubmessageKind(raw[pos])
		flags := raw[pos+1]
		order := binary.ByteOrder(binary.BigEndian)
		rep := cdr.CDRBE
		if flags&FlagEndianness != 0 {
			order = binary.LittleEndian
			rep = cdr.CDRLE
		}
		octetsToNext := int(order.Uint16(raw[pos+2 : pos+4]))
		pos += SubmessageHeaderSize

		var body []byte
		if octetsToNext == 0 {
			if kind == SubmessagePad || (kind == SubmessageInfoTS && flags&FlagInvalidate != 0) {
				body = nil
			} else {
				body = raw[pos:]
				pos = len(raw)
			}
		} else {
			if len(raw)-pos < octetsToNext {
				return nil, fmt.Errorf("%w: need %d bytes, have %d", ErrTruncatedSubmessage, octetsToNext, len(raw)-pos)
			}
			body = raw[pos : pos+octetsToNext]
			pos += octetsToNext
		}

		sm, err := decodeSubmessage(kind, flags, rep, body)
		if err != nil {
			return nil, err
		}

		// Apply RTPS §8.3.4 Receiver state transitions for Interpreter Submessages.
		switch v := sm.(type) {
		case *InfoTimestamp:
			if v.Invalidate {
				ctx.HaveTimestamp = false
				ctx.Timestamp = structure.TimeInvalid
			} else {
				ctx.HaveTimestamp = true
				ctx.Timestamp = v.Timestamp
			}
		case *InfoDestination:
			ctx.DestGuidPrefix = v.GuidPrefix
		case *InfoSource:
			ctx.SourceVersion = v.Version
			ctx.SourceVendorID = v.VendorID
			ctx.SourceGuidPrefix = v.GuidPrefix
		case *InfoReply:
			ctx.ReplyLocators = append([]structure.Locator(nil), v.UnicastLocators...)
		}

		out.Submessages = append(out.Submessages, DecodedSubmessage{
			Context:    ctx,
			Submessage: sm,
		})
	}

	return out, nil
}

func decodeSubmessage(kind SubmessageKind, flags uint8, rep cdr.RepresentationID, body []byte) (Submessage, error) {
	dec := cdr.NewDecoder(rep, body)
	le := flags&FlagEndianness != 0

	switch kind {
	case SubmessagePad:
		return &Pad{LittleEndian: le}, nil

	case SubmessageInfoTS:
		if flags&FlagInvalidate != 0 {
			return &InfoTimestamp{LittleEndian: le, Invalidate: true}, nil
		}
		sec, err := dec.ReadInt32()
		if err != nil {
			return nil, err
		}
		frac, err := dec.ReadUint32()
		if err != nil {
			return nil, err
		}
		return &InfoTimestamp{LittleEndian: le, Timestamp: structure.Time{Seconds: sec, Fraction: frac}}, nil

	case SubmessageInfoDST:
		b, err := dec.ReadBytes(12)
		if err != nil {
			return nil, err
		}
		var gp structure.GuidPrefix
		copy(gp[:], b)
		return &InfoDestination{LittleEndian: le, GuidPrefix: gp}, nil

	case SubmessageInfoSRC:
		if _, err := dec.ReadUint32(); err != nil { // unused
			return nil, err
		}
		maj, err := dec.ReadUint8()
		if err != nil {
			return nil, err
		}
		min, err := dec.ReadUint8()
		if err != nil {
			return nil, err
		}
		vid, err := dec.ReadBytes(2)
		if err != nil {
			return nil, err
		}
		gpBytes, err := dec.ReadBytes(12)
		if err != nil {
			return nil, err
		}
		var gp structure.GuidPrefix
		copy(gp[:], gpBytes)
		return &InfoSource{
			LittleEndian: le,
			Version:      structure.ProtocolVersion{Major: maj, Minor: min},
			VendorID:     structure.VendorID{vid[0], vid[1]},
			GuidPrefix:   gp,
		}, nil

	case SubmessageInfoReply:
		uLen, err := dec.ReadSequenceLen(32, 24)
		if err != nil {
			return nil, err
		}
		uni := make([]structure.Locator, uLen)
		for i := range uLen {
			uni[i], err = structure.UnmarshalLocator(dec)
			if err != nil {
				return nil, err
			}
		}
		var multi []structure.Locator
		if flags&(1<<1) != 0 {
			mLen, err := dec.ReadSequenceLen(32, 24)
			if err != nil {
				return nil, err
			}
			multi = make([]structure.Locator, mLen)
			for i := range mLen {
				multi[i], err = structure.UnmarshalLocator(dec)
				if err != nil {
					return nil, err
				}
			}
		}
		return &InfoReply{LittleEndian: le, UnicastLocators: uni, MulticastLocator: multi}, nil

	case SubmessageData:
		if _, err := dec.ReadUint16(); err != nil { // extraFlags
			return nil, err
		}
		octetsToQos, err := dec.ReadUint16()
		if err != nil {
			return nil, err
		}
		qosOffset := dec.Offset() + int(octetsToQos)
		if qosOffset > len(body) {
			return nil, ErrTruncatedSubmessage
		}
		readerID, err := readEntityID(dec)
		if err != nil {
			return nil, err
		}
		writerID, err := readEntityID(dec)
		if err != nil {
			return nil, err
		}
		writerSN, err := structure.UnmarshalSequenceNumber(dec)
		if err != nil {
			return nil, err
		}
		// Advance to inlineQoS offset if extra octets were present (forward compatibility).
		if skip := qosOffset - dec.Offset(); skip > 0 {
			if _, skipErr := dec.ReadBytes(skip); skipErr != nil {
				return nil, skipErr
			}
		}
		var inlineQoS ParameterList
		if flags&FlagInlineQos != 0 {
			inlineQoS, err = UnmarshalParameterList(dec)
			if err != nil {
				return nil, err
			}
		}
		var payload []byte
		if (flags&FlagData != 0 || flags&FlagKey != 0) && dec.Remaining() > 0 {
			payload, err = dec.ReadBytes(dec.Remaining())
			if err != nil {
				return nil, err
			}
		}
		return &Data{
			LittleEndian:      le,
			ReaderID:          readerID,
			WriterID:          writerID,
			WriterSN:          writerSN,
			InlineQoS:         inlineQoS,
			SerializedPayload: payload,
			IsKeyOnly:         flags&FlagKey != 0 && flags&FlagData == 0,
		}, nil

	case SubmessageDataFrag:
		if _, err := dec.ReadUint16(); err != nil { // extraFlags
			return nil, err
		}
		octetsToQos, err := dec.ReadUint16()
		if err != nil {
			return nil, err
		}
		qosOffset := dec.Offset() + int(octetsToQos)
		if qosOffset > len(body) {
			return nil, ErrTruncatedSubmessage
		}
		readerID, err := readEntityID(dec)
		if err != nil {
			return nil, err
		}
		writerID, err := readEntityID(dec)
		if err != nil {
			return nil, err
		}
		writerSN, err := structure.UnmarshalSequenceNumber(dec)
		if err != nil {
			return nil, err
		}
		fragStart, err := dec.ReadUint32()
		if err != nil {
			return nil, err
		}
		fragsInSub, err := dec.ReadUint16()
		if err != nil {
			return nil, err
		}
		fragSize, err := dec.ReadUint16()
		if err != nil {
			return nil, err
		}
		sampleSize, err := dec.ReadUint32()
		if err != nil {
			return nil, err
		}
		if skip := qosOffset - dec.Offset(); skip > 0 {
			if _, skipErr := dec.ReadBytes(skip); skipErr != nil {
				return nil, skipErr
			}
		}
		var inlineQoS ParameterList
		if flags&FlagInlineQos != 0 {
			inlineQoS, err = UnmarshalParameterList(dec)
			if err != nil {
				return nil, err
			}
		}
		payload, err := dec.ReadBytes(dec.Remaining())
		if err != nil {
			return nil, err
		}
		return &DataFrag{
			LittleEndian:      le,
			ReaderID:          readerID,
			WriterID:          writerID,
			WriterSN:          writerSN,
			FragmentStartNum:  structure.FragmentNumber(fragStart),
			FragmentsInSubmsg: fragsInSub,
			FragmentSize:      fragSize,
			SampleSize:        sampleSize,
			InlineQoS:         inlineQoS,
			SerializedPayload: payload,
			IsKeyOnly:         flags&FlagKey != 0,
		}, nil

	case SubmessageHeartbeat:
		readerID, err := readEntityID(dec)
		if err != nil {
			return nil, err
		}
		writerID, err := readEntityID(dec)
		if err != nil {
			return nil, err
		}
		firstSN, err := structure.UnmarshalSequenceNumber(dec)
		if err != nil {
			return nil, err
		}
		lastSN, err := structure.UnmarshalSequenceNumber(dec)
		if err != nil {
			return nil, err
		}
		cnt, err := dec.ReadInt32()
		if err != nil {
			return nil, err
		}
		return &Heartbeat{
			LittleEndian: le,
			Final:        flags&FlagFinal != 0,
			Liveliness:   flags&FlagLiveliness != 0,
			ReaderID:     readerID,
			WriterID:     writerID,
			FirstSN:      firstSN,
			LastSN:       lastSN,
			Count:        structure.Count(cnt),
		}, nil

	case SubmessageHeartbeatFrag:
		readerID, err := readEntityID(dec)
		if err != nil {
			return nil, err
		}
		writerID, err := readEntityID(dec)
		if err != nil {
			return nil, err
		}
		writerSN, err := structure.UnmarshalSequenceNumber(dec)
		if err != nil {
			return nil, err
		}
		lastFrag, err := dec.ReadUint32()
		if err != nil {
			return nil, err
		}
		cnt, err := dec.ReadInt32()
		if err != nil {
			return nil, err
		}
		return &HeartbeatFrag{
			LittleEndian: le,
			ReaderID:     readerID,
			WriterID:     writerID,
			WriterSN:     writerSN,
			LastFragNum:  structure.FragmentNumber(lastFrag),
			Count:        structure.Count(cnt),
		}, nil

	case SubmessageAckNack:
		readerID, err := readEntityID(dec)
		if err != nil {
			return nil, err
		}
		writerID, err := readEntityID(dec)
		if err != nil {
			return nil, err
		}
		snSet, err := structure.UnmarshalSequenceNumberSet(dec)
		if err != nil {
			return nil, err
		}
		cnt, err := dec.ReadInt32()
		if err != nil {
			return nil, err
		}
		return &AckNack{
			LittleEndian: le,
			Final:        flags&FlagFinal != 0,
			ReaderID:     readerID,
			WriterID:     writerID,
			ReaderSNSet:  snSet,
			Count:        structure.Count(cnt),
		}, nil

	case SubmessageNackFrag:
		readerID, err := readEntityID(dec)
		if err != nil {
			return nil, err
		}
		writerID, err := readEntityID(dec)
		if err != nil {
			return nil, err
		}
		writerSN, err := structure.UnmarshalSequenceNumber(dec)
		if err != nil {
			return nil, err
		}
		fset, err := structure.UnmarshalFragmentNumberSet(dec)
		if err != nil {
			return nil, err
		}
		cnt, err := dec.ReadInt32()
		if err != nil {
			return nil, err
		}
		return &NackFrag{
			LittleEndian:  le,
			ReaderID:      readerID,
			WriterID:      writerID,
			WriterSN:      writerSN,
			FragmentState: fset,
			Count:         structure.Count(cnt),
		}, nil

	case SubmessageGap:
		readerID, err := readEntityID(dec)
		if err != nil {
			return nil, err
		}
		writerID, err := readEntityID(dec)
		if err != nil {
			return nil, err
		}
		start, err := structure.UnmarshalSequenceNumber(dec)
		if err != nil {
			return nil, err
		}
		list, err := structure.UnmarshalSequenceNumberSet(dec)
		if err != nil {
			return nil, err
		}
		return &Gap{
			LittleEndian: le,
			ReaderID:     readerID,
			WriterID:     writerID,
			GapStart:     start,
			GapList:      list,
		}, nil

	case SubmessageSecPrefix, SubmessageSRTPSPrefix:
		rawHdr, err := dec.ReadBytes(20)
		if err != nil {
			return nil, err
		}
		var ch CryptoHeader
		copy(ch.TransformKind[:], rawHdr[0:4])
		copy(ch.TransformKeyID[:], rawHdr[4:8])
		copy(ch.SessionID[:], rawHdr[8:12])
		copy(ch.InitVectorSfx[:], rawHdr[12:20])
		return &SecPrefix{
			LittleEndian: le,
			IsSRTPS:      kind == SubmessageSRTPSPrefix,
			Header:       ch,
		}, nil

	case SubmessageSecBody:
		ct, err := dec.ReadOctetSeq(MaxMessageSize)
		if err != nil {
			return nil, err
		}
		return &SecBody{LittleEndian: le, Ciphertext: ct}, nil

	case SubmessageSecPostfix, SubmessageSRTPSPostfix:
		mac, err := dec.ReadBytes(16)
		if err != nil {
			return nil, err
		}
		var pf SecPostfix
		pf.LittleEndian = le
		pf.IsSRTPS = kind == SubmessageSRTPSPostfix
		copy(pf.CommonMAC[:], mac)
		return &pf, nil

	default:
		cp := make([]byte, len(body))
		copy(cp, body)
		return &RawSubmessage{SubKind: kind, SubFlags: flags, Body: cp}, nil
	}
}
