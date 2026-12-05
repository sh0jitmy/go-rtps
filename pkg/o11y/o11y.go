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

// Package o11y provides Secure-by-Default × High-Observability primitives for go-rtps:
//   - slog sanitizing handler with mandatory log_type="audit" separation
//   - low-cardinality OpenTelemetry / Prometheus metrics with p95/p99 latency histograms
//   - Fail-Closed local-only diagnostic server (127.0.0.1 or 0600 Unix Domain Socket)
package o11y

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/pprof"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go.opentelemetry.io/otel/attribute"
	otelprom "go.opentelemetry.io/otel/exporters/prometheus"
	"go.opentelemetry.io/otel/metric"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/trace"
)

// ErrInsecureBind is returned when a diagnostic or metrics endpoint attempts to bind outside loopback/UDS.
var ErrInsecureBind = errors.New("o11y: diagnostic endpoints must bind to 127.0.0.1/::1 or a Unix socket (fail-closed)")

var sensitiveAttrKeys = []string{
	"password", "passwd", "secret", "token", "apikey", "api_key",
	"authorization", "private_key", "credential", "shared_key",
}

// SanitizingHandler wraps an slog.Handler to automatically redact sensitive keys
// and inject OpenTelemetry trace_id/span_id from context.
type SanitizingHandler struct {
	next slog.Handler
}

// NewSanitizingHandler wraps next with automatic secret masking and OTel trace correlation.
func NewSanitizingHandler(next slog.Handler) *SanitizingHandler {
	return &SanitizingHandler{next: next}
}

func (h *SanitizingHandler) Enabled(ctx context.Context, lvl slog.Level) bool {
	return h.next.Enabled(ctx, lvl)
}

func (h *SanitizingHandler) Handle(ctx context.Context, r slog.Record) error {
	clean := slog.NewRecord(r.Time, r.Level, r.Message, r.PC)
	if sc := trace.SpanContextFromContext(ctx); sc.IsValid() {
		clean.AddAttrs(
			slog.String("trace_id", sc.TraceID().String()),
			slog.String("span_id", sc.SpanID().String()),
		)
	}
	r.Attrs(func(a slog.Attr) bool {
		clean.AddAttrs(sanitizeAttr(a))
		return true
	})
	return h.next.Handle(ctx, clean)
}

func (h *SanitizingHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	sanitized := make([]slog.Attr, len(attrs))
	for i, a := range attrs {
		sanitized[i] = sanitizeAttr(a)
	}
	return &SanitizingHandler{next: h.next.WithAttrs(sanitized)}
}

func (h *SanitizingHandler) WithGroup(name string) slog.Handler {
	return &SanitizingHandler{next: h.next.WithGroup(name)}
}

func sanitizeAttr(a slog.Attr) slog.Attr {
	lower := strings.ToLower(a.Key)
	for _, k := range sensitiveAttrKeys {
		if strings.Contains(lower, k) {
			return slog.String(a.Key, "[REDACTED]")
		}
	}
	if a.Value.Kind() == slog.KindGroup {
		grp := a.Value.Group()
		out := make([]slog.Attr, len(grp))
		for i, ga := range grp {
			out[i] = sanitizeAttr(ga)
		}
		return slog.Attr{Key: a.Key, Value: slog.GroupValue(out...)}
	}
	return a
}

// Audit logs a security or governance event with log_type="audit" separated from normal application logs.
func Audit(ctx context.Context, logger *slog.Logger, event string, attrs ...any) {
	if logger == nil {
		logger = slog.Default()
	}
	all := make([]any, 0, len(attrs)+2)
	all = append(all, slog.String("log_type", "audit"))
	all = append(all, attrs...)
	logger.InfoContext(ctx, event, all...)
}

// Metrics holds low-cardinality OTel instruments for RTPS/DDS operations.
// All labels are strictly bounded (no unbounded GUID or instance keys).
type Metrics struct {
	provider *sdkmetric.MeterProvider
	registry *prometheus.Registry

	// RTPS サンプル送受信カウンタ
	// PromQL: sum(rate(rtps_samples_total[5m])) by (direction, reliability)
	SamplesTotal metric.Int64Counter

	// RTPS サンプル処理遅延ヒストグラム（秒）
	// PromQL: histogram_quantile(0.99, sum(rate(rtps_sample_latency_seconds_bucket[5m])) by (le, direction))
	SampleLatency metric.Float64Histogram

	// RTPS 再送カウンタ（Reliable Heartbeat/AckNack/NackFrag）
	// PromQL: sum(rate(rtps_retransmits_total[5m])) by (kind)
	RetransmitsTotal metric.Int64Counter

	// パケット破棄・セキュリティ拒否カウンタ
	// PromQL: sum(rate(rtps_packets_dropped_total[5m])) by (reason)
	PacketsDroppedTotal metric.Int64Counter

	// セキュリティ監査イベントカウンタ
	// PromQL: sum(rate(rtps_security_events_total[5m])) by (outcome, reason)
	SecurityEventsTotal metric.Int64Counter

	// QoS 非互換イベントカウンタ
	// PromQL: sum(rate(rtps_qos_incompatible_total[5m])) by (policy)
	QoSIncompatibleTotal metric.Int64Counter
}

