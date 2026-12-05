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

// Package discovery implements OMG RTPS SPDP (Simple Participant Discovery Protocol),
// SEDP (Simple Endpoint Discovery Protocol), OpenDDS PID_DATA_REPRESENTATION negotiation,
// and explainable RxO QoS compatibility diagnostics.
package discovery

import (
	"fmt"
	"slices"
	"time"

	"github.com/shjtmy/go-rtps/pkg/cdr"
	"github.com/shjtmy/go-rtps/pkg/dds/qos"
	"github.com/shjtmy/go-rtps/pkg/rtps/messages"
	"github.com/shjtmy/go-rtps/pkg/rtps/structure"
)

// ParticipantData is the SPDP ParticipantBuiltinTopicData payload exchanged via PL_CDR.
type ParticipantData struct {
	GUID                       structure.GUID
	ProtocolVersion            structure.ProtocolVersion
	VendorID                   structure.VendorID
	BuiltinEndpointSet         uint32
	LeaseDuration              time.Duration
	DefaultUnicastLocators     []structure.Locator
	MetatrafficUnicastLocators []structure.Locator
	IdentitySubject            string // Optional DDS-Security CommonName metadata
	LastSeen                   time.Time
}

// EndpointData is the SEDP Publication/Subscription BuiltinTopicData payload exchanged via PL_CDR.
type EndpointData struct {
	GUID            structure.GUID
	IsWriter        bool
	TopicName       string
	TypeName        string
	UnicastLocators []structure.Locator
	QoS             qos.Policy
}

// MatchResult describes whether a Writer and Reader matched, the negotiated XCDR format,
// or an actionable RxO incompatibility explanation.
type MatchResult struct {
	Compatible  bool
	Negotiated  cdr.RepresentationID
	PolicyName  string
	Reason      string
	Remediation string
}

// CheckCompatibility evaluates OMG DDS Request-versus-Offered (RxO) rules between a Writer and Reader,
// including OpenDDS XCDR2/XCDR1 PID_DATA_REPRESENTATION negotiation.
func CheckCompatibility(writer, reader EndpointData) MatchResult {
	if writer.TopicName != reader.TopicName {
		return MatchResult{Compatible: false, PolicyName: "TopicName", Reason: "topic names differ"}
	}
	if writer.TypeName != reader.TypeName {
		return MatchResult{
			Compatible:  false,
			PolicyName:  "TypeName",
			Reason:      fmt.Sprintf("type mismatch: writer=%q reader=%q", writer.TypeName, reader.TypeName),
			Remediation: "ensure both peers compiled the same .idl or .msg schema",
		}
	}

	// Reliability RxO: Offered >= Requested (Reliable=2 >= BestEffort=1).
	if writer.QoS.ReliabilityKind < reader.QoS.ReliabilityKind {
		return MatchResult{
			Compatible:  false,
			PolicyName:  "Reliability",
			Reason:      "writer offers BestEffort but reader requests Reliable",
			Remediation: "configure writer with qos.Reliable() or reader with qos.BestEffort()",
		}
	}

	// Durability RxO: Offered >= Requested.
	if writer.QoS.DurabilityKind < reader.QoS.DurabilityKind {
		return MatchResult{
			Compatible:  false,
			PolicyName:  "Durability",
			Reason:      fmt.Sprintf("writer durability (%d) < reader durability (%d)", writer.QoS.DurabilityKind, reader.QoS.DurabilityKind),
			Remediation: "configure writer with qos.TransientLocal() or reader with qos.Volatile()",
		}
	}

	// Partition matching: empty partition matches empty partition; otherwise at least one common name.
	if !partitionsOverlap(writer.QoS.Partitions, reader.QoS.Partitions) {
		return MatchResult{
			Compatible:  false,
			PolicyName:  "Partition",
			Reason:      fmt.Sprintf("no overlapping partition: writer=%v reader=%v", writer.QoS.Partitions, reader.QoS.Partitions),
			Remediation: "align qos.Partitions(...) on publisher and subscriber",
		}
	}

	// OpenDDS XCDR2 / XCDR1 DataRepresentation negotiation.
	wReps := writer.QoS.DataRepresentations
	if len(wReps) == 0 {
		wReps = []qos.DataRepresentationID{qos.DataRepXCDR2}
	}
	rReps := reader.QoS.DataRepresentations
	if len(rReps) == 0 {
		rReps = []qos.DataRepresentationID{qos.DataRepXCDR2, qos.DataRepXCDR1}
	}
	for _, wr := range wReps {
		if slices.Contains(rReps, wr) {
			rep := cdr.XCDR2LE
			if wr == qos.DataRepXCDR1 {
				rep = cdr.CDRLE
			}
			return MatchResult{Compatible: true, Negotiated: rep}
		}
	}

	return MatchResult{
		Compatible:  false,
		PolicyName:  "DataRepresentation",
		Reason:      fmt.Sprintf("incompatible XCDR representation: writer=%v reader=%v", wReps, rReps),
		Remediation: "OpenDDS 3.20+ defaults to XCDR2; add qos.DataRepresentations(qos.DataRepXCDR2, qos.DataRepXCDR1)",
	}
}

