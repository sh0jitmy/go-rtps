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

// Package behavior implements OMG RTPS 2.3/2.4 Stateless/Stateful Writer and Reader
// state machines, Heartbeat/AckNack retransmission, and DATA_FRAG fragmentation/reassembly.
package behavior

import (
	"context"
	"strconv"
	"sync"
	"sync/atomic"

	"github.com/shjtmy/go-rtps/pkg/rtps/messages"
	"github.com/shjtmy/go-rtps/pkg/rtps/structure"
)

const (
	// DefaultFragmentSize is the conservative UDP MTU-safe fragment size for DATA_FRAG.
	DefaultFragmentSize = 1200
	// MaxReassemblySampleBytes caps in-flight fragmented sample reassembly (DoS protection).
	MaxReassemblySampleBytes = 4 * 1024 * 1024
	// MaxPendingFragments caps concurrent incomplete fragmented samples per reader.
	MaxPendingFragments = 64
)

// SendFunc sends a serialized RTPS Message to a target Locator.
type SendFunc func(ctx context.Context, msg *messages.Message, dest structure.Locator) error

// DeliveryFunc notifies a consumer when a complete CacheChange is ready.
type DeliveryFunc func(ch *structure.CacheChange)

// ReaderProxy tracks a matched remote RTPS Reader on a StatefulWriter.
type ReaderProxy struct {
	RemoteGUID      structure.GUID
	UnicastLocators []structure.Locator
	Reliable        bool
	AckedSeq        int64
}

// Writer implements both Stateless and Stateful RTPS Writer behavior with DATA_FRAG support.
type Writer struct {
	GUID           structure.GUID
	HeaderTemplate messages.Header
	Reliable       bool
	FragmentSize   int
	History        *structure.HistoryCache
	Send           SendFunc
	OnRetransmit   func(kind string)

	mu            sync.RWMutex
	nextSeq       int64
	hbCount       atomic.Int32
	proxies       map[structure.GUID]*ReaderProxy
	statelessLocs []structure.Locator
}

// NewWriter creates a Writer (stateful when reliable or proxies added; stateless locators also supported).
func NewWriter(guid structure.GUID, reliable bool, historyDepth int, send SendFunc) *Writer {
	return &Writer{
		GUID: guid,
		HeaderTemplate: messages.Header{
			Version:    structure.ProtocolVersion24,
			VendorID:   structure.VendorIDGoRTPS,
			GuidPrefix: guid.Prefix,
		},
		Reliable:     reliable,
		FragmentSize: DefaultFragmentSize,
		History:      structure.NewHistoryCache(historyDepth),
		Send:         send,
		proxies:      make(map[structure.GUID]*ReaderProxy),
	}
}

// AddLocator registers a stateless destination locator (e.g. SPDP multicast).
func (w *Writer) AddLocator(loc structure.Locator) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, existing := range w.statelessLocs {
		if existing == loc {
			return
		}
	}
	w.statelessLocs = append(w.statelessLocs, loc)
}

// AddReaderProxy matches a remote RTPS Reader and optionally sends TransientLocal history.
func (w *Writer) AddReaderProxy(ctx context.Context, proxy ReaderProxy, sendHistory bool) {
	w.mu.Lock()
	p := proxy
	w.proxies[proxy.RemoteGUID] = &p
	w.mu.Unlock()

	if sendHistory {
		for _, ch := range w.History.All() {
			for _, loc := range p.UnicastLocators {
				_ = w.sendChange(ctx, ch, p.RemoteGUID, loc)
			}
		}
		if w.Reliable && w.History.Len() > 0 {
			_ = w.SendHeartbeat(ctx)
		}
	}
}

// RemoveReaderProxy unmatches a remote RTPS Reader.
func (w *Writer) RemoveReaderProxy(guid structure.GUID) {
	w.mu.Lock()
	defer w.mu.Unlock()
	delete(w.proxies, guid)
}

// MatchedCount returns the number of currently matched remote readers.
func (w *Writer) MatchedCount() int {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return len(w.proxies)
}