// NewMetrics initializes an isolated OTel MeterProvider backed by a Prometheus registry.
func NewMetrics() (*Metrics, error) {
	reg := prometheus.NewRegistry()
	exp, err := otelprom.New(otelprom.WithRegisterer(reg))
	if err != nil {
		return nil, fmt.Errorf("o11y: create prometheus exporter: %w", err)
	}
	mp := sdkmetric.NewMeterProvider(sdkmetric.WithReader(exp))
	meter := mp.Meter("github.com/shjtmy/go-rtps")

	m := &Metrics{provider: mp, registry: reg}
	if m.SamplesTotal, err = meter.Int64Counter("rtps_samples_total",
		metric.WithDescription("Total DDS/RTPS samples published or received")); err != nil {
		return nil, err
	}
	if m.SampleLatency, err = meter.Float64Histogram("rtps_sample_latency_seconds",
		metric.WithDescription("End-to-end RTPS sample latency in seconds"),
		metric.WithExplicitBucketBoundaries(0.0001, 0.0005, 0.001, 0.005, 0.01, 0.05, 0.1, 0.5, 1.0)); err != nil {
		return nil, err
	}
	if m.RetransmitsTotal, err = meter.Int64Counter("rtps_retransmits_total",
		metric.WithDescription("Total RTPS reliable retransmissions")); err != nil {
		return nil, err
	}
	if m.PacketsDroppedTotal, err = meter.Int64Counter("rtps_packets_dropped_total",
		metric.WithDescription("Total dropped RTPS packets by reason")); err != nil {
		return nil, err
	}
	if m.SecurityEventsTotal, err = meter.Int64Counter("rtps_security_events_total",
		metric.WithDescription("Total DDS-Security authentication, ACL, and crypto outcomes")); err != nil {
		return nil, err
	}
	if m.QoSIncompatibleTotal, err = meter.Int64Counter("rtps_qos_incompatible_total",
		metric.WithDescription("Total SEDP QoS incompatibility events by policy")); err != nil {
		return nil, err
	}
	return m, nil
}

// RecordSample records a published or received sample with low-cardinality attributes.
func (m *Metrics) RecordSample(ctx context.Context, direction, reliability string, latency time.Duration) {
	if m == nil {
		return
	}
	attrs := metric.WithAttributes(
		attribute.String("direction", direction),
		attribute.String("reliability", reliability),
	)
	m.SamplesTotal.Add(ctx, 1, attrs)
	if latency >= 0 {
		m.SampleLatency.Record(ctx, latency.Seconds(), metric.WithAttributes(attribute.String("direction", direction)))
	}
}

// RecordDrop records a dropped packet with a bounded reason label.
func (m *Metrics) RecordDrop(ctx context.Context, reason string) {
	if m == nil {
		return
	}
	m.PacketsDroppedTotal.Add(ctx, 1, metric.WithAttributes(attribute.String("reason", reason)))
}

// RecordSecurity records a security decision outcome (allow/deny/error) and bounded reason.
func (m *Metrics) RecordSecurity(ctx context.Context, outcome, reason string) {
	if m == nil {
		return
	}
	m.SecurityEventsTotal.Add(ctx, 1, metric.WithAttributes(
		attribute.String("outcome", outcome),
		attribute.String("reason", reason),
	))
}

// RecordQoSIncompatible records a QoS mismatch by policy name.
func (m *Metrics) RecordQoSIncompatible(ctx context.Context, policy string) {
	if m == nil {
		return
	}
	m.QoSIncompatibleTotal.Add(ctx, 1, metric.WithAttributes(attribute.String("policy", policy)))
}

// RecordRetransmit records a reliable retransmission event.
func (m *Metrics) RecordRetransmit(ctx context.Context, kind string) {
	if m == nil {
		return
	}
	m.RetransmitsTotal.Add(ctx, 1, metric.WithAttributes(attribute.String("kind", kind)))
}

// PrometheusHandler returns an http.Handler serving /metrics from the isolated registry.
func (m *Metrics) PrometheusHandler() http.Handler {
	return promhttp.HandlerFor(m.registry, promhttp.HandlerOpts{})
}