func partitionsOverlap(a, b []string) bool {
	if len(a) == 0 && len(b) == 0 {
		return true
	}
	for _, x := range a {
		if slices.Contains(b, x) {
			return true
		}
	}
	return false
}

// MarshalParticipantData encodes SPDP ParticipantData as PL_CDR_LE (with 4-byte encapsulation header).
func MarshalParticipantData(pd ParticipantData) ([]byte, error) {
	pl := messages.ParameterList{
		{ID: structure.PIDProtocolVersion, Value: []byte{pd.ProtocolVersion.Major, pd.ProtocolVersion.Minor, 0, 0}},
		{ID: structure.PIDVendorID, Value: []byte{pd.VendorID[0], pd.VendorID[1], 0, 0}},
		{ID: structure.PIDParticipantGUID, Value: marshalGUID(pd.GUID)},
		{ID: structure.PIDBuiltinEndpointSet, Value: marshalUint32LE(pd.BuiltinEndpointSet)},
		{ID: structure.PIDParticipantLeaseDuration, Value: marshalDurationLE(structure.DurationFromGo(pd.LeaseDuration))},
	}
	for _, loc := range pd.DefaultUnicastLocators {
		pl = append(pl, messages.Parameter{ID: structure.PIDDefaultUnicastLocator, Value: marshalLocatorLE(loc)})
	}
	for _, loc := range pd.MetatrafficUnicastLocators {
		pl = append(pl, messages.Parameter{ID: structure.PIDMetatrafficUnicastLocator, Value: marshalLocatorLE(loc)})
	}
	if pd.IdentitySubject != "" {
		pl = append(pl, messages.Parameter{ID: structure.PIDIdentityToken, Value: marshalStringLE(pd.IdentitySubject)})
	}
	return cdr.EncodePayload(cdr.PLCDRLE, pl)
}

