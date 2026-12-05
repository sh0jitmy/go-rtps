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
	"slices"
	"sync"
)

// CacheChange represents a single data sample stored in an RTPS HistoryCache.
type CacheChange struct {
	Kind           ChangeKind
	WriterGUID     GUID
	SequenceNumber SequenceNumber
	InstanceHandle InstanceHandle
	Timestamp      Time
	Payload        []byte // Complete SerializedPayload (including 4-byte encapsulation header)
	TraceParent    string // Optional W3C traceparent for opt-in OTel tracing
}

// HistoryCache is a thread-safe bounded cache of CacheChanges ordered by SequenceNumber.
type HistoryCache struct {
	mu         sync.RWMutex
	maxSamples int
	changes    map[int64]*CacheChange
	order      []int64
}

// NewHistoryCache constructs a HistoryCache with a defensive sample cap (default 256).
func NewHistoryCache(maxSamples int) *HistoryCache {
	if maxSamples <= 0 {
		maxSamples = 256
	}
	return &HistoryCache{
		maxSamples: maxSamples,
		changes:    make(map[int64]*CacheChange),
	}
}

// Add inserts or replaces a CacheChange, evicting the oldest entry if MaxSamples is exceeded.
func (h *HistoryCache) Add(ch *CacheChange) {
	h.mu.Lock()
	defer h.mu.Unlock()

	seq := ch.SequenceNumber.Value()
	if _, exists := h.changes[seq]; !exists {
		h.order = append(h.order, seq)
		slices.Sort(h.order)
	}
	h.changes[seq] = ch

	for len(h.order) > h.maxSamples {
		oldest := h.order[0]
		h.order = h.order[1:]
		delete(h.changes, oldest)
	}
}

// Get retrieves a CacheChange by sequence number.
func (h *HistoryCache) Get(seq SequenceNumber) (*CacheChange, bool) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	ch, ok := h.changes[seq.Value()]
	return ch, ok
}

// Remove deletes a CacheChange by sequence number.
func (h *HistoryCache) Remove(seq SequenceNumber) {
	h.mu.Lock()
	defer h.mu.Unlock()
	v := seq.Value()
	if _, ok := h.changes[v]; !ok {
		return
	}
	delete(h.changes, v)
	idx, found := slices.BinarySearch(h.order, v)
	if found {
		h.order = slices.Delete(h.order, idx, idx+1)
	}
}

// Len returns the number of cached changes.
func (h *HistoryCache) Len() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.order)
}

// MinSeq returns the lowest SequenceNumber in the cache (or SequenceNumberUnknown if empty).
func (h *HistoryCache) MinSeq() SequenceNumber {
	h.mu.RLock()
	defer h.mu.RUnlock()
	if len(h.order) == 0 {
		return SequenceNumberUnknown
	}
	return SeqFromInt64(h.order[0])
}

// MaxSeq returns the highest SequenceNumber in the cache (or SequenceNumberUnknown if empty).
func (h *HistoryCache) MaxSeq() SequenceNumber {
	h.mu.RLock()
	defer h.mu.RUnlock()
	if len(h.order) == 0 {
		return SequenceNumberUnknown
	}
	return SeqFromInt64(h.order[len(h.order)-1])
}

// All returns a snapshot slice of all CacheChanges in ascending SequenceNumber order.
func (h *HistoryCache) All() []*CacheChange {
	h.mu.RLock()
	defer h.mu.RUnlock()
	out := make([]*CacheChange, 0, len(h.order))
	for _, seq := range h.order {
		if ch, ok := h.changes[seq]; ok {
			out = append(out, ch)
		}
	}
	return out
}