// Shutdown flushes and closes the MeterProvider.
func (m *Metrics) Shutdown(ctx context.Context) error {
	if m == nil || m.provider == nil {
		return nil
	}
	return m.provider.Shutdown(ctx)
}

// SnapshotProvider supplies safe, redacted runtime diagnostic state for the local diagnostic plane.
type SnapshotProvider func() any

// DiagServer exposes /healthz, /metrics, /diag/snapshot, and /debug/pprof strictly on loopback or 0600 UDS.
type DiagServer struct {
	mu       sync.Mutex
	server   *http.Server
	listener net.Listener
	udsPath  string
}

// DiagConfig configures the Fail-Closed local diagnostic server.
type DiagConfig struct {
	ListenAddr  string // Must be loopback (e.g. "127.0.0.1:0" or "[::1]:9464")
	UnixSocket  string // Optional UDS path (created with 0600 permissions)
	EnablePprof bool
	Metrics     *Metrics
	Snapshot    SnapshotProvider
	Logger      *slog.Logger
}

// StartDiagServer validates Fail-Closed local binding and launches the diagnostic HTTP server.
func StartDiagServer(cfg DiagConfig) (*DiagServer, error) {
	if cfg.ListenAddr == "" && cfg.UnixSocket == "" {
		return nil, fmt.Errorf("%w: neither ListenAddr nor UnixSocket provided", ErrInsecureBind)
	}

	var (
		ln      net.Listener
		udsPath string
		err     error
	)

	if cfg.UnixSocket != "" {
		udsPath = filepath.Clean(cfg.UnixSocket)
		_ = os.Remove(udsPath)
		if mkErr := os.MkdirAll(filepath.Dir(udsPath), 0o700); mkErr != nil {
			return nil, fmt.Errorf("o11y: create socket dir: %w", mkErr)
		}
		ln, err = net.Listen("unix", udsPath)
		if err != nil {
			return nil, fmt.Errorf("o11y: listen unix %s: %w", udsPath, err)
		}
		// Enforce owner-only permissions (0600).
		if chErr := os.Chmod(udsPath, 0o600); chErr != nil {
			_ = ln.Close()
			return nil, fmt.Errorf("o11y: chmod unix socket: %w", chErr)
		}
	} else {
		if valErr := validateLoopbackAddr(cfg.ListenAddr); valErr != nil {
			return nil, valErr
		}
		ln, err = net.Listen("tcp", cfg.ListenAddr)
		if err != nil {
			return nil, fmt.Errorf("o11y: listen tcp %s: %w", cfg.ListenAddr, err)
		}
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})
	if cfg.Metrics != nil {
		mux.Handle("/metrics", cfg.Metrics.PrometheusHandler())
	}
	if cfg.Snapshot != nil {
		mux.HandleFunc("/diag/snapshot", func(w http.ResponseWriter, r *http.Request) {
			Audit(r.Context(), cfg.Logger, "diagnostic_snapshot_accessed", slog.String("remote", r.RemoteAddr))
			w.Header().Set("Content-Type", "application/json")
			if err := json.NewEncoder(w).Encode(cfg.Snapshot()); err != nil {
				http.Error(w, `{"error":"internal diagnostic error"}`, http.StatusInternalServerError)
			}
		})
	}
	if cfg.EnablePprof {
		mux.HandleFunc("/debug/pprof/", pprof.Index)
		mux.HandleFunc("/debug/pprof/cmdline", pprof.Cmdline)
		mux.HandleFunc("/debug/pprof/profile", pprof.Profile)
		mux.HandleFunc("/debug/pprof/symbol", pprof.Symbol)
		mux.HandleFunc("/debug/pprof/trace", pprof.Trace)
		mux.Handle("/debug/pprof/goroutineleak", pprof.Handler("goroutineleak"))
	}

	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       5 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       30 * time.Second,
	}

	ds := &DiagServer{
		server:   srv,
		listener: ln,
		udsPath:  udsPath,
	}

	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) && cfg.Logger != nil {
			cfg.Logger.Error("diagnostic server error", slog.String("err", err.Error()))
		}
	}()

	return ds, nil
}

// Addr returns the bound network address or socket path.
func (d *DiagServer) Addr() string {
	return d.listener.Addr().String()
}

// Close gracefully shuts down the diagnostic server and cleans up any UDS file.
func (d *DiagServer) Close(ctx context.Context) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	err := d.server.Shutdown(ctx)
	if d.udsPath != "" {
		_ = os.Remove(d.udsPath)
	}
	return err
}

func validateLoopbackAddr(addr string) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("%w: invalid address %q", ErrInsecureBind, addr)
	}
	if host == "localhost" {
		return nil
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return fmt.Errorf("%w: host %q is not loopback", ErrInsecureBind, host)
	}
	return nil
}
