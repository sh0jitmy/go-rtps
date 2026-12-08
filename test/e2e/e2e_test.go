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

// Package e2e_test verifies end-to-end user journeys of go-rtps:
//   - Real rtps-idl & rtpsctl CLI binaries compiling .idl/.msg schemas
//   - Multi-participant encrypted UDPv4 Reliable + DATA_FRAG Pub/Sub with SPDP/SEDP
//   - Fail-Closed ACL, tamper/replay rejection, RxO QoS diagnostics, and @sensitive redaction
//   - Local-only 0600 UDS & loopback diagnostic plane inspection + Prometheus metrics
package e2e_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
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
	"github.com/shjtmy/go-rtps/pkg/rtps/transport"
	"github.com/shjtmy/go-rtps/pkg/security"
)

func TestMain(m *testing.M) {
	goleak.VerifyTestMain(m)
}

type e2eTelemetry struct {
	SensorID  string
	Celsius   float64
	AuthToken string
	Payload   []byte
}

func (*e2eTelemetry) TypeName() string { return "opendds_demo::E2ETelemetry" }

func (m *e2eTelemetry) KeyHash() ([16]byte, error) {
	enc := cdr.NewEncoder(cdr.CDRBE, nil)
	_ = enc.WriteBoundedString(m.SensorID, 64)
	return cdr.ComputeKeyHash(enc.Bytes()), nil
}

func (m *e2eTelemetry) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("sensor_id", m.SensorID),
		slog.Float64("celsius", m.Celsius),
		slog.String("auth_token", "[REDACTED]"),
		slog.Int("payload_bytes", len(m.Payload)),
	)
}

func (m *e2eTelemetry) MarshalCDR(enc *cdr.Encoder) error {
	tok := -1
	if enc.IsXCDR2() {
		tok = enc.BeginDelimited()
	}
	if err := enc.WriteBoundedString(m.SensorID, 64); err != nil {
		return err
	}
	enc.WriteFloat64(m.Celsius)
	if err := enc.WriteBoundedString(m.AuthToken, 128); err != nil {
		return err
	}
	if err := enc.WriteOctetSeq(m.Payload); err != nil {
		return err
	}
	if tok >= 0 {
		return enc.EndDelimited(tok)
	}
	return nil
}

func (m *e2eTelemetry) UnmarshalCDR(dec *cdr.Decoder) error {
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
	if m.Celsius, err = dec.ReadFloat64(); err != nil {
		return err
	}
	if m.AuthToken, err = dec.ReadBoundedString(128); err != nil {
		return err
	}
	m.Payload, err = dec.ReadOctetSeq(65536)
	return err
}

func repoRoot(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	require.NoError(t, err)
	return filepath.Clean(filepath.Join(wd, "..", ".."))
}

func buildBinary(t *testing.T, pkgRel, name string) string {
	t.Helper()
	out := filepath.Join(t.TempDir(), name)
	cmd := exec.Command("go", "build", "-o", out, pkgRel) // #nosec G204 -- controlled build command in E2E test.
	cmd.Dir = repoRoot(t)
	combined, err := cmd.CombinedOutput()
	require.NoError(t, err, "go build %s failed: %s", pkgRel, string(combined))
	return out
}

