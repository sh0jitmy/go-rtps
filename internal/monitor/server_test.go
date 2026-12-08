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

package monitor_test

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/goleak"

	"github.com/shjtmy/go-rtps/internal/monitor"
	"github.com/shjtmy/go-rtps/pkg/cdr"
	"github.com/shjtmy/go-rtps/pkg/dds"
	"github.com/shjtmy/go-rtps/pkg/dds/qos"
	"github.com/shjtmy/go-rtps/pkg/rtps/transport"
)

func TestMain(m *testing.M) {
	goleak.VerifyTestMain(m)
}

type sampleTopic struct {
	ID string
}

func (*sampleTopic) TypeName() string                  { return "demo::Sample" }
func (s *sampleTopic) MarshalCDR(e *cdr.Encoder) error { return e.WriteString(s.ID) }
func (s *sampleTopic) UnmarshalCDR(d *cdr.Decoder) error {
	var err error
	s.ID, err = d.ReadString()
	return err
}

func TestMonitorFailClosedAndReadOnlyEnforcement(t *testing.T) {
	t.Parallel()

	// Refuse non-loopback bind (Fail-Closed).
	_, err := monitor.Start(monitor.Config{ListenAddr: "0.0.0.0:8088"})
	require.ErrorIs(t, err, monitor.ErrInsecureBind)

	// Refuse non-loopback remote target.
	_, err = monitor.NewRemoteDiagSource("192.0.2.10:9464", "")
	require.ErrorIs(t, err, monitor.ErrInsecureBind)

	srv, err := monitor.Start(monitor.Config{ListenAddr: "127.0.0.1:0"})
	require.NoError(t, err)
	defer func() { require.NoError(t, srv.Close(context.Background())) }()

	// POST must be rejected (405 Method Not Allowed) + strict CSP header present.
	resp, err := http.Post("http://"+srv.Addr()+"/", "text/plain", nil)
	require.NoError(t, err)
	assert.Equal(t, http.StatusMethodNotAllowed, resp.StatusCode)
	assert.Contains(t, resp.Header.Get("Content-Security-Policy"), "default-src 'self'")
	assert.Equal(t, "DENY", resp.Header.Get("X-Frame-Options"))
	require.NoError(t, resp.Body.Close())

	// Embedded htmx.min.js served locally (Air-gapped).
	jsResp, err := http.Get("http://" + srv.Addr() + "/static/js/htmx.min.js")
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, jsResp.StatusCode)
	jsBody, err := io.ReadAll(jsResp.Body)
	require.NoError(t, jsResp.Body.Close())
	require.NoError(t, err)
	assert.Greater(t, len(jsBody), 10000)
}

func TestMonitorHTMXPartialsFilteringErrorMaskingAndSSG(t *testing.T) {
	t.Parallel()

	bus := transport.NewMemoryBus()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	p1, err := dds.NewParticipant(ctx,
		dds.WithName("monitor-pub"),
		dds.WithTransport(bus.NewEndpoint()),
		dds.WithDiagServer("127.0.0.1:0", "", false),
		dds.WithDiscoveryIntervals(25*time.Millisecond, 25*time.Millisecond),
	)
	require.NoError(t, err)
	defer func() { require.NoError(t, p1.Close()) }()

	p2, err := dds.NewParticipant(ctx,
		dds.WithName("monitor-sub"),
		dds.WithTransport(bus.NewEndpoint()),
		dds.WithDiscoveryIntervals(25*time.Millisecond, 25*time.Millisecond),
	)
	require.NoError(t, err)
	defer func() { require.NoError(t, p2.Close()) }()

	// Trigger a QoS mismatch (XCDR2 vs XCDR1) so it appears in diagnostics!
	_, err = p1.Publish[*sampleTopic]("sensors/temp", qos.DataRepresentations(qos.DataRepXCDR2))
	require.NoError(t, err)
	_, err = p2.Subscribe[*sampleTopic]("sensors/temp", qos.DataRepresentations(qos.DataRepXCDR1))
	require.NoError(t, err)

	require.Eventually(t, func() bool {
		return p1.Snapshot().Metrics.QoSMismatches >= 1
	}, 2*time.Second, 20*time.Millisecond)

	liveSrc, err := monitor.NewRemoteDiagSource(p1.DiagAddr(), "")
	require.NoError(t, err)
	deadSrc, err := monitor.NewRemoteDiagSource("127.0.0.1:1", "")
	require.NoError(t, err)

	srv, err := monitor.Start(monitor.Config{
		ListenAddr: "127.0.0.1:0",
		Title:      "Test RTPS Monitor",
		Sources:    []monitor.Source{liveSrc, deadSrc},
	})
	require.NoError(t, err)
	defer func() { require.NoError(t, srv.Close(context.Background())) }()

	base := "http://" + srv.Addr()

	// 1. Dashboard HTML references local HTMX and partials.
	dash := mustGetBody(t, base+"/")
	assert.Contains(t, dash, "/static/js/htmx.min.js")
	assert.Contains(t, dash, "/ui/partials/kpi")

	// 2. KPI partial shows 1 / 2 healthy targets and QoS mismatch count.
	kpi := mustGetBody(t, base+"/ui/partials/kpi")
	assert.Contains(t, kpi, "1 / 2")

	// 3. Topology partial shows discovered peer and Writer endpoint.
	topo := mustGetBody(t, base+"/ui/partials/topology")
	assert.Contains(t, topo, "sensors/temp")
	assert.Contains(t, topo, "go-rtps")

	// 4. Security partial masks internal dial error for deadSrc.
	sec := mustGetBody(t, base+"/ui/partials/security")
	assert.Contains(t, sec, "UNREACHABLE")
	assert.Contains(t, sec, "Target temporarily unreachable")
	assert.NotContains(t, sec, "connection refused")

	// 5. Diagnostics partial supports filtering by code and query.
	diag := mustGetBody(t, base+"/ui/partials/diagnostics?code=DDS_INCOMPATIBLE_QOS&q=sensors/temp")
	assert.Contains(t, diag, "DDS_INCOMPATIBLE_QOS")
	assert.Contains(t, diag, "Hint:")

	// 6. Online export endpoint returns standalone HTML.
	exp := mustGetBody(t, base+"/ui/export/snapshot.html")
	assert.Contains(t, exp, "Offline Snapshot")
	assert.Contains(t, exp, "sensors/temp")

	// 7. SSG ExportStaticSite writes a standalone file cleanly.
	outFile := filepath.Join(t.TempDir(), "snapshot.html")
	state := monitor.Collect(ctx, []monitor.Source{liveSrc}, nil)
	require.NoError(t, monitor.ExportStaticSite(outFile, "SSG Test", state))
	raw, err := os.ReadFile(outFile) // #nosec G304 -- reading temp file created in test.
	require.NoError(t, err)
	assert.Contains(t, string(raw), "SSG Test")
	assert.Contains(t, string(raw), "DDS_INCOMPATIBLE_QOS")
}

func mustGetBody(t *testing.T, url string) string {
	t.Helper()
	resp, err := http.Get(url) // #nosec G107 -- local loopback test server.
	require.NoError(t, err)
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, resp.Body.Close())
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	return string(body)
}
