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

package monitor

import (
	"bytes"
	"context"
	"embed"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"
)

//go:embed static templates
var embeddedFS embed.FS

// Config configures the Read-Only Fail-Closed HTMX monitor server.
type Config struct {
	ListenAddr string // Must be loopback (default "127.0.0.1:8088")
	Title      string
	ModeLabel  string
	Sources    []Source
	Logger     *slog.Logger
}

// Server serves the Air-gapped Go + HTMX monitoring UI strictly on loopback.
type Server struct {
	cfg      Config
	tmpl     *template.Template
	cssText  string
	server   *http.Server
	listener net.Listener
	mu       sync.Mutex
}

// Start validates Fail-Closed loopback binding, parses embedded templates, and starts the HTMX server.
func Start(cfg Config) (*Server, error) {
	if cfg.ListenAddr == "" {
		cfg.ListenAddr = "127.0.0.1:8088"
	}
	if err := validateLoopbackAddr(cfg.ListenAddr); err != nil {
		return nil, err
	}
	if cfg.Title == "" {
		cfg.Title = "go-rtps"
	}
	if cfg.ModeLabel == "" {
		cfg.ModeLabel = fmt.Sprintf("%d target(s)", len(cfg.Sources))
	}

	tmpl, cssText, err := loadTemplates()
	if err != nil {
		return nil, err
	}

	ln, err := net.Listen("tcp", cfg.ListenAddr)
	if err != nil {
		return nil, fmt.Errorf("monitor: listen %s: %w", cfg.ListenAddr, err)
	}

	s := &Server{
		cfg:      cfg,
		tmpl:     tmpl,
		cssText:  cssText,
		listener: ln,
	}

	mux := http.NewServeMux()
	staticSub, err := fs.Sub(embeddedFS, "static")
	if err != nil {
		_ = ln.Close()
		return nil, err
	}
	mux.Handle("/static/", http.StripPrefix("/static/", http.FileServer(http.FS(staticSub))))
	mux.HandleFunc("/", s.handleDashboard)
	mux.HandleFunc("/healthz", s.handleHealthz)
	mux.HandleFunc("/ui/partials/kpi", s.handleKPI)
	mux.HandleFunc("/ui/partials/topology", s.handleTopology)
	mux.HandleFunc("/ui/partials/diagnostics", s.handleDiagnostics)
	mux.HandleFunc("/ui/partials/security", s.handleSecurity)
	mux.HandleFunc("/ui/export/snapshot.html", s.handleExportSnapshot)

	s.server = &http.Server{
		Handler:           securityMiddleware(mux),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       5 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       30 * time.Second,
	}

	go func() {
		if serveErr := s.server.Serve(ln); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) && cfg.Logger != nil {
			cfg.Logger.Error("monitor server error", slog.String("err", serveErr.Error()))
		}
	}()

	return s, nil
}

// Addr returns the bound loopback address (e.g. "127.0.0.1:8088").
func (s *Server) Addr() string {
	return s.listener.Addr().String()
}

// Close gracefully shuts down the monitor server.
func (s *Server) Close(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.server.Shutdown(ctx)
}

// ExportStaticSite renders a self-contained single-file offline HTML snapshot (SSG) to outPath.
func ExportStaticSite(outPath, title string, state AggregatedState) error {
	tmpl, cssText, err := loadTemplates()
	if err != nil {
		return err
	}
	if title == "" {
		title = "go-rtps"
	}
	var buf bytes.Buffer
	data := struct {
		Title       string
		GeneratedAt string
		InlineCSS   template.CSS
		State       AggregatedState
	}{
		Title:       title,
		GeneratedAt: time.Now().UTC().Format(time.RFC3339),
		InlineCSS:   template.CSS(cssText), // #nosec G203 -- static CSS embedded at compile time.
		State:       state,
	}
	if err := tmpl.ExecuteTemplate(&buf, "export.html", data); err != nil {
		return fmt.Errorf("monitor: render export html: %w", err)
	}
	clean := filepath.Clean(outPath)
	if err := os.MkdirAll(filepath.Dir(clean), 0o750); err != nil { // #nosec G703 -- CLI/caller-provided export path.
		return err
	}
	return os.WriteFile(clean, buf.Bytes(), 0o600) // #nosec G703 -- CLI/caller-provided export path.
}

func loadTemplates() (*template.Template, string, error) {
	tmpl, err := template.ParseFS(embeddedFS, "templates/*.html", "templates/partials/*.html")
	if err != nil {
		return nil, "", fmt.Errorf("monitor: parse templates: %w", err)
	}
	cssBytes, err := embeddedFS.ReadFile("static/css/monitor.css")
	if err != nil {
		return nil, "", fmt.Errorf("monitor: read embedded css: %w", err)
	}
	return tmpl, string(cssBytes), nil
}

func securityMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; object-src 'none'; frame-ancestors 'none'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Cache-Control", "no-store")

		// Strictly Read-Only: disallow any state-mutating HTTP method.
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "monitor is strictly read-only", http.StatusMethodNotAllowed)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) handleHealthz(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"status":"ok"}`))
}

func (s *Server) handleDashboard(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	s.renderHTML(w, "dashboard.html", struct {
		Title     string
		ModeLabel string
	}{
		Title:     s.cfg.Title,
		ModeLabel: s.cfg.ModeLabel,
	})
}

func (s *Server) handleKPI(w http.ResponseWriter, r *http.Request) {
	state := Collect(r.Context(), s.cfg.Sources, s.cfg.Logger)
	s.renderHTML(w, "kpi.html", state)
}

func (s *Server) handleTopology(w http.ResponseWriter, r *http.Request) {
	state := Collect(r.Context(), s.cfg.Sources, s.cfg.Logger)
	s.renderHTML(w, "topology.html", state)
}

func (s *Server) handleSecurity(w http.ResponseWriter, r *http.Request) {
	state := Collect(r.Context(), s.cfg.Sources, s.cfg.Logger)
	s.renderHTML(w, "security.html", state)
}

func (s *Server) handleDiagnostics(w http.ResponseWriter, r *http.Request) {
	state := Collect(r.Context(), s.cfg.Sources, s.cfg.Logger)
	code := r.URL.Query().Get("code")
	q := r.URL.Query().Get("q")
	state.Diagnostics = FilterDiagnostics(state.Diagnostics, code, q)
	s.renderHTML(w, "diagnostics.html", state)
}

func (s *Server) handleExportSnapshot(w http.ResponseWriter, r *http.Request) {
	state := Collect(r.Context(), s.cfg.Sources, s.cfg.Logger)
	w.Header().Set("Content-Disposition", `attachment; filename="rtps-monitor-snapshot.html"`)
	s.renderHTML(w, "export.html", struct {
		Title       string
		GeneratedAt string
		InlineCSS   template.CSS
		State       AggregatedState
	}{
		Title:       s.cfg.Title,
		GeneratedAt: time.Now().UTC().Format(time.RFC3339),
		InlineCSS:   template.CSS(s.cssText), // #nosec G203 -- compile-time embedded CSS.
		State:       state,
	})
}

func (s *Server) renderHTML(w http.ResponseWriter, name string, data any) {
	var buf bytes.Buffer
	if err := s.tmpl.ExecuteTemplate(&buf, name, data); err != nil {
		if s.cfg.Logger != nil {
			s.cfg.Logger.Error("monitor template render failed", slog.String("template", name), slog.String("err", err.Error()))
		}
		http.Error(w, "temporary rendering error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(buf.Bytes())
}