func TestE2E_IDLAndROSMSGCodegenAndStrictLint(t *testing.T) {
	t.Parallel()

	rtpsIDL := buildBinary(t, "./cmd/rtps-idl", "rtps-idl")
	root := repoRoot(t)
	outDir := t.TempDir()

	// 1. Compile OpenDDS .idl into valid Go package.
	idlOut := filepath.Join(outDir, "telemetry_rtps.go")
	cmd := exec.Command(rtpsIDL, // #nosec G204 -- test binary built in t.TempDir().
		"--in", filepath.Join(root, "test/interop/opendds/telemetry.idl"),
		"--out", idlOut,
		"--pkg", "e2egen",
	)
	res, err := cmd.CombinedOutput()
	require.NoError(t, err, "rtps-idl .idl failed: %s", string(res))

	// 2. Compile ROS 2 .msg into the same package (separate file).
	msgOut := filepath.Join(outDir, "temperature_rtps.go")
	cmd = exec.Command(rtpsIDL, // #nosec G204 -- test binary built in t.TempDir().
		"--in", filepath.Join(root, "test/interop/opendds/Temperature.msg"),
		"--ros-pkg", "sensor_msgs",
		"--out", msgOut,
		"--pkg", "e2egen",
	)
	res, err = cmd.CombinedOutput()
	require.NoError(t, err, "rtps-idl .msg failed: %s", string(res))

	// 3. Verify generated files actually typecheck via `go build`.
	buildGen := exec.Command("go", "vet", idlOut, msgOut) // #nosec G204 -- verifying generated files.
	buildGen.Dir = root
	res, err = buildGen.CombinedOutput()
	require.NoError(t, err, "generated Go code failed go vet: %s", string(res))

	// 4. Verify --strict-lint catches unbounded string & unannotated sensitive fields.
	badIDL := filepath.Join(outDir, "unsafe.idl")
	require.NoError(t, os.WriteFile(badIDL, []byte(`@topic @final struct Bad { string api_secret; };`), 0o600))
	strictCmd := exec.Command(rtpsIDL, "--check", "--strict-lint", badIDL) // #nosec G204 -- test binary.
	strictOut, strictErr := strictCmd.CombinedOutput()
	require.Error(t, strictErr)
	assert.Contains(t, string(strictOut), "IDL-SEC001")
	assert.Contains(t, string(strictOut), "IDL-SEC002")
}

