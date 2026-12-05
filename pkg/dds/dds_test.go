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

package dds_test

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"net"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/goleak"

	"github.com/shjtmy/go-rtps/pkg/cdr"
	"github.com/shjtmy/go-rtps/pkg/dds"
	"github.com/shjtmy/go-rtps/pkg/dds/qos"
	"github.com/shjtmy/go-rtps/pkg/o11y"
	"github.com/shjtmy/go-rtps/pkg/rtps/messages"
	"github.com/shjtmy/go-rtps/pkg/rtps/structure"
	"github.com/shjtmy/go-rtps/pkg/rtps/transport"
	"github.com/shjtmy/go-rtps/pkg/security"
)

func TestMain(m *testing.M) {
	goleak.VerifyTestMain(m)
}

type telemetryMsg struct {
	SensorID string
	Celsius  float64
	Blob     []byte
}

func (*telemetryMsg) TypeName() string { return "robotics::Telemetry" }

func (m *telemetryMsg) KeyHash() ([16]byte, error) {
	enc := cdr.NewEncoder(cdr.CDRBE, nil)
	_ = enc.WriteString(m.SensorID)
	return cdr.ComputeKeyHash(enc.Bytes()), nil
}

func (m *telemetryMsg) MarshalCDR(enc *cdr.Encoder) error {
	if err := enc.WriteString(m.SensorID); err != nil {
		return err
	}
	enc.WriteFloat64(m.Celsius)
	return enc.WriteOctetSeq(m.Blob)
}

func (m *telemetryMsg) UnmarshalCDR(dec *cdr.Decoder) error {
	var err error
	if m.SensorID, err = dec.ReadString(); err != nil {
		return err
	}
	if m.Celsius, err = dec.ReadFloat64(); err != nil {
		return err
	}
	m.Blob, err = dec.ReadOctetSeq(65536)
	return err
}