// Write creates a new CacheChange, stores it in HistoryCache, and dispatches DATA / DATA_FRAG packets.
func (w *Writer) Write(ctx context.Context, kind structure.ChangeKind, payload []byte, keyHash structure.InstanceHandle, traceParent string) (*structure.CacheChange, error) {
	w.mu.Lock()
	w.nextSeq++
	seq := structure.SeqFromInt64(w.nextSeq)
	proxies := make([]*ReaderProxy, 0, len(w.proxies))
	for _, p := range w.proxies {
		proxies = append(proxies, p)
	}
	locs := append([]structure.Locator(nil), w.statelessLocs...)
	w.mu.Unlock()

	cp := make([]byte, len(payload))
	copy(cp, payload)

	ch := &structure.CacheChange{
		Kind:           kind,
		WriterGUID:     w.GUID,
		SequenceNumber: seq,
		InstanceHandle: keyHash,
		Timestamp:      structure.TimeNow(),
		Payload:        cp,
		TraceParent:    traceParent,
	}
	w.History.Add(ch)

	for _, loc := range locs {
		_ = w.sendChange(ctx, ch, structure.GUID{EntityID: structure.EntityIDUnknown}, loc)
	}
	for _, p := range proxies {
		for _, loc := range p.UnicastLocators {
			_ = w.sendChange(ctx, ch, p.RemoteGUID, loc)
		}
	}
	return ch, nil
}

// SendHeartbeat sends a HEARTBEAT submessage to all matched reliable ReaderProxies.
func (w *Writer) SendHeartbeat(ctx context.Context) error {
	if !w.Reliable || w.History.Len() == 0 {
		return nil
	}
	first := w.History.MinSeq()
	last := w.History.MaxSeq()
	cnt := structure.Count(w.hbCount.Add(1))

	w.mu.RLock()
	proxies := make([]*ReaderProxy, 0, len(w.proxies))
	for _, p := range w.proxies {
		if p.Reliable {
			proxies = append(proxies, p)
		}
	}
	w.mu.RUnlock()

	for _, p := range proxies {
		msg := &messages.Message{
			Header: w.HeaderTemplate,
			Submessages: []messages.Submessage{
				&messages.InfoDestination{LittleEndian: true, GuidPrefix: p.RemoteGUID.Prefix},
				&messages.Heartbeat{
					LittleEndian: true,
					ReaderID:     p.RemoteGUID.EntityID,
					WriterID:     w.GUID.EntityID,
					FirstSN:      first,
					LastSN:       last,
					Count:        cnt,
				},
			},
		}
		for _, loc := range p.UnicastLocators {
			_ = w.Send(ctx, msg, loc)
		}
	}
	return nil
}

// HandleAckNack processes an incoming ACKNACK and retransmits missing changes (or GAP if evicted).
func (w *Writer) HandleAckNack(ctx context.Context, srcPrefix structure.GuidPrefix, ack *messages.AckNack) {
	remoteGUID := structure.GUID{Prefix: srcPrefix, EntityID: ack.ReaderID}
	w.mu.Lock()
	proxy, ok := w.proxies[remoteGUID]
	if ok && ack.ReaderSNSet.Base.Value()-1 > proxy.AckedSeq {
		proxy.AckedSeq = ack.ReaderSNSet.Base.Value() - 1
	}
	w.mu.Unlock()
	if !ok {
		return
	}

	missing := ack.ReaderSNSet.Missing()
	for _, seq := range missing {
		ch, found := w.History.Get(seq)
		if found {
			if w.OnRetransmit != nil {
				w.OnRetransmit("acknack")
			}
			for _, loc := range proxy.UnicastLocators {
				_ = w.sendChange(ctx, ch, remoteGUID, loc)
			}
		} else {
			// Evicted sample -> send GAP so the reader advances cleanly.
			gapMsg := &messages.Message{
				Header: w.HeaderTemplate,
				Submessages: []messages.Submessage{
					&messages.InfoDestination{LittleEndian: true, GuidPrefix: remoteGUID.Prefix},
					&messages.Gap{
						LittleEndian: true,
						ReaderID:     remoteGUID.EntityID,
						WriterID:     w.GUID.EntityID,
						GapStart:     seq,
						GapList:      structure.NewSequenceNumberSet(seq.Inc(), nil),
					},
				},
			}
			for _, loc := range proxy.UnicastLocators {
				_ = w.Send(ctx, gapMsg, loc)
			}
		}
	}
}

