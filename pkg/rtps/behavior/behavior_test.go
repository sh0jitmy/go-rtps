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

package behavior_test

import (
	"context"
	"net"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/shjtmy/go-rtps/pkg/rtps/behavior"
	"github.com/shjtmy/go-rtps/pkg/rtps/messages"
	"github.com/shjtmy/go-rtps/pkg/rtps/structure"
)

func TestWriterGapOnEvictedHistoryAndReaderGapHandling(t *testing.T) {
	t.Parallel()

	var (
		mu   sync.Mutex
		sent []*messages.Message
	)
	sendFn := func(_ context.Context, msg *messages.Message, _ structure.Locator) error {
		mu.Lock()
		sent = append(sent, msg)
		mu.Unlock()
		return nil
	}

	wGUID := structure.GUID{Prefix: structure.NewGuidPrefix(), EntityID: structure.NewUserEntityID(1, structure.EntityKindUserWriterNoKey)}
	rGUID := structure.GUID{Prefix: structure.NewGuidPrefix(), EntityID: structure.NewUserEntityID(1, structure.EntityKindUserReaderNoKey)}
	loc := structure.LocatorUDPv4(net.IPv4(127, 0, 0, 1), 7411)

	w := behavior.NewWriter(wGUID, true, 2, sendFn)
	w.AddReaderProxy(context.Background(), behavior.ReaderProxy{
		RemoteGUID:      rGUID,
		UnicastLocators: []structure.Locator{loc},
		Reliable:        true,
	}, false)

	// Write 4 samples into depth-2 history -> seq 1 and 2 are evicted.
	for range 4 {
		_, err := w.Write(context.Background(), structure.ChangeAlive, []byte{0, 7, 0, 0, 1}, structure.InstanceHandle{}, "")
		require.NoError(t, err)
	}

	// Reader NACKs seq 1 (evicted) and seq 3 (present).
	ack := &messages.AckNack{
		LittleEndian: true,
		ReaderID:     rGUID.EntityID,
		WriterID:     wGUID.EntityID,
		ReaderSNSet:  structure.NewSequenceNumberSet(structure.SeqFromInt64(1), []structure.SequenceNumber{structure.SeqFromInt64(1), structure.SeqFromInt64(3)}),
		Count:        1,
	}
	w.HandleAckNack(context.Background(), rGUID.Prefix, ack)

	mu.Lock()
	var sawGap bool
	for _, m := range sent {
		for _, sm := range m.Submessages {
			if _, ok := sm.(*messages.Gap); ok {
				sawGap = true
			}
		}
	}
	mu.Unlock()
	assert.True(t, sawGap, "expected writer to emit GAP for evicted sequence number")

	// Verify Reader HandleGap advances cleanly and ignores malformed DataFrag safely.
	var delivered int
	r := behavior.NewReader(rGUID, true, 8, sendFn, func(*structure.CacheChange) { delivered++ })
	r.AddWriterProxy(wGUID, []structure.Locator{loc}, true)
	assert.Equal(t, 1, r.MatchedCount())

	rc := messages.ReceiverContext{SourceGuidPrefix: wGUID.Prefix}
	r.HandleGap(rc, &messages.Gap{
		ReaderID: rGUID.EntityID,
		WriterID: wGUID.EntityID,
		GapStart: structure.SeqFromInt64(1),
		GapList:  structure.NewSequenceNumberSet(structure.SeqFromInt64(3), nil),
	})
	// Malformed DataFrag (zero frag size / oversized sample) must be safely ignored.
	r.HandleDataFrag(rc, &messages.DataFrag{FragmentSize: 0, SampleSize: 100})
	r.HandleDataFrag(rc, &messages.DataFrag{FragmentSize: 100, SampleSize: behavior.MaxReassemblySampleBytes + 1})
	assert.Equal(t, 0, delivered)

	r.RemoveWriterProxy(wGUID)
	assert.Equal(t, 0, r.MatchedCount())
	w.RemoveReaderProxy(rGUID)
	assert.Equal(t, 0, w.MatchedCount())
}
