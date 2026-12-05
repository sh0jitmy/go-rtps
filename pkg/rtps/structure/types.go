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

// Package structure defines OMG DDSI-RTPS 2.3/2.4 core wire structures,
// entity identifiers, timestamps, locators, parameter IDs, and HistoryCache.
package structure

import (
	"encoding/hex"
	"fmt"
	"math"
	"time"
	"uuid" // Go 1.27 standard library UUID package
)

// ProtocolID is the 4-byte RTPS header magic ("RTPS").
var ProtocolID = [4]byte{'R', 'T', 'P', 'S'}

// ProtocolVersion identifies the OMG DDSI-RTPS wire specification version.
type ProtocolVersion struct {
	Major uint8
	Minor uint8
}

var (
	ProtocolVersion23 = ProtocolVersion{Major: 2, Minor: 3}
	ProtocolVersion24 = ProtocolVersion{Major: 2, Minor: 4}
)

// VendorID identifies the RTPS middleware implementation.
type VendorID [2]byte

var (
	VendorIDUnknown    = VendorID{0x00, 0x00}
	VendorIDOpenDDS    = VendorID{0x01, 0x03}
	VendorIDFastDDS    = VendorID{0x01, 0x0F}
	VendorIDCycloneDDS = VendorID{0x01, 0x10}
	VendorIDGoRTPS     = VendorID{0x01, 0x7F}
)

// GuidPrefix uniquely identifies a DomainParticipant (12 bytes).
type GuidPrefix [12]byte

// GuidPrefixUnknown is the all-zero unknown participant prefix.
var GuidPrefixUnknown GuidPrefix

// NewGuidPrefix generates a cryptographically random 12-byte GuidPrefix using Go 1.27 stdlib uuid.
func NewGuidPrefix() GuidPrefix {
	u := uuid.New()
	var p GuidPrefix
	// Prefix with VendorIDGoRTPS for easy packet inspection alongside 10 random bytes.
	p[0] = VendorIDGoRTPS[0]
	p[1] = VendorIDGoRTPS[1]
	copy(p[2:], u[:10])
	return p
}

// String formats GuidPrefix as lowercase hex.
func (g GuidPrefix) String() string {
	return hex.EncodeToString(g[:])
}

// EntityID uniquely identifies an RTPS Entity within a DomainParticipant (4 bytes: 3-byte key + 1-byte kind).
type EntityID [4]byte

// Standard OMG RTPS 2.3/2.4 EntityIDs (Table 9.1 & Section 9.3.1.2).
var (
	EntityIDUnknown                             = EntityID{0x00, 0x00, 0x00, 0x00}
	EntityIDParticipant                         = EntityID{0x00, 0x00, 0x01, 0xC1}
	EntityIDSEDPBuiltinTopicWriter              = EntityID{0x00, 0x00, 0x02, 0xC2}
	EntityIDSEDPBuiltinTopicReader              = EntityID{0x00, 0x00, 0x02, 0xC7}
	EntityIDSEDPBuiltinPublicationsWriter       = EntityID{0x00, 0x00, 0x03, 0xC2}
	EntityIDSEDPBuiltinPublicationsReader       = EntityID{0x00, 0x00, 0x03, 0xC7}
	EntityIDSEDPBuiltinSubscriptionsWriter      = EntityID{0x00, 0x00, 0x04, 0xC2}
	EntityIDSEDPBuiltinSubscriptionsReader      = EntityID{0x00, 0x00, 0x04, 0xC7}
	EntityIDSPDPBuiltinParticipantWriter        = EntityID{0x00, 0x01, 0x00, 0xC2}
	EntityIDSPDPBuiltinParticipantReader        = EntityID{0x00, 0x01, 0x00, 0xC7}
	EntityIDP2PBuiltinParticipantMessageWriter  = EntityID{0x00, 0x02, 0x00, 0xC2}
	EntityIDP2PBuiltinParticipantMessageReader  = EntityID{0x00, 0x02, 0x00, 0xC7}
	EntityIDP2PBuiltinParticipantStatelessWr    = EntityID{0x00, 0x02, 0x01, 0xC3}
	EntityIDP2PBuiltinParticipantStatelessRd    = EntityID{0x00, 0x02, 0x01, 0xC4}
	EntityIDSEDPBuiltinPublicationsSecureWriter = EntityID{0xFF, 0x00, 0x03, 0xC2}
	EntityIDSEDPBuiltinPublicationsSecureReader = EntityID{0xFF, 0x00, 0x03, 0xC7}
)

// EntityKind constants (last byte of EntityID).
const (
	EntityKindUserWriterWithKey    uint8 = 0x02
	EntityKindUserWriterNoKey      uint8 = 0x03
	EntityKindUserReaderNoKey      uint8 = 0x04
	EntityKindUserReaderWithKey    uint8 = 0x07
	EntityKindBuiltinWriterWithKey uint8 = 0xC2
	EntityKindBuiltinReaderWithKey uint8 = 0xC7
)