func (w *Writer) sendChange(ctx context.Context, ch *structure.CacheChange, dstGUID structure.GUID, dest structure.Locator) error {
	var inlineQoS messages.ParameterList
	if ch.InstanceHandle != (structure.InstanceHandle{}) {
		inlineQoS = append(inlineQoS, messages.Parameter{
			ID:    structure.PIDKeyHash,
			Value: append([]byte(nil), ch.InstanceHandle[:]...),
		})
	}
	if ch.Kind != structure.ChangeAlive {
		var status [4]byte
		switch ch.Kind {
		case structure.ChangeNotAliveDisposed:
			status[3] = 0x01
		case structure.ChangeNotAliveUnregistered:
			status[3] = 0x02
		}
		inlineQoS = append(inlineQoS, messages.Parameter{
			ID:    structure.PIDStatusInfo,
			Value: status[:],
		})
	}
	if ch.TraceParent != "" {
		inlineQoS = append(inlineQoS, messages.Parameter{
			ID:    structure.PIDOtelTraceContext,
			Value: []byte(ch.TraceParent),
		})
	}

	fragSize := w.FragmentSize
	if fragSize <= 0 {
		fragSize = DefaultFragmentSize
	}

	// Single DATA submessage if payload fits within MTU fragment budget.
	if len(ch.Payload) <= fragSize {
		subs := []messages.Submessage{
			&messages.InfoTimestamp{LittleEndian: true, Timestamp: ch.Timestamp},
		}
		if dstGUID.Prefix != structure.GuidPrefixUnknown {
			subs = append(subs, &messages.InfoDestination{LittleEndian: true, GuidPrefix: dstGUID.Prefix})
		}
		subs = append(subs, &messages.Data{
			LittleEndian:      true,
			ReaderID:          dstGUID.EntityID,
			WriterID:          w.GUID.EntityID,
			WriterSN:          ch.SequenceNumber,
			InlineQoS:         inlineQoS,
			SerializedPayload: ch.Payload,
		})
		return w.Send(ctx, &messages.Message{Header: w.HeaderTemplate, Submessages: subs}, dest)
	}

	// Fragmented DATA_FRAG transmission for large payloads.
	totalLen := len(ch.Payload)
	fragNum := uint32(1)
	for offset := 0; offset < totalLen; offset += fragSize {
		end := min(offset+fragSize, totalLen)
		subs := []messages.Submessage{
			&messages.InfoTimestamp{LittleEndian: true, Timestamp: ch.Timestamp},
		}
		if dstGUID.Prefix != structure.GuidPrefixUnknown {
			subs = append(subs, &messages.InfoDestination{LittleEndian: true, GuidPrefix: dstGUID.Prefix})
		}
		var fragQoS messages.ParameterList
		if fragNum == 1 {
			fragQoS = inlineQoS
		}
		subs = append(subs, &messages.DataFrag{
			LittleEndian:      true,
			ReaderID:          dstGUID.EntityID,
			WriterID:          w.GUID.EntityID,
			WriterSN:          ch.SequenceNumber,
			FragmentStartNum:  structure.FragmentNumber(fragNum),
			FragmentsInSubmsg: 1,
			FragmentSize:      uint16(fragSize), // #nosec G115 -- DefaultFragmentSize <= 65535.
			SampleSize:        uint32(totalLen), // #nosec G115 -- payload bounded by MaxReassemblySampleBytes.
			InlineQoS:         fragQoS,
			SerializedPayload: ch.Payload[offset:end],
		})
		if err := w.Send(ctx, &messages.Message{Header: w.HeaderTemplate, Submessages: subs}, dest); err != nil {
			return err
		}
		fragNum++
	}
	return nil
}

// WriterProxy tracks a matched remote RTPS Writer on a StatefulReader.
type WriterProxy struct {
	RemoteGUID      structure.GUID
	UnicastLocators []structure.Locator
	Reliable        bool
	Received        map[int64]bool
	Pending         map[int64]*structure.CacheChange // Out-of-order buffer for Reliable in-order delivery
	HighestContig   int64
}

type fragBuffer struct {
	sampleSize uint32
	fragSize   uint16
	totalFrags int
	received   map[uint32][]byte
	inlineQoS  messages.ParameterList
}

// Reader implements Stateless and Stateful RTPS Reader behavior, AckNack generation, and DATA_FRAG reassembly.
type Reader struct {
	GUID           structure.GUID
	HeaderTemplate messages.Header
	Reliable       bool
	History        *structure.HistoryCache
	Send           SendFunc
	OnDelivery     DeliveryFunc

	mu          sync.Mutex
	ackCount    atomic.Int32
	proxies     map[structure.GUID]*WriterProxy
	reassembly  map[string]*fragBuffer
	seenBestEff map[structure.GUID]int64
}

// NewReader creates an RTPS Reader.
func NewReader(guid structure.GUID, reliable bool, historyDepth int, send SendFunc, onDelivery DeliveryFunc) *Reader {
	return &Reader{
		GUID: guid,
		HeaderTemplate: messages.Header{
			Version:    structure.ProtocolVersion24,
			VendorID:   structure.VendorIDGoRTPS,
			GuidPrefix: guid.Prefix,
		},
		Reliable:    reliable,
		History:     structure.NewHistoryCache(historyDepth),
		Send:        send,
		OnDelivery:  onDelivery,
		proxies:     make(map[structure.GUID]*WriterProxy),
		reassembly:  make(map[string]*fragBuffer),
		seenBestEff: make(map[structure.GUID]int64),
	}
}