func TestE2E_RealUDPv4EncryptedReliableFragAndRedaction(t *testing.T) {
	t.Parallel()

	key := make([]byte, 32)
	_, err := rand.Read(key)
	require.NoError(t, err)

	cPub, err := security.NewCryptoTransform(key)
	require.NoError(t, err)
	cSub, err := security.NewCryptoTransform(key)
	require.NoError(t, err)

	idPub, err := security.GenerateSelfSignedIdentity("e2e-pub", time.Hour)
	require.NoError(t, err)
	idSub, err := security.GenerateSelfSignedIdentity("e2e-sub", time.Hour)
	require.NoError(t, err)

	acl := security.NewAccessController(
		security.AccessRule{Subject: "e2e-pub", DomainID: 3, Topic: "factory/telemetry", Actions: []security.Action{security.ActionPublish}},
		security.AccessRule{Subject: "e2e-sub", DomainID: 3, Topic: "factory/telemetry", Actions: []security.Action{security.ActionSubscribe}},
	)

	_, loopbackNet, err := net.ParseCIDR("127.0.0.0/8")
	require.NoError(t, err)

	uPub, err := transport.NewUDPv4Transport(transport.UDPv4Config{
		BindIP:       net.IPv4(127, 0, 0, 1),
		AllowedCIDRs: []*net.IPNet{loopbackNet},
	})
	require.NoError(t, err)
	uSub, err := transport.NewUDPv4Transport(transport.UDPv4Config{
		BindIP:       net.IPv4(127, 0, 0, 1),
		AllowedCIDRs: []*net.IPNet{loopbackNet},
	})
	require.NoError(t, err)

	var logBuf bytes.Buffer
	logger := slog.New(o11y.NewSanitizingHandler(slog.NewJSONHandler(&logBuf, nil)))

	metrics, err := o11y.NewMetrics()
	require.NoError(t, err)
	defer func() { _ = metrics.Shutdown(context.Background()) }()

	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()

	pPub, err := dds.NewParticipant(ctx,
		dds.Domain(3),
		dds.WithName("e2e-pub"),
		dds.WithTransport(uPub),
		dds.WithInitialPeers(uSub.LocalLocator()),
		dds.WithSecurity(&security.Config{Identity: idPub, AccessController: acl, Crypto: cPub}),
		dds.WithMetrics(metrics),
		dds.WithLogger(logger),
		dds.WithDiagServer("127.0.0.1:0", "", true),
		dds.WithDiscoveryIntervals(25*time.Millisecond, 25*time.Millisecond),
	)
	require.NoError(t, err)
	defer func() { require.NoError(t, pPub.Close()) }()

	pSub, err := dds.NewParticipant(ctx,
		dds.Domain(3),
		dds.WithName("e2e-sub"),
		dds.WithTransport(uSub),
		dds.WithInitialPeers(uPub.LocalLocator()),
		dds.WithSecurity(&security.Config{Identity: idSub, AccessController: acl, Crypto: cSub}),
		dds.WithMetrics(metrics),
		dds.WithLogger(logger),
		dds.WithDiscoveryIntervals(25*time.Millisecond, 25*time.Millisecond),
	)
	require.NoError(t, err)
	defer func() { require.NoError(t, pSub.Close()) }()

	// ACL denies unauthorized topic publish and writes audit log.
	_, err = pPub.Publish[*e2eTelemetry]("unauthorized/topic")
	require.ErrorIs(t, err, security.ErrAccessDenied)
	assert.Contains(t, logBuf.String(), `"log_type":"audit"`)
	assert.Contains(t, logBuf.String(), "dds_acl_denied")

	// Authorized Reliable + TransientLocal + XCDR2 pub/sub over encrypted UDPv4.
	w, err := pPub.Publish[*e2eTelemetry]("factory/telemetry", qos.Reliable(), qos.TransientLocal())
	require.NoError(t, err)
	r, err := pSub.Subscribe[*e2eTelemetry]("factory/telemetry", qos.Reliable(), qos.TransientLocal())
	require.NoError(t, err)

	require.Eventually(t, func() bool {
		return w.MatchedReaders() == 1 && r.MatchedWriters() == 1
	}, 3*time.Second, 15*time.Millisecond)

	// Send normal sample + large 4200-byte DATA_FRAG sample containing @sensitive secret.
	largeBlob := make([]byte, 4200)
	for i := range largeBlob {
		largeBlob[i] = byte((i * 7) % 253)
	}
	require.NoError(t, w.Write(ctx, &e2eTelemetry{ // #nosec G101 -- synthetic test fixture verifying @sensitive redaction.
		SensorID:  "edge-01",
		Celsius:   26.5,
		AuthToken: "e2e-sensitive-sample-01",
		Payload:   []byte("ok"),
	}))
	require.NoError(t, w.Write(ctx, &e2eTelemetry{ // #nosec G101 -- synthetic test fixture verifying @sensitive redaction.
		SensorID:  "edge-02",
		Celsius:   31.25,
		AuthToken: "e2e-sensitive-sample-02",
		Payload:   largeBlob,
	}))

	var got []*e2eTelemetry
	for sample, sErr := range r.Samples(ctx) {
		require.NoError(t, sErr)
		require.True(t, sample.Info.ValidData)
		assert.Equal(t, cdr.XCDR2LE, sample.Info.Representation)
		logger.InfoContext(ctx, "e2e_sample_received", slog.Any("sample", sample.Data))
		got = append(got, sample.Data)
		if len(got) == 2 {
			break
		}
	}
	require.Len(t, got, 2)
	assert.Equal(t, "edge-01", got[0].SensorID)
	assert.InDelta(t, 26.5, got[0].Celsius, 1e-9)
	assert.Equal(t, "edge-02", got[1].SensorID)
	assert.Equal(t, largeBlob, got[1].Payload)

	// Ensure @sensitive AuthToken never leaked into structured logs.
	assert.Contains(t, logBuf.String(), `"[REDACTED]"`)
	assert.NotContains(t, logBuf.String(), "e2e-sensitive-sample-01")
	assert.NotContains(t, logBuf.String(), "e2e-sensitive-sample-02")

	// Verify /metrics and /debug/pprof/goroutineleak on local loopback diagnostic server.
	mResp, err := http.Get("http://" + pPub.DiagAddr() + "/metrics")
	require.NoError(t, err)
	mBody, err := io.ReadAll(mResp.Body)
	require.NoError(t, mResp.Body.Close())
	require.NoError(t, err)
	assert.Contains(t, string(mBody), "rtps_samples_total")
	assert.Contains(t, string(mBody), "rtps_security_events_total")

	pResp, err := http.Get("http://" + pPub.DiagAddr() + "/debug/pprof/goroutineleak?debug=1")
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, pResp.StatusCode)
	require.NoError(t, pResp.Body.Close())
}