func TestDDSGenericMethodsReliableDiscoveryAndRetransmit(t *testing.T) {
	t.Parallel()

	bus := transport.NewMemoryBus()
	// Drop the very first user DATA packet to verify Reliable HEARTBEAT/ACKNACK recovery!
	var droppedOnce atomic.Bool
	bus.SetDropHook(func(_, _ structure.Locator, payload []byte) bool {
		dec, err := messages.UnmarshalMessage(payload)
		if err != nil {
			return false
		}
		for _, sm := range dec.Submessages {
			if d, ok := sm.Submessage.(*messages.Data); ok {
				if d.WriterID[3] == structure.EntityKindUserWriterWithKey && droppedOnce.CompareAndSwap(false, true) {
					return true
				}
			}
		}
		return false
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	metrics, err := o11y.NewMetrics()
	require.NoError(t, err)
	defer func() { _ = metrics.Shutdown(context.Background()) }()

	ep1 := bus.NewEndpoint()
	ep2 := bus.NewEndpoint()

	p1, err := dds.NewParticipant(ctx,
		dds.Domain(0),
		dds.WithName("pub-node"),
		dds.WithTransport(ep1),
		dds.WithMetrics(metrics),
		dds.WithDiagServer("127.0.0.1:0", "", false),
		dds.WithDiscoveryIntervals(30*time.Millisecond, 30*time.Millisecond),
	)
	require.NoError(t, err)
	defer func() { require.NoError(t, p1.Close()) }()

	p2, err := dds.NewParticipant(ctx,
		dds.Domain(0),
		dds.WithName("sub-node"),
		dds.WithTransport(ep2),
		dds.WithDiscoveryIntervals(30*time.Millisecond, 30*time.Millisecond),
	)
	require.NoError(t, err)
	defer func() { require.NoError(t, p2.Close()) }()

	// Go 1.27 Generic Methods API!
	writer, err := p1.Publish[*telemetryMsg]("robotics/temp", qos.Reliable(), qos.TransientLocal(), qos.KeepLast(8))
	require.NoError(t, err)

	reader, err := p2.Subscribe[*telemetryMsg]("robotics/temp", qos.Reliable(), qos.TransientLocal())
	require.NoError(t, err)

	require.Eventually(t, func() bool {
		return writer.MatchedReaders() == 1 && reader.MatchedWriters() == 1
	}, 2*time.Second, 15*time.Millisecond)

	// Send both a normal sample (first packet gets dropped & retransmitted!) and a large DATA_FRAG sample!
	require.NoError(t, writer.Write(ctx, &telemetryMsg{SensorID: "s-01", Celsius: 24.5, Blob: []byte("small")}))
	large := make([]byte, 3500)
	for i := range large {
		large[i] = byte(i % 251)
	}
	require.NoError(t, writer.Write(ctx, &telemetryMsg{SensorID: "s-02", Celsius: 29.0, Blob: large}))

	var received []*telemetryMsg
	for sample, err := range reader.Samples(ctx) {
		require.NoError(t, err)
		require.True(t, sample.Info.ValidData)
		assert.Equal(t, cdr.XCDR2LE, sample.Info.Representation)
		received = append(received, sample.Data)
		if len(received) == 2 {
			break
		}
	}
	assert.True(t, droppedOnce.Load(), "expected first DATA packet to have been dropped and recovered via ACKNACK")
	assert.Equal(t, "s-01", received[0].SensorID)
	assert.InDelta(t, 24.5, received[0].Celsius, 1e-9)
	assert.Equal(t, "s-02", received[1].SensorID)
	assert.Equal(t, large, received[1].Blob)
	assert.NotEmpty(t, writer.GUID().String())
	assert.NotEmpty(t, reader.GUID().String())
	assert.Equal(t, uint32(0), p1.DomainID())
	assert.NotEmpty(t, p1.GUID().String())
	assert.NotEmpty(t, p1.LocalLocator().String())

	// Also exercise explicit Publisher/Subscriber + Dispose/Unregister lifecycle!
	pub := p1.CreatePublisher(qos.Reliable())
	sub := p2.CreateSubscriber(qos.Reliable())
	top1, err := p1.Topic[*telemetryMsg]("robotics/lifecycle")
	require.NoError(t, err)
	assert.Equal(t, "robotics/lifecycle", top1.Name())
	assert.Equal(t, "robotics::Telemetry", top1.TypeName())
	top2, err := p2.Topic[*telemetryMsg]("robotics/lifecycle")
	require.NoError(t, err)
	lw, err := pub.CreateWriter[*telemetryMsg](top1)
	require.NoError(t, err)
	lr, err := sub.CreateReader[*telemetryMsg](top2)
	require.NoError(t, err)
	require.Eventually(t, func() bool { return lw.MatchedReaders() == 1 && lr.MatchedWriters() == 1 }, 2*time.Second, 15*time.Millisecond)
	require.NoError(t, lw.Dispose(ctx, &telemetryMsg{SensorID: "s-01"}))
	disposed, err := lr.Take(ctx)
	require.NoError(t, err)
	assert.Equal(t, structure.ChangeNotAliveDisposed, disposed.Info.ChangeKind)
	require.NoError(t, lw.Unregister(ctx, &telemetryMsg{SensorID: "s-01"}))
	unreg, err := lr.Take(ctx)
	require.NoError(t, err)
	assert.Equal(t, structure.ChangeNotAliveUnregistered, unreg.Info.ChangeKind)

	// Verify local Fail-Closed diagnostic endpoint exposes live topology without payloads.
	resp, err := http.Get("http://" + p1.DiagAddr() + "/diag/snapshot")
	require.NoError(t, err)
	var snap dds.DiagnosticSnapshot
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&snap))
	require.NoError(t, resp.Body.Close())
	assert.Equal(t, "pub-node", snap.Name)
	assert.Len(t, snap.DiscoveredPeers, 1)
	assert.Len(t, snap.LocalWriters, 2)
}

