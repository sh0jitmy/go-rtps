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

// Package monitor implements a Read-Only, Air-gapped Go + HTMX monitoring UI
// for go-rtps and OpenDDS networks over Fail-Closed loopback/UDS planes.
package monitor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/shjtmy/go-rtps/pkg/dds"
	"github.com/shjtmy/go-rtps/pkg/rtps/structure"
	"github.com/shjtmy/go-rtps/pkg/rtps/transport"
)

// MaxDiagnosticEvents bounds the number of diagnostic events rendered to prevent memory exhaustion.
const MaxDiagnosticEvents = 500

// ErrInsecureBind is returned when a monitor server or target uses a non-loopback TCP address.
var ErrInsecureBind = errors.New("monitor: refusing non-loopback TCP address (fail-closed)")

// Source supplies a redacted DiagnosticSnapshot from a single monitored RTPS node or observer.
type Source interface {
	Label() string
	Snapshot(ctx context.Context) (dds.DiagnosticSnapshot, error)
}

// RemoteDiagSource polls a running go-rtps node's Fail-Closed local diagnostic server (UDS or loopback TCP).
type RemoteDiagSource struct {
	label  string
	url    string
	client *http.Client
}

// NewRemoteDiagSource validates loopback or UDS targeting and returns a RemoteDiagSource.
func NewRemoteDiagSource(addr, unixSocket string) (*RemoteDiagSource, error) {
	if addr == "" && unixSocket == "" {
		return nil, fmt.Errorf("%w: empty target", ErrInsecureBind)
	}
	client := &http.Client{Timeout: 2 * time.Second}
	if unixSocket != "" {
		clean := filepath.Clean(unixSocket)
		client.Transport = &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, "unix", clean)
			},
		}
		return &RemoteDiagSource{
			label:  "uds:" + filepath.Base(clean),
			url:    "http://unix/diag/snapshot",
			client: client,
		}, nil
	}
	if err := validateLoopbackAddr(addr); err != nil {
		return nil, err
	}
	return &RemoteDiagSource{
		label:  addr,
		url:    "http://" + addr + "/diag/snapshot",
		client: client,
	}, nil
}

func (r *RemoteDiagSource) Label() string { return r.label }

func (r *RemoteDiagSource) Snapshot(ctx context.Context) (dds.DiagnosticSnapshot, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.url, nil) // #nosec G704 -- r.url is validated as loopback TCP or local UDS only.
	if err != nil {
		return dds.DiagnosticSnapshot{}, err
	}
	resp, err := r.client.Do(req) // #nosec G107,G704 -- target validated as loopback TCP or local UDS only.
	if err != nil {
		return dds.DiagnosticSnapshot{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return dds.DiagnosticSnapshot{}, fmt.Errorf("diagnostic endpoint returned status %d", resp.StatusCode)
	}
	var snap dds.DiagnosticSnapshot
	if err := json.NewDecoder(resp.Body).Decode(&snap); err != nil {
		return dds.DiagnosticSnapshot{}, err
	}
	return snap, nil
}

// ParticipantSource wraps an in-process *dds.DomainParticipant (used for passive OpenDDS discovery or tests).
type ParticipantSource struct {
	label string
	dp    *dds.DomainParticipant
}

// NewParticipantSource creates a Source backed by an existing DomainParticipant.
func NewParticipantSource(label string, dp *dds.DomainParticipant) *ParticipantSource {
	return &ParticipantSource{label: label, dp: dp}
}

func (p *ParticipantSource) Label() string { return p.label }

func (p *ParticipantSource) Snapshot(_ context.Context) (dds.DiagnosticSnapshot, error) {
	return p.dp.Snapshot(), nil
}

// StartPassiveObserver launches a read-only passive DomainParticipant that discovers OpenDDS/RTPS peers via SPDP/SEDP.
func StartPassiveObserver(ctx context.Context, domainID uint32, peers []structure.Locator) (*ParticipantSource, func() error, error) {
	pp := structure.DefaultPortParams()
	dp, err := dds.NewParticipant(ctx,
		dds.Domain(domainID),
		dds.WithName(fmt.Sprintf("rtps-monitor-d%d", domainID)),
		dds.WithUDPv4(transport.UDPv4Config{
			BindIP:        net.IPv4(127, 0, 0, 1),
			MulticastPort: int(pp.MetatrafficMulticastPort(domainID)),
		}),
		dds.WithInitialPeers(peers...),
	)
	if err != nil {
		return nil, nil, err
	}
	src := NewParticipantSource(fmt.Sprintf("passive:domain-%d", domainID), dp)
	return src, dp.Close, nil
}

// TargetView summarizes health and security status for one monitored target.
type TargetView struct {
	Label           string
	LocalLocator    string
	DomainID        uint32
	Healthy         bool
	SecurityEnabled bool
	MaskedError     string
}

// PeerView renders a discovered remote participant with human-readable vendor name.
type PeerView struct {
	GUID       string
	VendorName string
	Subject    string
	LastSeen   string
}

// EndpointView renders a Writer or Reader attached to a monitored node.
type EndpointView struct {
	NodeName     string
	Role         string
	Topic        string
	TypeName     string
	Reliability  string
	MatchedCount int
}

// DiagnosticView renders a single diagnostic/error event with severity styling.
type DiagnosticView struct {
	Time        time.Time
	TimeStr     string
	NodeName    string
	Code        string
	Topic       string
	PeerGUID    string
	Explanation string
	Remediation string
	BadgeClass  string
}

