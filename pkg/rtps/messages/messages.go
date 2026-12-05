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

// Package messages implements OMG DDSI-RTPS 2.3/2.4 wire message headers,
// all standard & DDS-Security submessages, ParameterList encoding, and the Receiver state machine.
package messages

import (
	"encoding/binary"
	"errors"
	"fmt"

	"github.com/shjtmy/go-rtps/pkg/cdr"
	"github.com/shjtmy/go-rtps/pkg/rtps/structure"
)

const (
	// HeaderSize is the fixed 20-byte RTPS header size.
	HeaderSize = 20
	// SubmessageHeaderSize is the fixed 4-byte RTPS submessage header size.
	SubmessageHeaderSize = 4
	// MaxMessageSize caps decoded RTPS packets to UDP max payload size (DoS defense).
	MaxMessageSize = 65535
	// MaxSubmessagesPerPacket caps submessages per datagram to prevent CPU amplification.
	MaxSubmessagesPerPacket = 128
	// MaxParametersPerList caps parameters inside a PL_CDR ParameterList.
	MaxParametersPerList = 256
)

var (
	ErrInvalidMagic        = errors.New("rtps: invalid protocol magic (expected RTPS)")
	ErrTruncatedHeader     = errors.New("rtps: truncated header")
	ErrTruncatedSubmessage = errors.New("rtps: truncated submessage")
	ErrTooManySubmessages  = errors.New("rtps: submessage count limit exceeded")
	ErrMessageTooLarge     = errors.New("rtps: message exceeds maximum allowed size")
	ErrInvalidParamList    = errors.New("rtps: malformed parameter list")
)

// SubmessageKind identifies an RTPS or DDS-Security submessage.
type SubmessageKind uint8

const (
	SubmessagePad           SubmessageKind = 0x01
	SubmessageAckNack       SubmessageKind = 0x06
	SubmessageHeartbeat     SubmessageKind = 0x07
	SubmessageGap           SubmessageKind = 0x08
	SubmessageInfoTS        SubmessageKind = 0x09
	SubmessageInfoSRC       SubmessageKind = 0x0C
	SubmessageInfoReplyIP4  SubmessageKind = 0x0D
	SubmessageInfoDST       SubmessageKind = 0x0E
	SubmessageInfoReply     SubmessageKind = 0x0F
	SubmessageNackFrag      SubmessageKind = 0x12
	SubmessageHeartbeatFrag SubmessageKind = 0x13
	SubmessageData          SubmessageKind = 0x15
	SubmessageDataFrag      SubmessageKind = 0x16

	// OMG DDS-Security v1.1 wire submessages (OpenDDS compatible).
	SubmessageSecBody      SubmessageKind = 0x30
	SubmessageSecPrefix    SubmessageKind = 0x31
	SubmessageSecPostfix   SubmessageKind = 0x32
	SubmessageSRTPSPrefix  SubmessageKind = 0x33
	SubmessageSRTPSPostfix SubmessageKind = 0x34
)

// Common RTPS submessage flags.
const (
	FlagEndianness uint8 = 1 << 0 // 1 = Little-Endian, 0 = Big-Endian
	FlagInlineQos  uint8 = 1 << 1 // DATA / DATA_FRAG
	FlagData       uint8 = 1 << 2 // DATA
	FlagKey        uint8 = 1 << 3 // DATA / DATA_FRAG
	FlagFinal      uint8 = 1 << 1 // ACKNACK / HEARTBEAT
	FlagLiveliness uint8 = 1 << 2 // HEARTBEAT
	FlagInvalidate uint8 = 1 << 1 // INFO_TS
)

// Header is the 20-byte OMG RTPS message header.
type Header struct {
	Version    structure.ProtocolVersion
	VendorID   structure.VendorID
	GuidPrefix structure.GuidPrefix
}

// Marshal appends the 20-byte RTPS header to dst.
func (h Header) Marshal(dst []byte) []byte {
	dst = append(dst, structure.ProtocolID[:]...)
	dst = append(dst, h.Version.Major, h.Version.Minor)
	dst = append(dst, h.VendorID[0], h.VendorID[1])
	dst = append(dst, h.GuidPrefix[:]...)
	return dst
}

// UnmarshalHeader decodes a 20-byte RTPS header.
func UnmarshalHeader(raw []byte) (Header, error) {
	if len(raw) < HeaderSize {
		return Header{}, ErrTruncatedHeader
	}
	if raw[0] != 'R' || raw[1] != 'T' || raw[2] != 'P' || raw[3] != 'S' {
		return Header{}, ErrInvalidMagic
	}
	var h Header
	h.Version = structure.ProtocolVersion{Major: raw[4], Minor: raw[5]}
	h.VendorID = structure.VendorID{raw[6], raw[7]}
	copy(h.GuidPrefix[:], raw[8:20])
	return h, nil
}

// SubmessageHeader is the 4-byte header preceding every RTPS submessage.
type SubmessageHeader struct {
	Kind               SubmessageKind
	Flags              uint8
	OctetsToNextHeader uint16
}

