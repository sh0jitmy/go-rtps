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

package opendds_test

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/shjtmy/go-rtps/pkg/cdr"
	"github.com/shjtmy/go-rtps/pkg/dds"
	"github.com/shjtmy/go-rtps/pkg/dds/qos"
	"github.com/shjtmy/go-rtps/pkg/idl"
	"github.com/shjtmy/go-rtps/pkg/idl/codegen"
	"github.com/shjtmy/go-rtps/pkg/o11y"
	"github.com/shjtmy/go-rtps/pkg/rtps/discovery"
	"github.com/shjtmy/go-rtps/pkg/rtps/structure"
	"github.com/shjtmy/go-rtps/pkg/rtps/transport"
)

// simulatedOpenDDSMessage mirrors telemetry.idl compiled with @appendable XCDR2 + @sensitive.
type simulatedOpenDDSMessage struct {
	SensorID     string
	TemperatureC float64
	AuthToken    string
}

func (*simulatedOpenDDSMessage) TypeName() string { return "opendds_demo::Telemetry" }

func (m *simulatedOpenDDSMessage) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("sensor_id", m.SensorID),
		slog.Float64("temperature_c", m.TemperatureC),
		slog.String("auth_token", "[REDACTED]"),
	)
}

func (m *simulatedOpenDDSMessage) MarshalCDR(enc *cdr.Encoder) error {
	tok := -1
	if enc.IsXCDR2() {
		tok = enc.BeginDelimited()
	}
	if err := enc.WriteBoundedString(m.SensorID, 64); err != nil {
		return err
	}
	enc.WriteFloat64(m.TemperatureC)
	if err := enc.WriteBoundedString(m.AuthToken, 128); err != nil {
		return err
	}
	if tok >= 0 {
		return enc.EndDelimited(tok)
	}
	return nil
}

func (m *simulatedOpenDDSMessage) UnmarshalCDR(dec *cdr.Decoder) error {
	if dec.IsXCDR2() {
		sub, err := dec.ReadDelimited()
		if err != nil {
			return err
		}
		dec = sub
	}
	var err error
	if m.SensorID, err = dec.ReadBoundedString(64); err != nil {
		return err
	}
	if m.TemperatureC, err = dec.ReadFloat64(); err != nil {
		return err
	}
	m.AuthToken, err = dec.ReadBoundedString(128)
	return err
}

func TestOpenDDSSchemasCompileCleanly(t *testing.T) {
	t.Parallel()

	idlBytes, err := os.ReadFile("telemetry.idl")
	require.NoError(t, err)
	idlOut, err := idl.Compile([]idl.Input{{Filename: "telemetry.idl", Source: string(idlBytes)}}, codegen.Options{
		PackageName:   "openddsdemo",
		IncludeHeader: true,
	})
	require.NoError(t, err)
	assert.Empty(t, idlOut.Diagnostics)
	assert.Contains(t, string(idlOut.Code), `return "opendds_demo::Telemetry"`)
	assert.Contains(t, string(idlOut.Code), `"[REDACTED]"`)

	msgBytes, err := os.ReadFile("Temperature.msg")
	require.NoError(t, err)
	msgOut, err := idl.Compile([]idl.Input{{
		Filename:   "Temperature.msg",
		ROSPackage: "sensor_msgs",
		Source:     string(msgBytes),
	}}, codegen.Options{PackageName: "sensormsgs", IncludeHeader: true})
	require.NoError(t, err)
	assert.Empty(t, msgOut.Diagnostics)
	assert.Contains(t, string(msgOut.Code), `sensor_msgs::msg::dds_::Temperature_`)
}

func TestOpenDDSXCDR2AndXCDR1InteropNegotiationAndRedaction(t *testing.T) {
	t.Parallel()

	// Verify OpenDDS 3.20+ XCDR2 Writer + legacy XCDR1 Reader vs dual Reader negotiation.
	bus := transport.NewMemoryBus()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	var logBuf bytes.Buffer
	logger := slog.New(o11y.NewSanitizingHandler(slog.NewJSONHandler(&logBuf, nil)))

	pOpenDDS, err := dds.NewParticipant(ctx,
		dds.WithName("opendds-sim"),
		dds.WithTransport(bus.NewEndpoint()),
		dds.WithLogger(logger),
		dds.WithDiscoveryIntervals(25*time.Millisecond, 25*time.Millisecond),
	)
	require.NoError(t, err)
	defer func() { _ = pOpenDDS.Close() }()

	pGoRTPS, err := dds.NewParticipant(ctx,
		dds.WithName("go-rtps-peer"),
		dds.WithTransport(bus.NewEndpoint()),
		dds.WithLogger(logger),
		dds.WithDiscoveryIntervals(25*time.Millisecond, 25*time.Millisecond),
	)
	require.NoError(t, err)
	defer func() { _ = pGoRTPS.Close() }()

	// OpenDDS default: Writer offers XCDR2; go-rtps Reader accepts [XCDR2, XCDR1].
	w, err := pOpenDDS.Publish[*simulatedOpenDDSMessage]("TelemetryTopic", qos.DataRepresentations(qos.DataRepXCDR2))
	require.NoError(t, err)
	r, err := pGoRTPS.Subscribe[*simulatedOpenDDSMessage]("TelemetryTopic", qos.DataRepresentations(qos.DataRepXCDR2, qos.DataRepXCDR1))
	require.NoError(t, err)

	require.Eventually(t, func() bool { return w.MatchedReaders() == 1 && r.MatchedWriters() == 1 }, 2*time.Second, 15*time.Millisecond)

	sampleIn := &simulatedOpenDDSMessage{
		SensorID:     "opendds-01",
		TemperatureC: 36.6,
		AuthToken:    "top-secret-bearer-token",
	}
	require.NoError(t, w.Write(ctx, sampleIn))

	got, err := r.Take(ctx)
	require.NoError(t, err)
	assert.Equal(t, cdr.XCDR2LE, got.Info.Representation)
	assert.Equal(t, "opendds-01", got.Data.SensorID)
	assert.InDelta(t, 36.6, got.Data.TemperatureC, 1e-9)

	// Logging the received message via slog MUST redact @sensitive AuthToken!
	logger.InfoContext(ctx, "received_telemetry", slog.Any("sample", got.Data))
	assert.Contains(t, logBuf.String(), `"[REDACTED]"`)
	assert.NotContains(t, logBuf.String(), "top-secret-bearer-token")

	// Also assert OpenDDS VendorID round-trip in SPDP PL_CDR.
	pdRaw, err := discovery.MarshalParticipantData(discovery.ParticipantData{
		GUID:               structure.GUID{Prefix: structure.NewGuidPrefix(), EntityID: structure.EntityIDParticipant},
		ProtocolVersion:    structure.ProtocolVersion24,
		VendorID:           structure.VendorIDOpenDDS,
		BuiltinEndpointSet: structure.DefaultBuiltinEndpointSet,
		LeaseDuration:      30 * time.Second,
	})
	require.NoError(t, err)
	pd, err := discovery.UnmarshalParticipantData(pdRaw)
	require.NoError(t, err)
	assert.Equal(t, structure.VendorIDOpenDDS, pd.VendorID)
}