// NewUserEntityID builds a user-defined EntityID from a 24-bit counter and entity kind byte.
func NewUserEntityID(counter uint32, kind uint8) EntityID {
	return EntityID{
		byte((counter >> 16) & 0xFF),
		byte((counter >> 8) & 0xFF),
		byte(counter & 0xFF),
		kind,
	}
}

// String formats EntityID as hex.
func (e EntityID) String() string {
	return hex.EncodeToString(e[:])
}

// GUID globally identifies any RTPS Entity (16 bytes).
type GUID struct {
	Prefix   GuidPrefix
	EntityID EntityID
}

// String formats GUID as "<prefix>:<entityID>".
func (g GUID) String() string {
	return fmt.Sprintf("%s:%s", g.Prefix.String(), g.EntityID.String())
}

// InstanceHandle uniquely identifies a keyed DDS data instance (16 bytes).
type InstanceHandle [16]byte

// Count is a monotonically increasing counter for Heartbeat / AckNack / NackFrag.
type Count int32

// ReliabilityKind specifies BestEffort or Reliable delivery semantics.
type ReliabilityKind uint32

const (
	ReliabilityBestEffort ReliabilityKind = 1
	ReliabilityReliable   ReliabilityKind = 2
)

// TopicKind specifies whether a topic carries key fields.
type TopicKind uint32

const (
	TopicNoKey   TopicKind = 1
	TopicWithKey TopicKind = 2
)

// ChangeKind classifies a CacheChange lifecycle state.
type ChangeKind uint8

const (
	ChangeAlive                ChangeKind = 1
	ChangeNotAliveDisposed     ChangeKind = 2
	ChangeNotAliveUnregistered ChangeKind = 3
)

// Time represents an OMG RTPS NTP-format timestamp (Seconds + 2^-32 Fraction).
type Time struct {
	Seconds  int32
	Fraction uint32
}

var (
	TimeZero     = Time{Seconds: 0, Fraction: 0}
	TimeInvalid  = Time{Seconds: -1, Fraction: 0xFFFFFFFF}
	TimeInfinite = Time{Seconds: 0x7FFFFFFF, Fraction: 0xFFFFFFFF}
)

// TimeNow returns the current wall-clock time as an RTPS Time.
func TimeNow() Time {
	return TimeFromGo(time.Now())
}

// TimeFromGo converts a Go time.Time into an RTPS NTP-format Time.
func TimeFromGo(t time.Time) Time {
	sec := t.Unix()
	if sec < math.MinInt32 {
		sec = math.MinInt32
	}
	if sec > math.MaxInt32 {
		sec = math.MaxInt32
	}
	nsec := uint64(t.Nanosecond()) // #nosec G115 -- Nanosecond() is always in [0, 999999999].
	frac := (nsec << 32) / 1_000_000_000
	return Time{
		Seconds:  int32(sec),   // #nosec G115 -- clamped to int32 range.
		Fraction: uint32(frac), // #nosec G115 -- fraction is strictly < 2^32.
	}
}

// ToGoTime converts an RTPS Time back to a Go time.Time (UTC).
func (t Time) ToGoTime() time.Time {
	nsec := (uint64(t.Fraction) * 1_000_000_000) >> 32
	return time.Unix(int64(t.Seconds), int64(nsec)).UTC() // #nosec G115 -- nsec < 1e9.
}

// Duration represents an OMG RTPS duration (Seconds + 2^-32 Fraction).
type Duration struct {
	Seconds  int32
	Fraction uint32
}

// DurationInfinite represents an infinite RTPS duration.
var DurationInfinite = Duration{Seconds: 0x7FFFFFFF, Fraction: 0xFFFFFFFF}

// DurationFromGo converts a Go time.Duration into an RTPS Duration.
func DurationFromGo(d time.Duration) Duration {
	if d <= 0 {
		return Duration{}
	}
	sec := d / time.Second
	rem := d % time.Second
	if sec > math.MaxInt32 {
		return DurationInfinite
	}
	frac := (uint64(rem.Nanoseconds()) << 32) / 1_000_000_000 // #nosec G115 -- rem >= 0.
	return Duration{
		Seconds:  int32(sec),   // #nosec G115 -- clamped to int32.
		Fraction: uint32(frac), // #nosec G115 -- < 2^32.
	}
}

// ToGoDuration converts an RTPS Duration into a Go time.Duration.
func (d Duration) ToGoDuration() time.Duration {
	if d == DurationInfinite {
		return time.Duration(math.MaxInt64)
	}
	nsec := (uint64(d.Fraction) * 1_000_000_000) >> 32
	return time.Duration(d.Seconds)*time.Second + time.Duration(nsec) // #nosec G115 -- bounded.
}