// AggregatedState is the complete read-only view model rendered by HTMX partials and SSG export.
type AggregatedState struct {
	TotalTargets   int
	HealthyTargets int
	PeerCount      int
	Metrics        dds.MetricsSummary
	Targets        []TargetView
	Peers          []PeerView
	Endpoints      []EndpointView
	Diagnostics    []DiagnosticView
}

// Collect aggregates snapshots from all configured sources, masking internal transport errors for UI safety.
func Collect(ctx context.Context, sources []Source, logger *slog.Logger) AggregatedState {
	state := AggregatedState{
		TotalTargets: len(sources),
	}
	seenPeers := make(map[string]bool)

	for _, src := range sources {
		snap, err := src.Snapshot(ctx)
		if err != nil {
			if logger != nil {
				logger.WarnContext(ctx, "monitor_target_poll_failed",
					slog.String("target", src.Label()),
					slog.String("err", err.Error()),
				)
			}
			state.Targets = append(state.Targets, TargetView{
				Label:       src.Label(),
				Healthy:     false,
				MaskedError: "Target temporarily unreachable. Check node status or local socket.",
			})
			continue
		}

		state.HealthyTargets++
		nodeName := snap.Name
		if nodeName == "" {
			nodeName = src.Label()
		}
		state.Targets = append(state.Targets, TargetView{
			Label:           nodeName,
			LocalLocator:    snap.LocalLocator,
			DomainID:        snap.DomainID,
			Healthy:         true,
			SecurityEnabled: snap.SecurityEnabled,
		})

		state.Metrics.SamplesPublished += snap.Metrics.SamplesPublished
		state.Metrics.SamplesReceived += snap.Metrics.SamplesReceived
		state.Metrics.Retransmits += snap.Metrics.Retransmits
		state.Metrics.PacketsDropped += snap.Metrics.PacketsDropped
		state.Metrics.SecurityDenies += snap.Metrics.SecurityDenies
		state.Metrics.QoSMismatches += snap.Metrics.QoSMismatches

		for _, p := range snap.DiscoveredPeers {
			if seenPeers[p.GUID] {
				continue
			}
			seenPeers[p.GUID] = true
			state.Peers = append(state.Peers, PeerView{
				GUID:       p.GUID,
				VendorName: vendorDisplayName(p.Vendor),
				Subject:    p.Subject,
				LastSeen:   p.LastSeen,
			})
		}

		for _, w := range snap.LocalWriters {
			state.Endpoints = append(state.Endpoints, EndpointView{
				NodeName:     nodeName,
				Role:         "Writer",
				Topic:        w.Topic,
				TypeName:     w.TypeName,
				Reliability:  w.Reliability,
				MatchedCount: w.MatchedCount,
			})
		}
		for _, r := range snap.LocalReaders {
			state.Endpoints = append(state.Endpoints, EndpointView{
				NodeName:     nodeName,
				Role:         "Reader",
				Topic:        r.Topic,
				TypeName:     r.TypeName,
				Reliability:  r.Reliability,
				MatchedCount: r.MatchedCount,
			})
		}

		for _, d := range snap.RecentDiagnostics {
			state.Diagnostics = append(state.Diagnostics, DiagnosticView{
				Time:        d.Time,
				TimeStr:     d.Time.UTC().Format("15:04:05.000"),
				NodeName:    nodeName,
				Code:        string(d.Code),
				Topic:       d.Topic,
				PeerGUID:    d.PeerGUID,
				Explanation: d.Explanation,
				Remediation: d.Remediation,
				BadgeClass:  diagnosticBadgeClass(d.Code),
			})
		}
	}

	state.PeerCount = len(state.Peers)
	sort.Slice(state.Diagnostics, func(i, j int) bool {
		return state.Diagnostics[i].Time.After(state.Diagnostics[j].Time)
	})
	if len(state.Diagnostics) > MaxDiagnosticEvents {
		state.Diagnostics = state.Diagnostics[:MaxDiagnosticEvents]
	}
	return state
}

// FilterDiagnostics filters diagnostic events by code and free-text query (topic/peer/explanation).
func FilterDiagnostics(events []DiagnosticView, code, query string) []DiagnosticView {
	code = strings.TrimSpace(code)
	query = strings.ToLower(strings.TrimSpace(query))
	if code == "" && query == "" {
		return events
	}
	out := make([]DiagnosticView, 0, len(events))
	for _, ev := range events {
		if code != "" && ev.Code != code {
			continue
		}
		if query != "" {
			haystack := strings.ToLower(ev.NodeName + " " + ev.Topic + " " + ev.PeerGUID + " " + ev.Explanation + " " + ev.Remediation + " " + ev.Code)
			if !strings.Contains(haystack, query) {
				continue
			}
		}
		out = append(out, ev)
	}
	return out
}

func vendorDisplayName(hexCode string) string {
	switch strings.ToLower(hexCode) {
	case "01.03":
		return "OpenDDS"
	case "01.7f":
		return "go-rtps"
	case "01.0f":
		return "Fast DDS"
	case "01.10":
		return "Cyclone DDS"
	case "01.01":
		return "RTI Connext"
	default:
		if hexCode == "" {
			return "Unknown"
		}
		return "Vendor(" + hexCode + ")"
	}
}

func diagnosticBadgeClass(code dds.DiagnosticCode) string {
	switch code {
	case dds.DiagAccessDenied, dds.DiagCryptoInvalid, dds.DiagReplayDetected:
		return "badge-err"
	case dds.DiagIncompatibleQoS, dds.DiagMalformedPacket:
		return "badge-warn"
	case dds.DiagEndpointMatched, dds.DiagPeerDiscovered:
		return "badge-ok"
	default:
		return "badge-info"
	}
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