// UnmarshalParticipantData decodes a PL_CDR SPDP payload.
func UnmarshalParticipantData(raw []byte) (ParticipantData, error) {
	var pl messages.ParameterList
	rep, err := decodePL(raw, &pl)
	if err != nil {
		return ParticipantData{}, err
	}
	pd := ParticipantData{
		ProtocolVersion: structure.ProtocolVersion23,
		LeaseDuration:   100 * time.Second,
		LastSeen:        time.Now(),
	}
	for _, p := range pl {
		dec := cdr.NewDecoder(rep, p.Value)
		switch p.ID {
		case structure.PIDProtocolVersion:
			if len(p.Value) >= 2 {
				pd.ProtocolVersion = structure.ProtocolVersion{Major: p.Value[0], Minor: p.Value[1]}
			}
		case structure.PIDVendorID:
			if len(p.Value) >= 2 {
				pd.VendorID = structure.VendorID{p.Value[0], p.Value[1]}
			}
		case structure.PIDParticipantGUID:
			if len(p.Value) >= 16 {
				copy(pd.GUID.Prefix[:], p.Value[0:12])
				copy(pd.GUID.EntityID[:], p.Value[12:16])
			}
		case structure.PIDBuiltinEndpointSet:
			if v, err := dec.ReadUint32(); err == nil {
				pd.BuiltinEndpointSet = v
			}
		case structure.PIDParticipantLeaseDuration:
			if sec, err := dec.ReadInt32(); err == nil {
				if frac, err := dec.ReadUint32(); err == nil {
					pd.LeaseDuration = (structure.Duration{Seconds: sec, Fraction: frac}).ToGoDuration()
				}
			}
		case structure.PIDDefaultUnicastLocator:
			if loc, err := structure.UnmarshalLocator(dec); err == nil {
				pd.DefaultUnicastLocators = append(pd.DefaultUnicastLocators, loc)
			}
		case structure.PIDMetatrafficUnicastLocator:
			if loc, err := structure.UnmarshalLocator(dec); err == nil {
				pd.MetatrafficUnicastLocators = append(pd.MetatrafficUnicastLocators, loc)
			}
		case structure.PIDIdentityToken:
			if s, err := dec.ReadString(); err == nil {
				pd.IdentitySubject = s
			}
		}
	}
	return pd, nil
}

// MarshalEndpointData encodes SEDP Publication/Subscription metadata as PL_CDR_LE.
func MarshalEndpointData(ed EndpointData) ([]byte, error) {
	pl := messages.ParameterList{
		{ID: structure.PIDEndpointGUID, Value: marshalGUID(ed.GUID)},
		{ID: structure.PIDTopicName, Value: marshalStringLE(ed.TopicName)},
		{ID: structure.PIDTypeName, Value: marshalStringLE(ed.TypeName)},
		{ID: structure.PIDReliability, Value: marshalReliabilityLE(ed.QoS.ReliabilityKind, ed.QoS.MaxBlockingTime)},
		{ID: structure.PIDDurability, Value: marshalUint32LE(uint32(ed.QoS.DurabilityKind))},
	}
	if len(ed.QoS.DataRepresentations) > 0 {
		pl = append(pl, messages.Parameter{
			ID:    structure.PIDDataRepresentation,
			Value: marshalDataRepsLE(ed.QoS.DataRepresentations),
		})
	}
	if len(ed.QoS.Partitions) > 0 {
		pl = append(pl, messages.Parameter{
			ID:    structure.PIDPartition,
			Value: marshalPartitionsLE(ed.QoS.Partitions),
		})
	}
	for _, loc := range ed.UnicastLocators {
		pl = append(pl, messages.Parameter{ID: structure.PIDUnicastLocator, Value: marshalLocatorLE(loc)})
	}
	return cdr.EncodePayload(cdr.PLCDRLE, pl)
}

// UnmarshalEndpointData decodes a PL_CDR SEDP payload (OpenDDS compatible).
func UnmarshalEndpointData(raw []byte, isWriter bool) (EndpointData, error) {
	var pl messages.ParameterList
	rep, err := decodePL(raw, &pl)
	if err != nil {
		return EndpointData{}, err
	}
	ed := EndpointData{
		IsWriter: isWriter,
		QoS:      qos.DefaultReaderPolicy(),
	}
	if isWriter {
		ed.QoS = qos.DefaultWriterPolicy()
	}
	ed.QoS.DataRepresentations = nil // Populate from wire if advertised

	for _, p := range pl {
		dec := cdr.NewDecoder(rep, p.Value)
		switch p.ID {
		case structure.PIDEndpointGUID:
			if len(p.Value) >= 16 {
				copy(ed.GUID.Prefix[:], p.Value[0:12])
				copy(ed.GUID.EntityID[:], p.Value[12:16])
			}
		case structure.PIDTopicName:
			if s, err := dec.ReadString(); err == nil {
				ed.TopicName = s
			}
		case structure.PIDTypeName:
			if s, err := dec.ReadString(); err == nil {
				ed.TypeName = s
			}
		case structure.PIDReliability:
			if kind, err := dec.ReadUint32(); err == nil {
				ed.QoS.ReliabilityKind = structure.ReliabilityKind(kind)
			}
		case structure.PIDDurability:
			if kind, err := dec.ReadUint32(); err == nil {
				ed.QoS.DurabilityKind = qos.DurabilityKind(kind)
			}
		case structure.PIDDataRepresentation:
			if n, err := dec.ReadSequenceLen(16, 2); err == nil {
				reps := make([]qos.DataRepresentationID, 0, n)
				for range n {
					if v, err := dec.ReadUint16(); err == nil {
						reps = append(reps, qos.DataRepresentationID(v))
					}
				}
				ed.QoS.DataRepresentations = reps
			}
		case structure.PIDPartition:
			if n, err := dec.ReadSequenceLen(64, 4); err == nil {
				parts := make([]string, 0, n)
				for range n {
					if s, err := dec.ReadString(); err == nil {
						parts = append(parts, s)
					}
				}
				ed.QoS.Partitions = parts
			}
		case structure.PIDUnicastLocator:
			if loc, err := structure.UnmarshalLocator(dec); err == nil {
				ed.UnicastLocators = append(ed.UnicastLocators, loc)
			}
		}
	}
	return ed, nil
}

