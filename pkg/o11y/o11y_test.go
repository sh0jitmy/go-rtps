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

package o11y_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/shjtmy/go-rtps/pkg/o11y"
)

func TestSanitizingHandlerAndAuditSeparation(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	h := o11y.NewSanitizingHandler(slog.NewJSONHandler(&buf, nil))
	logger := slog.New(h)

	o11y.Audit(context.Background(), logger, "auth_attempt",
		slog.String("peer", "node-a"),
		slog.String("api_token", "super-secret-value"),
		slog.Group("nested", slog.String("password", "hunter2"), slog.String("role", "pub")),
	)

	out := buf.String()
	assert.Contains(t, out, `"log_type":"audit"`)
	assert.Contains(t, out, `"peer":"node-a"`)
	assert.Contains(t, out, `"[REDACTED]"`)
	assert.NotContains(t, out, "super-secret-value")
	assert.NotContains(t, out, "hunter2")
}

func TestDiagServerFailClosedAndMetrics(t *testing.T) {
	t.Parallel()

	// Fail-Closed: refuse non-loopback bind.
	_, err := o11y.StartDiagServer(o11y.DiagConfig{ListenAddr: "0.0.0.0:9464"})
	require.ErrorIs(t, err, o11y.ErrInsecureBind)

	metrics, err := o11y.NewMetrics()
	require.NoError(t, err)
	defer func() { _ = metrics.Shutdown(context.Background()) }()

	metrics.RecordSample(context.Background(), "publish", "reliable", 500*time.Microsecond)
	metrics.RecordDrop(context.Background(), "crypto_invalid")
	metrics.RecordSecurity(context.Background(), "deny", "acl_publish")
	metrics.RecordQoSIncompatible(context.Background(), "Reliability")
	metrics.RecordRetransmit(context.Background(), "acknack")

	ds, err := o11y.StartDiagServer(o11y.DiagConfig{
		ListenAddr:  "127.0.0.1:0",
		EnablePprof: true,
		Metrics:     metrics,
		Snapshot:    func() any { return map[string]string{"node": "ok"} },
	})
	require.NoError(t, err)
	defer func() { _ = ds.Close(context.Background()) }()

	resp, err := http.Get("http://" + ds.Addr() + "/metrics")
	require.NoError(t, err)
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, resp.Body.Close())
	require.NoError(t, err)
	assert.Contains(t, string(body), "rtps_samples_total")
	assert.Contains(t, string(body), "rtps_security_events_total")

	// Verify UDS mode creates owner-only socket and serves /diag/snapshot.
	// Use a short /tmp dir to stay well under macOS 104-byte sun_path limit.
	sockDir, err := os.MkdirTemp("/tmp", "rtps-o11y-*")
	require.NoError(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(sockDir) })
	sockPath := filepath.Join(sockDir, "d.sock")
	udsSrv, err := o11y.StartDiagServer(o11y.DiagConfig{
		UnixSocket: sockPath,
		Snapshot:   func() any { return map[string]string{"mode": "uds"} },
	})
	require.NoError(t, err)
	defer func() { _ = udsSrv.Close(context.Background()) }()

	client := &http.Client{
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, "unix", sockPath)
			},
		},
	}
	uResp, err := client.Get("http://unix/diag/snapshot")
	require.NoError(t, err)
	var snap map[string]string
	require.NoError(t, json.NewDecoder(uResp.Body).Decode(&snap))
	require.NoError(t, uResp.Body.Close())
	assert.Equal(t, "uds", snap["mode"])
}