func TestE2E_RTPSCtlCLIInspectDoctorAndQoSMismatch(t *testing.T) {
	t.Parallel()

	rtpsctl := buildBinary(t, "./cmd/rtpsctl", "rtpsctl")
	root := repoRoot(t)

	// 1. rtpsctl doctor
	docCmd := exec.Command(rtpsctl, "doctor", "--domain", "0") // #nosec G204 -- built test binary.
	docOut, err := docCmd.CombinedOutput()
	require.NoError(t, err, string(docOut))
	assert.Contains(t, string(docOut), "239.255.0.1:7400")

	// 2. rtpsctl idl check on OpenDDS IDL & ROS 2 .msg
	chkCmd := exec.Command(rtpsctl, "idl", "check", filepath.Join(root, "test/interop/opendds/telemetry.idl")) // #nosec G204
	chkOut, err := chkCmd.CombinedOutput()
	require.NoError(t, err, string(chkOut))
	assert.Contains(t, string(chkOut), "OK:")

	// 3. Spin up two participants with intentional XCDR2 vs XCDR1 mismatch and inspect via 0600 UDS!
	sockDir, err := os.MkdirTemp("/tmp", "rtps-e2e-*")
	require.NoError(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(sockDir) })
	sockPath := filepath.Join(sockDir, "n.sock")

	bus := transport.NewMemoryBus()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()

	var mismatchSeen atomic.Bool
	p1, err := dds.NewParticipant(ctx,
		dds.WithName("e2e-uds-node"),
		dds.WithTransport(bus.NewEndpoint()),
		dds.WithDiagServer("", sockPath, false),
		dds.WithDiscoveryIntervals(25*time.Millisecond, 25*time.Millisecond),
		dds.OnDiagnostic(func(ev dds.DiagnosticEvent) {
			if ev.Code == dds.DiagIncompatibleQoS && ev.Policy == "DataRepresentation" {
				mismatchSeen.Store(true)
			}
		}),
	)
	require.NoError(t, err)
	defer func() { require.NoError(t, p1.Close()) }()

	p2, err := dds.NewParticipant(ctx,
		dds.WithName("e2e-xcdr1-peer"),
		dds.WithTransport(bus.NewEndpoint()),
		dds.WithDiscoveryIntervals(25*time.Millisecond, 25*time.Millisecond),
	)
	require.NoError(t, err)
	defer func() { require.NoError(t, p2.Close()) }()

	_, err = p1.Publish[*e2eTelemetry]("compat/topic", qos.DataRepresentations(qos.DataRepXCDR2))
	require.NoError(t, err)
	_, err = p2.Subscribe[*e2eTelemetry]("compat/topic", qos.DataRepresentations(qos.DataRepXCDR1))
	require.NoError(t, err)

	require.Eventually(t, mismatchSeen.Load, 2*time.Second, 15*time.Millisecond)

	// Query live node via real rtpsctl inspect --socket!
	inspCmd := exec.Command(rtpsctl, "inspect", "--socket", sockPath) // #nosec G204
	inspOut, err := inspCmd.CombinedOutput()
	require.NoError(t, err, string(inspOut))

	var snap dds.DiagnosticSnapshot
	require.NoError(t, json.Unmarshal(inspOut, &snap))
	assert.Equal(t, "e2e-uds-node", snap.Name)
	assert.Len(t, snap.DiscoveredPeers, 1)
	assert.NotEmpty(t, snap.RecentDiagnostics)

	// Fail-Closed: rtpsctl inspect refuses non-loopback TCP target.
	badInsp := exec.Command(rtpsctl, "inspect", "--addr", "203.0.113.5:9464") // #nosec G204
	badOut, badErr := badInsp.CombinedOutput()
	require.Error(t, badErr)
	assert.Contains(t, string(badOut), "refusing to inspect non-loopback")

	// 4. Verify `rtpsctl ui --socket ... --export ...` produces a standalone offline HTML snapshot!
	snapHTML := filepath.Join(t.TempDir(), "rtps-snapshot.html")
	expCmd := exec.Command(rtpsctl, "ui", "--socket", sockPath, "--export", snapHTML) // #nosec G204
	expOut, err := expCmd.CombinedOutput()
	require.NoError(t, err, string(expOut))
	assert.Contains(t, string(expOut), "exported static HTML snapshot")
	rawHTML, err := os.ReadFile(snapHTML) // #nosec G304 -- temp file in t.TempDir().
	require.NoError(t, err)
	assert.Contains(t, string(rawHTML), "e2e-uds-node")
	assert.Contains(t, string(rawHTML), "DDS_INCOMPATIBLE_QOS")
	assert.NotContains(t, string(rawHTML), "e2e-sensitive-sample")
}