func decodePL(raw []byte, pl *messages.ParameterList) (cdr.RepresentationID, error) {
	if len(raw) < cdr.EncapsulationHeaderSize {
		return 0, cdr.ErrUnexpectedEOF
	}
	rep := cdr.RepresentationID(uint16(raw[0])<<8 | uint16(raw[1]))
	if !rep.IsValid() {
		return 0, cdr.ErrUnsupportedRep
	}
	dec := cdr.NewDecoder(rep, raw[cdr.EncapsulationHeaderSize:])
	list, err := messages.UnmarshalParameterList(dec)
	if err != nil {
		return rep, err
	}
	*pl = list
	return rep, nil
}

func marshalGUID(g structure.GUID) []byte {
	var b [16]byte
	copy(b[0:12], g.Prefix[:])
	copy(b[12:16], g.EntityID[:])
	return b[:]
}

func marshalUint32LE(v uint32) []byte {
	enc := cdr.NewEncoder(cdr.CDRLE, nil)
	enc.WriteUint32(v)
	return enc.Bytes()
}

func marshalDurationLE(d structure.Duration) []byte {
	enc := cdr.NewEncoder(cdr.CDRLE, nil)
	enc.WriteInt32(d.Seconds)
	enc.WriteUint32(d.Fraction)
	return enc.Bytes()
}

func marshalLocatorLE(loc structure.Locator) []byte {
	enc := cdr.NewEncoder(cdr.CDRLE, nil)
	loc.MarshalCDR(enc)
	return enc.Bytes()
}

func marshalStringLE(s string) []byte {
	enc := cdr.NewEncoder(cdr.CDRLE, nil)
	_ = enc.WriteString(s)
	return enc.Bytes()
}

func marshalReliabilityLE(k structure.ReliabilityKind, maxBlock time.Duration) []byte {
	enc := cdr.NewEncoder(cdr.CDRLE, nil)
	enc.WriteUint32(uint32(k))
	d := structure.DurationFromGo(maxBlock)
	enc.WriteInt32(d.Seconds)
	enc.WriteUint32(d.Fraction)
	return enc.Bytes()
}

func marshalDataRepsLE(reps []qos.DataRepresentationID) []byte {
	enc := cdr.NewEncoder(cdr.CDRLE, nil)
	enc.WriteUint32(uint32(len(reps))) // #nosec G115 -- small list.
	for _, r := range reps {
		enc.WriteUint16(uint16(r))
	}
	return enc.Bytes()
}

func marshalPartitionsLE(parts []string) []byte {
	enc := cdr.NewEncoder(cdr.CDRLE, nil)
	enc.WriteUint32(uint32(len(parts))) // #nosec G115 -- small list.
	for _, p := range parts {
		_ = enc.WriteString(p)
	}
	return enc.Bytes()
}