// AddWriterProxy registers a matched remote RTPS Writer.
func (r *Reader) AddWriterProxy(guid structure.GUID, locs []structure.Locator, reliable bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.proxies[guid]; exists {
		return
	}
	r.proxies[guid] = &WriterProxy{
		RemoteGUID:      guid,
		UnicastLocators: append([]structure.Locator(nil), locs...),
		Reliable:        reliable,
		Received:        make(map[int64]bool),
		Pending:         make(map[int64]*structure.CacheChange),
	}
}

// RemoveWriterProxy unregisters a remote RTPS Writer.
func (r *Reader) RemoveWriterProxy(guid structure.GUID) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.proxies, guid)
}

// MatchedCount returns the number of matched remote writers.
func (r *Reader) MatchedCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.proxies)
}

// HandleData processes an inbound DATA submessage, deduplicates, stores, and delivers.
func (r *Reader) HandleData(rc messages.ReceiverContext, d *messages.Data) {
	writerGUID := structure.GUID{Prefix: rc.SourceGuidPrefix, EntityID: d.WriterID}
	ch := buildCacheChange(writerGUID, d.WriterSN, rc.Timestamp, d.InlineQoS, d.SerializedPayload)
	r.acceptChange(writerGUID, ch)
}

// HandleDataFrag reassembles fragmented samples safely under MaxReassemblySampleBytes bounds.
func (r *Reader) HandleDataFrag(rc messages.ReceiverContext, df *messages.DataFrag) {
	if df.FragmentSize == 0 || df.SampleSize == 0 || df.SampleSize > MaxReassemblySampleBytes {
		return
	}
	totalFrags := int((df.SampleSize + uint32(df.FragmentSize) - 1) / uint32(df.FragmentSize))
	if totalFrags <= 0 || totalFrags > 4096 || df.FragmentStartNum == 0 || int(df.FragmentStartNum) > totalFrags {
		return
	}
	writerGUID := structure.GUID{Prefix: rc.SourceGuidPrefix, EntityID: df.WriterID}
	key := writerGUID.String() + ":" + strconv.FormatInt(df.WriterSN.Value(), 10)

	r.mu.Lock()
	fb, ok := r.reassembly[key]
	if !ok {
		if len(r.reassembly) >= MaxPendingFragments {
			r.mu.Unlock()
			return
		}
		fb = &fragBuffer{
			sampleSize: df.SampleSize,
			fragSize:   df.FragmentSize,
			totalFrags: totalFrags,
			received:   make(map[uint32][]byte, totalFrags),
		}
		r.reassembly[key] = fb
	}
	if len(df.InlineQoS) > 0 && len(fb.inlineQoS) == 0 {
		fb.inlineQoS = df.InlineQoS
	}
	cp := make([]byte, len(df.SerializedPayload))
	copy(cp, df.SerializedPayload)
	fb.received[uint32(df.FragmentStartNum)] = cp

	if len(fb.received) < fb.totalFrags {
		r.mu.Unlock()
		return
	}
	// All fragments arrived: reassemble.
	full := make([]byte, 0, fb.sampleSize)
	for i := uint32(1); i <= uint32(fb.totalFrags); i++ { // #nosec G115 -- totalFrags <= 4096.
		full = append(full, fb.received[i]...)
	}
	if len(full) > int(fb.sampleSize) {
		full = full[:fb.sampleSize]
	}
	iq := fb.inlineQoS
	delete(r.reassembly, key)
	r.mu.Unlock()

	ch := buildCacheChange(writerGUID, df.WriterSN, rc.Timestamp, iq, full)
	r.acceptChange(writerGUID, ch)
}

