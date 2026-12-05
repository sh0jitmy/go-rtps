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

// Package qos provides declarative DDS QoS policies utilizing Go 1.27 promoted
// struct literal fields and functional options with OpenDDS XCDR2 defaults.
package qos

import (
	"time"

	"github.com/shjtmy/go-rtps/pkg/rtps/structure"
)

// DurabilityKind defines OMG DDS DurabilityQosPolicyKind.
type DurabilityKind uint32

const (
	DurabilityVolatile       DurabilityKind = 0
	DurabilityTransientLocal DurabilityKind = 1
	DurabilityTransient      DurabilityKind = 2
	DurabilityPersistent     DurabilityKind = 3
)

// HistoryKind defines OMG DDS HistoryQosPolicyKind.
type HistoryKind uint32

const (
	HistoryKeepLast HistoryKind = 0
	HistoryKeepAll  HistoryKind = 1
)

// DataRepresentationID matches OMG XTypes DataRepresentationId_t (PID_DATA_REPRESENTATION).
type DataRepresentationID uint16

const (
	DataRepXCDR1 DataRepresentationID = 0x0000
	DataRepXML   DataRepresentationID = 0x0001
	DataRepXCDR2 DataRepresentationID = 0x0002
)

// ReliabilityPolicy controls BestEffort vs Reliable delivery.
type ReliabilityPolicy struct {
	ReliabilityKind structure.ReliabilityKind
	MaxBlockingTime time.Duration
}

// DurabilityPolicy controls history persistence for late-joining readers.
type DurabilityPolicy struct {
	DurabilityKind DurabilityKind
}

// HistoryPolicy controls HistoryCache sample retention.
type HistoryPolicy struct {
	HistoryKind HistoryKind
	Depth       int
}

// Policy aggregates endpoint QoS policies with embedded sub-policies so Go 1.27
// callers can initialize promoted fields directly in struct literals.
type Policy struct {
	ReliabilityPolicy
	DurabilityPolicy
	HistoryPolicy
	DataRepresentations []DataRepresentationID // OpenDDS default: Writer=[XCDR2], Reader=[XCDR2, XCDR1]
	Partitions          []string
	Lifespan            time.Duration
	Deadline            time.Duration
	LeaseDuration       time.Duration
}

// DefaultWriterPolicy returns OpenDDS 3.20+ compatible defaults (Reliable, Volatile, KeepLast(16), XCDR2).
func DefaultWriterPolicy() Policy {
	return Policy{
		ReliabilityPolicy:   ReliabilityPolicy{ReliabilityKind: structure.ReliabilityReliable, MaxBlockingTime: 100 * time.Millisecond},
		DurabilityPolicy:    DurabilityPolicy{DurabilityKind: DurabilityVolatile},
		HistoryPolicy:       HistoryPolicy{HistoryKind: HistoryKeepLast, Depth: 16},
		DataRepresentations: []DataRepresentationID{DataRepXCDR2},
		LeaseDuration:       10 * time.Second,
	}
}

// DefaultReaderPolicy returns OpenDDS 3.20+ compatible defaults (Reliable, Volatile, KeepLast(16), accepts XCDR2 & XCDR1).
func DefaultReaderPolicy() Policy {
	return Policy{
		ReliabilityPolicy:   ReliabilityPolicy{ReliabilityKind: structure.ReliabilityReliable, MaxBlockingTime: 100 * time.Millisecond},
		DurabilityPolicy:    DurabilityPolicy{DurabilityKind: DurabilityVolatile},
		HistoryPolicy:       HistoryPolicy{HistoryKind: HistoryKeepLast, Depth: 16},
		DataRepresentations: []DataRepresentationID{DataRepXCDR2, DataRepXCDR1},
		LeaseDuration:       10 * time.Second,
	}
}

// Option mutates a Policy.
type Option func(*Policy)

// Reliable sets ReliabilityKind to Reliable.
func Reliable() Option {
	return func(p *Policy) { p.ReliabilityKind = structure.ReliabilityReliable }
}

// BestEffort sets ReliabilityKind to BestEffort.
func BestEffort() Option {
	return func(p *Policy) { p.ReliabilityKind = structure.ReliabilityBestEffort }
}

// Volatile sets DurabilityKind to Volatile.
func Volatile() Option {
	return func(p *Policy) { p.DurabilityKind = DurabilityVolatile }
}

// TransientLocal enables late-joiner history catch-up.
func TransientLocal() Option {
	return func(p *Policy) { p.DurabilityKind = DurabilityTransientLocal }
}

// KeepLast configures HistoryKeepLast with depth n.
func KeepLast(n int) Option {
	return func(p *Policy) {
		p.HistoryKind = HistoryKeepLast
		p.Depth = n
	}
}

// KeepAll configures HistoryKeepAll.
func KeepAll() Option {
	return func(p *Policy) {
		p.HistoryKind = HistoryKeepAll
		if p.Depth <= 0 {
			p.Depth = 1024
		}
	}
}

// DataRepresentations overrides the offered/requested XCDR representations.
func DataRepresentations(reps ...DataRepresentationID) Option {
	return func(p *Policy) {
		p.DataRepresentations = append([]DataRepresentationID(nil), reps...)
	}
}

// Partitions configures DDS Partition QoS.
func Partitions(names ...string) Option {
	return func(p *Policy) {
		p.Partitions = append([]string(nil), names...)
	}
}

// WithPolicy replaces the base policy directly (great with Go 1.27 promoted field struct literals).
func WithPolicy(base Policy) Option {
	return func(p *Policy) { *p = base }
}