// Representation returns CDRLE if FlagEndianness is set, otherwise CDRBE.
func (sh SubmessageHeader) Representation() cdr.RepresentationID {
	if sh.Flags&FlagEndianness != 0 {
		return cdr.CDRLE
	}
	return cdr.CDRBE
}

// Parameter is a single TLV entry in a PL_CDR ParameterList.
type Parameter struct {
	ID    structure.ParameterID
	Value []byte
}

// ParameterList is an ordered sequence of RTPS Parameters terminated by PID_SENTINEL.
type ParameterList []Parameter

// Find returns the first parameter matching id.
func (pl ParameterList) Find(id structure.ParameterID) (Parameter, bool) {
	for _, p := range pl {
		if p.ID == id {
			return p, true
		}
	}
	return Parameter{}, false
}

// FindAll returns all parameters matching id.
func (pl ParameterList) FindAll(id structure.ParameterID) []Parameter {
	var out []Parameter
	for _, p := range pl {
		if p.ID == id {
			out = append(out, p)
		}
	}
	return out
}

// MarshalCDR encodes ParameterList with 4-byte aligned parameter values and trailing PID_SENTINEL.
func (pl ParameterList) MarshalCDR(enc *cdr.Encoder) error {
	for _, p := range pl {
		paddedLen := (len(p.Value) + 3) &^ 3
		if paddedLen > 0xFFFF {
			return fmt.Errorf("%w: parameter 0x%04x length %d exceeds uint16", ErrInvalidParamList, uint16(p.ID), paddedLen)
		}
		enc.WriteUint16(uint16(p.ID))
		enc.WriteUint16(uint16(paddedLen)) // #nosec G115 -- checked <= 0xFFFF.
		enc.WriteBytes(p.Value)
		for range paddedLen - len(p.Value) {
			enc.WriteUint8(0)
		}
	}
	enc.WriteUint16(uint16(structure.PIDSentinel))
	enc.WriteUint16(0)
	return nil
}

// UnmarshalParameterList decodes a PL_CDR ParameterList with defensive bounds checks.
func UnmarshalParameterList(dec *cdr.Decoder) (ParameterList, error) {
	var list ParameterList
	for count := 0; count < MaxParametersPerList; count++ {
		if dec.Remaining() < 4 {
			return nil, ErrInvalidParamList
		}
		rawID, err := dec.ReadUint16()
		if err != nil {
			return nil, err
		}
		rawLen, err := dec.ReadUint16()
		if err != nil {
			return nil, err
		}
		pid := structure.ParameterID(rawID)
		if pid == structure.PIDSentinel {
			return list, nil
		}
		if pid == structure.PIDPad {
			continue
		}
		val, err := dec.ReadBytes(int(rawLen))
		if err != nil {
			return nil, fmt.Errorf("%w: pid 0x%04x: %v", ErrInvalidParamList, rawID, err)
		}
		list = append(list, Parameter{ID: pid, Value: val})
	}
	return nil, fmt.Errorf("%w: parameter count exceeds max %d", ErrInvalidParamList, MaxParametersPerList)
}

// Message is a complete decoded or outgoing RTPS packet.
type Message struct {
	Header      Header
	Submessages []Submessage
}

// Submessage is the interface implemented by all RTPS submessages.
type Submessage interface {
	Kind() SubmessageKind
	Flags() uint8
	MarshalBody(enc *cdr.Encoder) error
}

// Marshal serializes a complete RTPS Message (Header + all Submessages).
func (m *Message) Marshal() ([]byte, error) {
	buf := make([]byte, 0, 256)
	buf = m.Header.Marshal(buf)

	for i, sm := range m.Submessages {
		flags := sm.Flags()
		rep := cdr.CDRBE
		order := binary.ByteOrder(binary.BigEndian)
		if flags&FlagEndianness != 0 {
			rep = cdr.CDRLE
			order = binary.LittleEndian
		}

		bodyEnc := cdr.NewEncoder(rep, nil)
		if err := sm.MarshalBody(bodyEnc); err != nil {
			return nil, err
		}
		// Pad body to 4-byte alignment per RTPS §9.4.1 (unless last submessage and zero length).
		if i < len(m.Submessages)-1 {
			bodyEnc.Align(4)
		}
		body := bodyEnc.Bytes()
		if len(body) > 0xFFFF {
			return nil, fmt.Errorf("%w: submessage body %d > 65535", ErrMessageTooLarge, len(body))
		}

		var sh [4]byte
		sh[0] = byte(sm.Kind())
		sh[1] = flags
		order.PutUint16(sh[2:4], uint16(len(body))) // #nosec G115 -- checked <= 0xFFFF.
		buf = append(buf, sh[:]...)
		buf = append(buf, body...)
	}
	if len(buf) > MaxMessageSize {
		return nil, ErrMessageTooLarge
	}
	return buf, nil
}