func TestDDSEncryptedAndACLAndQoSDiagnostics(t *testing.T) {
	t.Parallel()

	key := make([]byte, 32)
	_, err := rand.Read(key)
	require.NoError(t, err)
	c1, err := security.NewCryptoTransform(key)
	require.NoError(t, err)
	c2, err := security.NewCryptoTransform(key)
	require.NoError(t, err)

	acl := security.NewAccessController(
		security.AccessRule{Subject: "secure-pub", DomainID: 7, Topic: "secure/topic", Actions: []security.Action{security.ActionPublish}},
		security.AccessRule{Subject: "secure-sub", DomainID: 7, Topic: "secure/topic", Actions: []security.Action{security.ActionSubscribe}},
	)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Real UDPv4 loopback transport!
	u1, err := transport.NewUDPv4Transport(transport.UDPv4Config{BindIP: net.IPv4(127, 0, 0, 1)})
	require.NoError(t, err)
	u2, err := transport.NewUDPv4Transport(transport.UDPv4Config{BindIP: net.IPv4(127, 0, 0, 1)})
	require.NoError(t, err)

	var mismatchCount atomic.Int32
	p1, err := dds.NewParticipant(ctx,
		dds.Domain(7),
		dds.WithName("secure-pub"),
		dds.WithTransport(u1),
		dds.WithInitialPeers(u2.LocalLocator()),
		dds.WithSecurity(&security.Config{AccessController: acl, Crypto: c1}),
		dds.WithDiscoveryIntervals(30*time.Millisecond, 30*time.Millisecond),
		dds.OnDiagnostic(func(ev dds.DiagnosticEvent) {
			if ev.Code == dds.DiagIncompatibleQoS {
				mismatchCount.Add(1)
			}
		}),
	)
	require.NoError(t, err)
	defer func() { require.NoError(t, p1.Close()) }()

	p2, err := dds.NewParticipant(ctx,
		dds.Domain(7),
		dds.WithName("secure-sub"),
		dds.WithTransport(u2),
		dds.WithInitialPeers(u1.LocalLocator()),
		dds.WithSecurity(&security.Config{AccessController: acl, Crypto: c2}),
		dds.WithDiscoveryIntervals(30*time.Millisecond, 30*time.Millisecond),
	)
	require.NoError(t, err)
	defer func() { require.NoError(t, p2.Close()) }()

	// ACL denies unauthorized topic.
	_, err = p1.Publish[*telemetryMsg]("forbidden/topic")
	require.ErrorIs(t, err, security.ErrAccessDenied)

	// Encrypted pub/sub over real UDPv4 succeeds.
	w, err := p1.Publish[*telemetryMsg]("secure/topic", qos.BestEffort())
	require.NoError(t, err)
	// Subscribing as Reliable against BestEffort writer triggers DiagIncompatibleQoS!
	_, err = p2.Subscribe[*telemetryMsg]("secure/topic", qos.Reliable())
	require.NoError(t, err)
	require.Eventually(t, func() bool { return mismatchCount.Load() >= 1 }, 2*time.Second, 20*time.Millisecond)

	// Subscribing as BestEffort matches and receives AES-256-GCM encrypted UDPv4 sample!
	r, err := p2.Subscribe[*telemetryMsg]("secure/topic", qos.BestEffort())
	require.NoError(t, err)
	require.Eventually(t, func() bool { return w.MatchedReaders() == 1 && r.MatchedWriters() == 1 }, 2*time.Second, 20*time.Millisecond)

	require.NoError(t, w.Write(ctx, &telemetryMsg{SensorID: "enc-1", Celsius: 42.0}))
	got, err := r.Take(ctx)
	require.NoError(t, err)
	assert.Equal(t, "enc-1", got.Data.SensorID)
	assert.InDelta(t, 42.0, got.Data.Celsius, 1e-9)
}