// HandleHeartbeat responds with ACKNACK requesting any missing sequence numbers in [FirstSN, LastSN].
func (r *Reader) HandleHeartbeat(ctx context.Context, rc messages.ReceiverContext, hb *messages.Heartbeat, from structure.Locator) {
	if !r.Reliable {
		return
	}
	writerGUID := structure.GUID{Prefix: rc.SourceGuidPrefix, EntityID: hb.WriterID}

	r.mu.Lock()
	proxy, ok := r.proxies[writerGUID]
	if !ok {
		proxy = &WriterProxy{
			RemoteGUID:      writerGUID,
			UnicastLocators: []structure.Locator{from},
			Reliable:        true,
			Received:        make(map[int64]bool),
			Pending:         make(map[int64]*structure.CacheChange),
		}
		r.proxies[writerGUID] = proxy
	}
	if proxy.HighestContig < hb.FirstSN.Value()-1 {
		proxy.HighestContig = hb.FirstSN.Value() - 1
	}

	var missing []structure.SequenceNumber
	start := max(hb.FirstSN.Value(), proxy.HighestContig+1)
	for seq := start; seq <= hb.LastSN.Value() && len(missing) < structure.MaxBitmapBits; seq++ {
		if !proxy.Received[seq] {
			missing = append(missing, structure.SeqFromInt64(seq))
		}
	}
	base := structure.SeqFromInt64(proxy.HighestContig + 1)
	locs := append([]structure.Locator(nil), proxy.UnicastLocators...)
	r.mu.Unlock()

	if len(missing) == 0 && hb.Final {
		return
	}

	ack := &messages.AckNack{
		LittleEndian: true,
		Final:        len(missing) == 0,
		ReaderID:     r.GUID.EntityID,
		WriterID:     hb.WriterID,
		ReaderSNSet:  structure.NewSequenceNumberSet(base, missing),
		Count:        structure.Count(r.ackCount.Add(1)),
	}
	msg := &messages.Message{
		Header: r.HeaderTemplate,
		Submessages: []messages.Submessage{
			&messages.InfoDestination{LittleEndian: true, GuidPrefix: writerGUID.Prefix},
			ack,
		},
	}
	for _, loc := range locs {
		_ = r.Send(ctx, msg, loc)
	}
}

// HandleGap marks skipped sequence numbers as irrelevant so HighestContig advances.
func (r *Reader) HandleGap(rc messages.ReceiverContext, g *messages.Gap) {
	writerGUID := structure.GUID{Prefix: rc.SourceGuidPrefix, EntityID: g.WriterID}
	r.mu.Lock()
	defer r.mu.Unlock()
	proxy, ok := r.proxies[writerGUID]
	if !ok {
		return
	}
	for seq := g.GapStart.Value(); seq < g.GapList.Base.Value(); seq++ {
		proxy.Received[seq] = true
	}
	for _, seq := range g.GapList.Missing() {
		proxy.Received[seq.Value()] = true
	}
	for proxy.Received[proxy.HighestContig+1] {
		proxy.HighestContig++
	}
}

func (r *Reader) acceptChange(writerGUID structure.GUID, ch *structure.CacheChange) {
	var ready []*structure.CacheChange

	r.mu.Lock()
	seq := ch.SequenceNumber.Value()
	if proxy, ok := r.proxies[writerGUID]; ok {
		if proxy.Received[seq] {
			r.mu.Unlock()
			return
		}
		proxy.Received[seq] = true
		if r.Reliable && proxy.Reliable {
			proxy.Pending[seq] = ch
			for {
				next := proxy.HighestContig + 1
				if !proxy.Received[next] {
					break
				}
				proxy.HighestContig = next
				if c, exists := proxy.Pending[next]; exists {
					ready = append(ready, c)
					delete(proxy.Pending, next)
				}
			}
		} else {
			for proxy.Received[proxy.HighestContig+1] {
				proxy.HighestContig++
			}
			ready = append(ready, ch)
		}
	} else {
		if prev, ok := r.seenBestEff[writerGUID]; ok && seq <= prev {
			r.mu.Unlock()
			return
		}
		r.seenBestEff[writerGUID] = seq
		ready = append(ready, ch)
	}
	r.mu.Unlock()

	for _, item := range ready {
		r.History.Add(item)
		if r.OnDelivery != nil {
			r.OnDelivery(item)
		}
	}
}

func buildCacheChange(writerGUID structure.GUID, seq structure.SequenceNumber, ts structure.Time, iq messages.ParameterList, payload []byte) *structure.CacheChange {
	ch := &structure.CacheChange{
		Kind:           structure.ChangeAlive,
		WriterGUID:     writerGUID,
		SequenceNumber: seq,
		Timestamp:      ts,
		Payload:        payload,
	}
	if p, ok := iq.Find(structure.PIDKeyHash); ok && len(p.Value) >= 16 {
		copy(ch.InstanceHandle[:], p.Value[:16])
	}
	if p, ok := iq.Find(structure.PIDStatusInfo); ok && len(p.Value) >= 4 {
		switch {
		case p.Value[3]&0x01 != 0:
			ch.Kind = structure.ChangeNotAliveDisposed
		case p.Value[3]&0x02 != 0:
			ch.Kind = structure.ChangeNotAliveUnregistered
		}
	}
	if p, ok := iq.Find(structure.PIDOtelTraceContext); ok {
		ch.TraceParent = string(p.Value)
	}
	return ch
}
