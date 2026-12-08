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

// Package dds provides a high-level, Go 1.27 Generic-Methods-powered DDS API
// built on OMG DDSI-RTPS 2.3/2.4 with OpenDDS interoperability, DDS-Security,
// and Secure-by-Default × High-Observability diagnostics.
package dds

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"log/slog"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"go.opentelemetry.io/otel/trace"

	"github.com/shjtmy/go-rtps/pkg/cdr"
	"github.com/shjtmy/go-rtps/pkg/dds/qos"
	"github.com/shjtmy/go-rtps/pkg/o11y"
	"github.com/shjtmy/go-rtps/pkg/rtps/behavior"
	"github.com/shjtmy/go-rtps/pkg/rtps/discovery"
	"github.com/shjtmy/go-rtps/pkg/rtps/messages"
	"github.com/shjtmy/go-rtps/pkg/rtps/structure"
	"github.com/shjtmy/go-rtps/pkg/rtps/transport"
	"github.com/shjtmy/go-rtps/pkg/security"
)

// ErrParticipantClosed is returned when operations are attempted on a closed DomainParticipant.
var ErrParticipantClosed = errors.New("dds: participant is closed")

// DiagnosticCode classifies runtime security, discovery, and QoS diagnostic events.
type DiagnosticCode string

const (
	DiagIncompatibleQoS DiagnosticCode = "DDS_INCOMPATIBLE_QOS"
	DiagAccessDenied    DiagnosticCode = "DDS_SECURITY_ACCESS_DENIED"
	DiagCryptoInvalid   DiagnosticCode = "DDS_SECURITY_CRYPTO_INVALID"
	DiagReplayDetected  DiagnosticCode = "DDS_SECURITY_REPLAY_DETECTED"
	DiagMalformedPacket DiagnosticCode = "DDS_WIRE_MALFORMED_PACKET"
	DiagPeerDiscovered  DiagnosticCode = "DDS_PEER_DISCOVERED"
	DiagEndpointMatched DiagnosticCode = "DDS_ENDPOINT_MATCHED"
)

// DiagnosticEvent delivers structured, human-explainable observability for secure DDS operations.
type DiagnosticEvent struct {
	Time        time.Time
	Code        DiagnosticCode
	Topic       string
	PeerGUID    string
	Policy      string
	Explanation string
	Remediation string
}

// Explain returns a concise human-readable diagnostic message.
func (e DiagnosticEvent) Explain() string {
	return fmt.Sprintf("[%s] %s", e.Code, e.Explanation)
}

// ParticipantOption configures a DomainParticipant.
type ParticipantOption func(*participantConfig)

type participantConfig struct {
	domainID          uint32
	name              string
	transport         transport.Transport
	udpConfig         *transport.UDPv4Config
	initialPeers      []structure.Locator
	security          *security.Config
	metrics           *o11y.Metrics
	logger            *slog.Logger
	diagAddr          string
	diagSocket        string
	enablePprof       bool
	propagateTrace    bool
	spdpInterval      time.Duration
	heartbeatInterval time.Duration
	onDiagnostic      func(DiagnosticEvent)
}

// Domain sets the DDS DomainID (default 0).
func Domain(id uint32) ParticipantOption {
	return func(c *participantConfig) { c.domainID = id }
}

// WithName sets a human-readable participant name for diagnostics.
func WithName(name string) ParticipantOption {
	return func(c *participantConfig) { c.name = name }
}

// WithTransport injects a custom Transport (such as transport.MemoryTransport for deterministic tests).
func WithTransport(tr transport.Transport) ParticipantOption {
	return func(c *participantConfig) { c.transport = tr }
}

// WithUDPv4 configures the UDPv4 transport binding, multicast, and CIDR allowlist.
func WithUDPv4(cfg transport.UDPv4Config) ParticipantOption {
	return func(c *participantConfig) { c.udpConfig = &cfg }
}

// WithInitialPeers adds unicast SPDP peer locators (OpenDDS SpdpSendAddrs equivalent).
func WithInitialPeers(locs ...structure.Locator) ParticipantOption {
	return func(c *participantConfig) { c.initialPeers = append(c.initialPeers, locs...) }
}

// WithSecurity enables DDS-Security authentication, ACL, and AES-256-GCM wire encryption.
func WithSecurity(cfg *security.Config) ParticipantOption {
	return func(c *participantConfig) { c.security = cfg }
}

// WithMetrics attaches an OTel/Prometheus Metrics collector.
func WithMetrics(m *o11y.Metrics) ParticipantOption {
	return func(c *participantConfig) { c.metrics = m }
}

// WithLogger sets the structured slog.Logger (automatically wrapped with SanitizingHandler).
func WithLogger(l *slog.Logger) ParticipantOption {
	return func(c *participantConfig) { c.logger = l }
}

// WithDiagServer enables the Fail-Closed local diagnostic server on loopback TCP or 0600 UDS.
func WithDiagServer(listenAddr, unixSocket string, enablePprof bool) ParticipantOption {
	return func(c *participantConfig) {
		c.diagAddr = listenAddr
		c.diagSocket = unixSocket
		c.enablePprof = enablePprof
	}
}

// WithTracePropagation enables opt-in W3C traceparent propagation over RTPS InlineQoS.
func WithTracePropagation(enabled bool) ParticipantOption {
	return func(c *participantConfig) { c.propagateTrace = enabled }
}

// WithDiscoveryIntervals tunes SPDP announcement and Reliable Heartbeat intervals.
func WithDiscoveryIntervals(spdp, heartbeat time.Duration) ParticipantOption {
	return func(c *participantConfig) {
		if spdp > 0 {
			c.spdpInterval = spdp
		}
		if heartbeat > 0 {
			c.heartbeatInterval = heartbeat
		}
	}
}

// OnDiagnostic registers a callback invoked on security, discovery, and QoS diagnostic events.
func OnDiagnostic(fn func(DiagnosticEvent)) ParticipantOption {
	return func(c *participantConfig) { c.onDiagnostic = fn }
}

type localWriterEntry struct {
	endpoint discovery.EndpointData
	writer   *behavior.Writer
	rep      atomic.Uint32 // Negotiated cdr.RepresentationID
}

type localReaderEntry struct {
	endpoint discovery.EndpointData
	reader   *behavior.Reader
}

// MetricsSummary holds safe, low-cardinality runtime counters exposed on /diag/snapshot.
type MetricsSummary struct {
	SamplesPublished uint64 `json:"samples_published"`
	SamplesReceived  uint64 `json:"samples_received"`
	Retransmits      uint64 `json:"retransmits"`
	PacketsDropped   uint64 `json:"packets_dropped"`
	SecurityDenies   uint64 `json:"security_denies"`
	QoSMismatches    uint64 `json:"qos_mismatches"`
}

// DiagnosticSnapshot is served by the Fail-Closed local diagnostic plane (/diag/snapshot).
// It intentionally excludes user payload data to prevent accidental sensitive data leakage.
type DiagnosticSnapshot struct {
	Name              string            `json:"name"`
	DomainID          uint32            `json:"domain_id"`
	GUID              string            `json:"guid"`
	LocalLocator      string            `json:"local_locator"`
	SecurityEnabled   bool              `json:"security_enabled"`
	Metrics           MetricsSummary    `json:"metrics"`
	DiscoveredPeers   []PeerSummary     `json:"discovered_peers"`
	LocalWriters      []EndpointSummary `json:"local_writers"`
	LocalReaders      []EndpointSummary `json:"local_readers"`
	RecentDiagnostics []DiagnosticEvent `json:"recent_diagnostics"`
}

// PeerSummary describes a discovered remote DomainParticipant.
type PeerSummary struct {
	GUID     string `json:"guid"`
	Vendor   string `json:"vendor"`
	Subject  string `json:"subject,omitempty"`
	LastSeen string `json:"last_seen"`
}

// EndpointSummary describes a local DataWriter or DataReader.
type EndpointSummary struct {
	GUID         string `json:"guid"`
	Topic        string `json:"topic"`
	TypeName     string `json:"type_name"`
	Reliability  string `json:"reliability"`
	MatchedCount int    `json:"matched_count"`
}

// DomainParticipant is the root DDS entity owning discovery, transport, security, and observability.
type DomainParticipant struct {
	cfg        participantConfig
	guid       structure.GUID
	subject    string
	transport  transport.Transport
	metrics    *o11y.Metrics
	logger     *slog.Logger
	diagServer *o11y.DiagServer

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	entityCounter atomic.Uint32
	closed        atomic.Bool

	// Lock-free diagnostic summary counters
	samplesPublished atomic.Uint64
	samplesReceived  atomic.Uint64
	retransmits      atomic.Uint64
	packetsDropped   atomic.Uint64
	securityDenies   atomic.Uint64
	qosMismatches    atomic.Uint64

	// Builtin SPDP & SEDP endpoints
	spdpWriter    *behavior.Writer
	spdpReader    *behavior.Reader
	sedpPubWriter *behavior.Writer
	sedpPubReader *behavior.Reader
	sedpSubWriter *behavior.Writer
	sedpSubReader *behavior.Reader

	mu            sync.RWMutex
	peers         map[structure.GuidPrefix]discovery.ParticipantData
	remoteWriters map[structure.GUID]discovery.EndpointData
	remoteReaders map[structure.GUID]discovery.EndpointData
	localWriters  map[structure.EntityID]*localWriterEntry
	localReaders  map[structure.EntityID]*localReaderEntry
	recentDiags   []DiagnosticEvent
	defaultPub    *Publisher
	defaultSub    *Subscriber
	spdpMulticast structure.Locator
}

// NewParticipant creates and starts an RTPS DomainParticipant with SPDP/SEDP discovery.
func NewParticipant(parentCtx context.Context, opts ...ParticipantOption) (*DomainParticipant, error) {
	cfg := participantConfig{
		name:              "go-rtps-node",
		spdpInterval:      1 * time.Second,
		heartbeatInterval: 100 * time.Millisecond,
	}
	for _, opt := range opts {
		opt(&cfg)
	}

	rawLogger := cfg.logger
	if rawLogger == nil {
		rawLogger = slog.Default()
	}
	logger := slog.New(o11y.NewSanitizingHandler(rawLogger.Handler()))

	tr := cfg.transport
	if tr == nil {
		ucfg := transport.UDPv4Config{
			BindIP: net.IPv4(127, 0, 0, 1),
		}
		if cfg.udpConfig != nil {
			ucfg = *cfg.udpConfig
		}
		var err error
		tr, err = transport.NewUDPv4Transport(ucfg)
		if err != nil {
			return nil, fmt.Errorf("dds: init transport: %w", err)
		}
	}

	prefix := structure.NewGuidPrefix()
	subject := cfg.name
	if cfg.security != nil && cfg.security.Identity != nil && cfg.security.Identity.Cert != nil {
		subject = cfg.security.Identity.Cert.Subject.CommonName
	}

	ctx, cancel := context.WithCancel(parentCtx)
	pp := structure.DefaultPortParams()

	dp := &DomainParticipant{
		cfg:           cfg,
		guid:          structure.GUID{Prefix: prefix, EntityID: structure.EntityIDParticipant},
		subject:       subject,
		transport:     tr,
		metrics:       cfg.metrics,
		logger:        logger,
		ctx:           ctx,
		cancel:        cancel,
		peers:         make(map[structure.GuidPrefix]discovery.ParticipantData),
		remoteWriters: make(map[structure.GUID]discovery.EndpointData),
		remoteReaders: make(map[structure.GUID]discovery.EndpointData),
		localWriters:  make(map[structure.EntityID]*localWriterEntry),
		localReaders:  make(map[structure.EntityID]*localReaderEntry),
		spdpMulticast: structure.LocatorUDPv4(structure.DefaultSPDPGroup, pp.MetatrafficMulticastPort(cfg.domainID)),
	}
	dp.defaultPub = &Publisher{dp: dp}
	dp.defaultSub = &Subscriber{dp: dp}

	// Initialize builtin SPDP / SEDP writers & readers.
	dp.spdpWriter = behavior.NewWriter(structure.GUID{Prefix: prefix, EntityID: structure.EntityIDSPDPBuiltinParticipantWriter}, false, 4, dp.sendMessage)
	dp.spdpWriter.AddLocator(dp.spdpMulticast)
	for _, peer := range cfg.initialPeers {
		dp.spdpWriter.AddLocator(peer)
	}
	dp.spdpReader = behavior.NewReader(structure.GUID{Prefix: prefix, EntityID: structure.EntityIDSPDPBuiltinParticipantReader}, false, 64, dp.sendMessage, dp.onSPDP)

	dp.sedpPubWriter = behavior.NewWriter(structure.GUID{Prefix: prefix, EntityID: structure.EntityIDSEDPBuiltinPublicationsWriter}, true, 256, dp.sendMessage)
	dp.sedpPubReader = behavior.NewReader(structure.GUID{Prefix: prefix, EntityID: structure.EntityIDSEDPBuiltinPublicationsReader}, true, 256, dp.sendMessage, dp.onSEDPPublication)

	dp.sedpSubWriter = behavior.NewWriter(structure.GUID{Prefix: prefix, EntityID: structure.EntityIDSEDPBuiltinSubscriptionsWriter}, true, 256, dp.sendMessage)
	dp.sedpSubReader = behavior.NewReader(structure.GUID{Prefix: prefix, EntityID: structure.EntityIDSEDPBuiltinSubscriptionsReader}, true, 256, dp.sendMessage, dp.onSEDPSubscription)

	if err := tr.Start(ctx, dp.handleRawPacket); err != nil {
		cancel()
		_ = tr.Close()
		return nil, fmt.Errorf("dds: start transport: %w", err)
	}

	if cfg.diagAddr != "" || cfg.diagSocket != "" {
		ds, err := o11y.StartDiagServer(o11y.DiagConfig{
			ListenAddr:  cfg.diagAddr,
			UnixSocket:  cfg.diagSocket,
			EnablePprof: cfg.enablePprof,
			Metrics:     cfg.metrics,
			Snapshot:    func() any { return dp.Snapshot() },
			Logger:      logger,
		})
		if err != nil {
			cancel()
			_ = tr.Close()
			return nil, fmt.Errorf("dds: start diagnostic server: %w", err)
		}
		dp.diagServer = ds
	}

	// Announce immediately once, then run periodic SPDP + Heartbeat loops.
	dp.announceSPDP()

	dp.wg.Add(1)
	go dp.backgroundLoop()

	return dp, nil
}

// GUID returns the participant's RTPS GUID.
func (dp *DomainParticipant) GUID() structure.GUID { return dp.guid }

// DomainID returns the participant's DDS domain ID.
func (dp *DomainParticipant) DomainID() uint32 { return dp.cfg.domainID }

// LocalLocator returns the participant's bound unicast locator.
func (dp *DomainParticipant) LocalLocator() structure.Locator { return dp.transport.LocalLocator() }

// DiagAddr returns the local diagnostic server address (empty if disabled).
func (dp *DomainParticipant) DiagAddr() string {
	if dp.diagServer == nil {
		return ""
	}
	return dp.diagServer.Addr()
}

// CreatePublisher creates an explicit DDS Publisher (for Partition / QoS grouping).
func (dp *DomainParticipant) CreatePublisher(opts ...qos.Option) *Publisher {
	p := qos.DefaultWriterPolicy()
	for _, opt := range opts {
		opt(&p)
	}
	return &Publisher{dp: dp, basePolicy: p, hasBase: true}
}

// CreateSubscriber creates an explicit DDS Subscriber.
func (dp *DomainParticipant) CreateSubscriber(opts ...qos.Option) *Subscriber {
	p := qos.DefaultReaderPolicy()
	for _, opt := range opts {
		opt(&p)
	}
	return &Subscriber{dp: dp, basePolicy: p, hasBase: true}
}

// Topic is a Go 1.27 Generic Method creating a strongly-typed Topic descriptor on the participant.
func (dp *DomainParticipant) Topic[T cdr.TopicType](name string) (*Topic[T], error) {
	if dp.closed.Load() {
		return nil, ErrParticipantClosed
	}
	if name == "" {
		return nil, fmt.Errorf("dds: topic name must not be empty")
	}
	var zero T
	return &Topic[T]{
		dp:       dp,
		name:     name,
		typeName: topicTypeName(zero),
	}, nil
}

// Publish is a Go 1.27 Generic Method creating a typed DataWriter directly on the participant.
func (dp *DomainParticipant) Publish[T cdr.TopicType](topicName string, opts ...qos.Option) (*DataWriter[T], error) {
	topic, err := dp.Topic[T](topicName)
	if err != nil {
		return nil, err
	}
	return dp.defaultPub.CreateWriter[T](topic, opts...)
}

// Subscribe is a Go 1.27 Generic Method creating a typed DataReader directly on the participant.
func (dp *DomainParticipant) Subscribe[T cdr.TopicType](topicName string, opts ...qos.Option) (*DataReader[T], error) {
	topic, err := dp.Topic[T](topicName)
	if err != nil {
		return nil, err
	}
	return dp.defaultSub.CreateReader[T](topic, opts...)
}

// Close shuts down background loops, transport, and diagnostic server cleanly with zero goroutine leaks.
func (dp *DomainParticipant) Close() error {
	if !dp.closed.CompareAndSwap(false, true) {
		return nil
	}
	dp.cancel()
	var err error
	if dp.diagServer != nil {
		shutCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		err = dp.diagServer.Close(shutCtx)
		cancel()
	}
	if tErr := dp.transport.Close(); tErr != nil && err == nil {
		err = tErr
	}
	dp.wg.Wait()
	return err
}

// Snapshot returns a redacted diagnostic view of the participant's live state.
func (dp *DomainParticipant) Snapshot() DiagnosticSnapshot {
	dp.mu.RLock()
	defer dp.mu.RUnlock()

	snap := DiagnosticSnapshot{
		Name:            dp.cfg.name,
		DomainID:        dp.cfg.domainID,
		GUID:            dp.guid.String(),
		LocalLocator:    dp.transport.LocalLocator().String(),
		SecurityEnabled: dp.cfg.security != nil && (dp.cfg.security.Crypto != nil || dp.cfg.security.AccessController != nil),
		Metrics: MetricsSummary{
			SamplesPublished: dp.samplesPublished.Load(),
			SamplesReceived:  dp.samplesReceived.Load(),
			Retransmits:      dp.retransmits.Load(),
			PacketsDropped:   dp.packetsDropped.Load(),
			SecurityDenies:   dp.securityDenies.Load(),
			QoSMismatches:    dp.qosMismatches.Load(),
		},
	}
	for _, p := range dp.peers {
		snap.DiscoveredPeers = append(snap.DiscoveredPeers, PeerSummary{
			GUID:     p.GUID.String(),
			Vendor:   fmt.Sprintf("%02x.%02x", p.VendorID[0], p.VendorID[1]),
			Subject:  p.IdentitySubject,
			LastSeen: p.LastSeen.UTC().Format(time.RFC3339),
		})
	}
	for _, lw := range dp.localWriters {
		snap.LocalWriters = append(snap.LocalWriters, EndpointSummary{
			GUID:         lw.endpoint.GUID.String(),
			Topic:        lw.endpoint.TopicName,
			TypeName:     lw.endpoint.TypeName,
			Reliability:  reliabilityLabel(lw.endpoint.QoS.ReliabilityKind),
			MatchedCount: lw.writer.MatchedCount(),
		})
	}
	for _, lr := range dp.localReaders {
		snap.LocalReaders = append(snap.LocalReaders, EndpointSummary{
			GUID:         lr.endpoint.GUID.String(),
			Topic:        lr.endpoint.TopicName,
			TypeName:     lr.endpoint.TypeName,
			Reliability:  reliabilityLabel(lr.endpoint.QoS.ReliabilityKind),
			MatchedCount: lr.reader.MatchedCount(),
		})
	}
	snap.RecentDiagnostics = append([]DiagnosticEvent(nil), dp.recentDiags...)
	return snap
}

// Topic is a typed DDS topic handle.
type Topic[T cdr.TopicType] struct {
	dp       *DomainParticipant
	name     string
	typeName string
}

// Name returns the topic name.
func (t *Topic[T]) Name() string { return t.name }

// TypeName returns the canonical DDS/IDL/ROS type name.
func (t *Topic[T]) TypeName() string { return t.typeName }

// Publisher groups DataWriters with shared base QoS policies.
type Publisher struct {
	dp         *DomainParticipant
	basePolicy qos.Policy
	hasBase    bool
}

// CreateWriter is a Go 1.27 Generic Method creating a typed DataWriter under this Publisher.
func (p *Publisher) CreateWriter[T cdr.TopicType](topic *Topic[T], opts ...qos.Option) (*DataWriter[T], error) {
	if p.dp.closed.Load() {
		return nil, ErrParticipantClosed
	}
	if err := p.dp.authorize(topic.name, security.ActionPublish); err != nil {
		return nil, err
	}

	pol := qos.DefaultWriterPolicy()
	if p.hasBase {
		pol = p.basePolicy
	}
	for _, opt := range opts {
		opt(&pol)
	}

	ctr := p.dp.entityCounter.Add(1)
	eid := structure.NewUserEntityID(ctr, structure.EntityKindUserWriterWithKey)
	guid := structure.GUID{Prefix: p.dp.guid.Prefix, EntityID: eid}

	w := behavior.NewWriter(guid, pol.ReliabilityKind == structure.ReliabilityReliable, pol.Depth, p.dp.sendMessage)
	w.OnRetransmit = func(kind string) {
		p.dp.retransmits.Add(1)
		p.dp.metrics.RecordRetransmit(p.dp.ctx, kind)
	}

	ed := discovery.EndpointData{
		GUID:            guid,
		IsWriter:        true,
		TopicName:       topic.name,
		TypeName:        topic.typeName,
		UnicastLocators: []structure.Locator{p.dp.transport.LocalLocator()},
		QoS:             pol,
	}
	entry := &localWriterEntry{endpoint: ed, writer: w}
	defaultRep := cdr.XCDR2LE
	if len(pol.DataRepresentations) > 0 && pol.DataRepresentations[0] == qos.DataRepXCDR1 {
		defaultRep = cdr.CDRLE
	}
	entry.rep.Store(uint32(defaultRep))

	p.dp.mu.Lock()
	p.dp.localWriters[eid] = entry
	remoteReaders := make([]discovery.EndpointData, 0, len(p.dp.remoteReaders))
	for _, rr := range p.dp.remoteReaders {
		remoteReaders = append(remoteReaders, rr)
	}
	p.dp.mu.Unlock()

	for _, rr := range remoteReaders {
		p.dp.tryMatchWriterWithRemoteReader(entry, rr)
	}
	p.dp.announceSEDP(ed)

	return &DataWriter[T]{dp: p.dp, topic: topic, entry: entry}, nil
}

// Subscriber groups DataReaders with shared base QoS policies.
type Subscriber struct {
	dp         *DomainParticipant
	basePolicy qos.Policy
	hasBase    bool
}

// CreateReader is a Go 1.27 Generic Method creating a typed DataReader under this Subscriber.
func (s *Subscriber) CreateReader[T cdr.TopicType](topic *Topic[T], opts ...qos.Option) (*DataReader[T], error) {
	if s.dp.closed.Load() {
		return nil, ErrParticipantClosed
	}
	if err := s.dp.authorize(topic.name, security.ActionSubscribe); err != nil {
		return nil, err
	}

	pol := qos.DefaultReaderPolicy()
	if s.hasBase {
		pol = s.basePolicy
	}
	for _, opt := range opts {
		opt(&pol)
	}

	ctr := s.dp.entityCounter.Add(1)
	eid := structure.NewUserEntityID(ctr, structure.EntityKindUserReaderWithKey)
	guid := structure.GUID{Prefix: s.dp.guid.Prefix, EntityID: eid}

	bufSize := max(pol.Depth, 32)
	dr := &DataReader[T]{
		dp:      s.dp,
		topic:   topic,
		samples: make(chan Sample[T], bufSize),
	}

	r := behavior.NewReader(guid, pol.ReliabilityKind == structure.ReliabilityReliable, pol.Depth, s.dp.sendMessage, func(ch *structure.CacheChange) {
		dr.deliver(ch)
	})

	ed := discovery.EndpointData{
		GUID:            guid,
		IsWriter:        false,
		TopicName:       topic.name,
		TypeName:        topic.typeName,
		UnicastLocators: []structure.Locator{s.dp.transport.LocalLocator()},
		QoS:             pol,
	}
	entry := &localReaderEntry{endpoint: ed, reader: r}
	dr.entry = entry

	s.dp.mu.Lock()
	s.dp.localReaders[eid] = entry
	remoteWriters := make([]discovery.EndpointData, 0, len(s.dp.remoteWriters))
	for _, rw := range s.dp.remoteWriters {
		remoteWriters = append(remoteWriters, rw)
	}
	s.dp.mu.Unlock()

	for _, rw := range remoteWriters {
		s.dp.tryMatchReaderWithRemoteWriter(entry, rw)
	}
	s.dp.announceSEDP(ed)

	return dr, nil
}

// DataWriter publishes strongly-typed samples of type T over RTPS.
type DataWriter[T cdr.TopicType] struct {
	dp    *DomainParticipant
	topic *Topic[T]
	entry *localWriterEntry
}

// GUID returns the DataWriter's RTPS GUID.
func (w *DataWriter[T]) GUID() structure.GUID { return w.entry.endpoint.GUID }

// MatchedReaders returns the number of currently matched remote DataReaders.
func (w *DataWriter[T]) MatchedReaders() int { return w.entry.writer.MatchedCount() }

// Write serializes v using the negotiated XCDR1/XCDR2 representation and publishes it.
func (w *DataWriter[T]) Write(ctx context.Context, v T) error {
	return w.writeWithKind(ctx, structure.ChangeAlive, v)
}

// Dispose notifies matched readers that the keyed instance has been disposed.
func (w *DataWriter[T]) Dispose(ctx context.Context, v T) error {
	return w.writeWithKind(ctx, structure.ChangeNotAliveDisposed, v)
}

// Unregister notifies matched readers that this writer no longer updates the instance.
func (w *DataWriter[T]) Unregister(ctx context.Context, v T) error {
	return w.writeWithKind(ctx, structure.ChangeNotAliveUnregistered, v)
}

func (w *DataWriter[T]) writeWithKind(ctx context.Context, kind structure.ChangeKind, v T) error {
	if w.dp.closed.Load() {
		return ErrParticipantClosed
	}
	start := time.Now()
	rep := cdr.RepresentationID(w.entry.rep.Load()) // #nosec G115 -- RepresentationID is uint16.
	payload, err := cdr.EncodePayload(rep, v)
	if err != nil {
		return fmt.Errorf("dds: encode sample: %w", err)
	}

	var keyHash structure.InstanceHandle
	if keyed, ok := any(v).(cdr.KeyedType); ok {
		kh, err := keyed.KeyHash()
		if err != nil {
			return fmt.Errorf("dds: compute key hash: %w", err)
		}
		keyHash = kh
	}

	var tp string
	if w.dp.cfg.propagateTrace {
		if sc := trace.SpanContextFromContext(ctx); sc.IsValid() {
			tp = fmt.Sprintf("00-%s-%s-01", sc.TraceID().String(), sc.SpanID().String())
		}
	}

	if _, err := w.entry.writer.Write(ctx, kind, payload, keyHash, tp); err != nil {
		return err
	}
	w.dp.samplesPublished.Add(1)
	w.dp.metrics.RecordSample(ctx, "publish", reliabilityLabel(w.entry.endpoint.QoS.ReliabilityKind), time.Since(start))
	return nil
}

// SampleInfo carries RTPS metadata alongside each received data sample.
type SampleInfo struct {
	ValidData      bool
	ChangeKind     structure.ChangeKind
	WriterGUID     structure.GUID
	SequenceNumber structure.SequenceNumber
	InstanceHandle structure.InstanceHandle
	SourceTime     time.Time
	ReceivedTime   time.Time
	Representation cdr.RepresentationID
	TraceParent    string
}

// Sample pairs a decoded data payload of type T with its SampleInfo.
type Sample[T cdr.TopicType] struct {
	Data T
	Info SampleInfo
}

// DataReader subscribes to strongly-typed samples of type T over RTPS.
type DataReader[T cdr.TopicType] struct {
	dp      *DomainParticipant
	topic   *Topic[T]
	entry   *localReaderEntry
	samples chan Sample[T]
}

// GUID returns the DataReader's RTPS GUID.
func (r *DataReader[T]) GUID() structure.GUID { return r.entry.endpoint.GUID }

// MatchedWriters returns the number of currently matched remote DataWriters.
func (r *DataReader[T]) MatchedWriters() int { return r.entry.reader.MatchedCount() }

// Take blocks until the next sample arrives or ctx is cancelled.
func (r *DataReader[T]) Take(ctx context.Context) (Sample[T], error) {
	select {
	case <-ctx.Done():
		var zero Sample[T]
		return zero, ctx.Err()
	case <-r.dp.ctx.Done():
		var zero Sample[T]
		return zero, ErrParticipantClosed
	case s := <-r.samples:
		return s, nil
	}
}

// Samples yields incoming samples as a Go standard iter.Seq2 until ctx is cancelled or participant closes.
func (r *DataReader[T]) Samples(ctx context.Context) iter.Seq2[Sample[T], error] {
	return func(yield func(Sample[T], error) bool) {
		for {
			s, err := r.Take(ctx)
			if err != nil {
				if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, ErrParticipantClosed) {
					return
				}
				yield(s, err)
				return
			}
			if !yield(s, nil) {
				return
			}
		}
	}
}

func (r *DataReader[T]) deliver(ch *structure.CacheChange) {
	now := time.Now().UTC()
	var sample Sample[T]
	sample.Info = SampleInfo{
		ChangeKind:     ch.Kind,
		WriterGUID:     ch.WriterGUID,
		SequenceNumber: ch.SequenceNumber,
		InstanceHandle: ch.InstanceHandle,
		SourceTime:     ch.Timestamp.ToGoTime(),
		ReceivedTime:   now,
		TraceParent:    ch.TraceParent,
	}

	if len(ch.Payload) > 0 {
		v := newTopicInstance[T]()
		rep, err := cdr.DecodePayload(ch.Payload, v)
		if err != nil {
			r.dp.packetsDropped.Add(1)
			r.dp.metrics.RecordDrop(r.dp.ctx, "cdr_decode_error")
			r.dp.emitDiagnostic(DiagnosticEvent{
				Code:        DiagMalformedPacket,
				Topic:       r.topic.name,
				PeerGUID:    ch.WriterGUID.String(),
				Explanation: fmt.Sprintf("failed to decode CDR sample on %q: %v", r.topic.name, err),
				Remediation: "verify IDL/.msg schema compatibility and XCDR representation between peers",
			})
			return
		}
		sample.Data = v
		sample.Info.ValidData = ch.Kind == structure.ChangeAlive
		sample.Info.Representation = rep
	}

	latency := time.Duration(0)
	if !sample.Info.SourceTime.IsZero() && now.After(sample.Info.SourceTime) {
		latency = now.Sub(sample.Info.SourceTime)
	}
	r.dp.samplesReceived.Add(1)
	r.dp.metrics.RecordSample(r.dp.ctx, "subscribe", reliabilityLabel(r.entry.endpoint.QoS.ReliabilityKind), latency)

	select {
	case r.samples <- sample:
	default:
		// Drop oldest when reader channel is full (KeepLast backpressure).
		select {
		case <-r.samples:
		default:
		}
		select {
		case r.samples <- sample:
		default:
		}
	}
}

// --- Internal discovery, dispatch, security, and observability plumbing ---

func (dp *DomainParticipant) backgroundLoop() {
	defer dp.wg.Done()
	spdpTicker := time.NewTicker(dp.cfg.spdpInterval)
	hbTicker := time.NewTicker(dp.cfg.heartbeatInterval)
	defer spdpTicker.Stop()
	defer hbTicker.Stop()

	for {
		select {
		case <-dp.ctx.Done():
			return
		case <-spdpTicker.C:
			dp.announceSPDP()
		case <-hbTicker.C:
			dp.sendHeartbeats()
		}
	}
}

func (dp *DomainParticipant) sendHeartbeats() {
	_ = dp.sedpPubWriter.SendHeartbeat(dp.ctx)
	_ = dp.sedpSubWriter.SendHeartbeat(dp.ctx)

	dp.mu.RLock()
	writers := make([]*behavior.Writer, 0, len(dp.localWriters))
	for _, lw := range dp.localWriters {
		writers = append(writers, lw.writer)
	}
	dp.mu.RUnlock()

	for _, w := range writers {
		_ = w.SendHeartbeat(dp.ctx)
	}
}

func (dp *DomainParticipant) announceSPDP() {
	pd := discovery.ParticipantData{
		GUID:                       dp.guid,
		ProtocolVersion:            structure.ProtocolVersion24,
		VendorID:                   structure.VendorIDGoRTPS,
		BuiltinEndpointSet:         structure.DefaultBuiltinEndpointSet,
		LeaseDuration:              30 * time.Second,
		DefaultUnicastLocators:     []structure.Locator{dp.transport.LocalLocator()},
		MetatrafficUnicastLocators: []structure.Locator{dp.transport.LocalLocator()},
		IdentitySubject:            dp.subject,
	}
	payload, err := discovery.MarshalParticipantData(pd)
	if err != nil {
		return
	}
	var kh structure.InstanceHandle
	copy(kh[0:12], dp.guid.Prefix[:])
	copy(kh[12:16], dp.guid.EntityID[:])
	_, _ = dp.spdpWriter.Write(dp.ctx, structure.ChangeAlive, payload, kh, "")
}

func (dp *DomainParticipant) announceSEDP(ed discovery.EndpointData) {
	payload, err := discovery.MarshalEndpointData(ed)
	if err != nil {
		return
	}
	var kh structure.InstanceHandle
	copy(kh[0:12], ed.GUID.Prefix[:])
	copy(kh[12:16], ed.GUID.EntityID[:])
	if ed.IsWriter {
		_, _ = dp.sedpPubWriter.Write(dp.ctx, structure.ChangeAlive, payload, kh, "")
	} else {
		_, _ = dp.sedpSubWriter.Write(dp.ctx, structure.ChangeAlive, payload, kh, "")
	}
}

func (dp *DomainParticipant) sendMessage(ctx context.Context, msg *messages.Message, dest structure.Locator) error {
	raw, err := msg.Marshal()
	if err != nil {
		return err
	}
	if dp.cfg.security != nil && dp.cfg.security.Crypto != nil {
		raw, err = dp.cfg.security.Crypto.ProtectMessage(msg.Header, raw)
		if err != nil {
			return err
		}
	}
	return dp.transport.Send(ctx, raw, dest)
}

func (dp *DomainParticipant) handleRawPacket(raw []byte, from structure.Locator) {
	if dp.closed.Load() {
		return
	}
	wire := raw
	if dp.cfg.security != nil && dp.cfg.security.Crypto != nil {
		plain, err := dp.cfg.security.Crypto.UnprotectMessage(raw)
		if err != nil {
			reason := "crypto_invalid"
			code := DiagCryptoInvalid
			if errors.Is(err, security.ErrReplayDetected) {
				reason = "replay_detected"
				code = DiagReplayDetected
			}
			dp.securityDenies.Add(1)
			dp.packetsDropped.Add(1)
			dp.metrics.RecordSecurity(dp.ctx, "deny", reason)
			dp.metrics.RecordDrop(dp.ctx, reason)
			o11y.Audit(dp.ctx, dp.logger, "rtps_security_packet_rejected",
				slog.String("reason", reason),
				slog.String("from", from.String()),
			)
			dp.emitDiagnostic(DiagnosticEvent{
				Code:        code,
				Explanation: fmt.Sprintf("rejected RTPS packet from %s: %v", from.String(), err),
				Remediation: "verify shared AES-256-GCM session keys and monotonic replay state",
			})
			return
		}
		dp.metrics.RecordSecurity(dp.ctx, "allow", "crypto_ok")
		wire = plain
	}

	decoded, err := messages.UnmarshalMessage(wire)
	if err != nil {
		dp.packetsDropped.Add(1)
		dp.metrics.RecordDrop(dp.ctx, "malformed_packet")
		o11y.Audit(dp.ctx, dp.logger, "rtps_malformed_packet_dropped",
			slog.String("from", from.String()),
			slog.String("err", err.Error()),
		)
		return
	}
	if decoded.Header.GuidPrefix == dp.guid.Prefix {
		return // Ignore own loopback multicast reflections.
	}

	for _, entry := range decoded.Submessages {
		switch sm := entry.Submessage.(type) {
		case *messages.Data:
			dp.dispatchData(entry.Context, sm)
		case *messages.DataFrag:
			dp.dispatchDataFrag(entry.Context, sm)
		case *messages.Heartbeat:
			dp.dispatchHeartbeat(entry.Context, sm, from)
		case *messages.AckNack:
			dp.dispatchAckNack(entry.Context, sm)
		case *messages.Gap:
			dp.dispatchGap(entry.Context, sm)
		}
	}
}

func (dp *DomainParticipant) dispatchData(rc messages.ReceiverContext, d *messages.Data) {
	switch d.WriterID {
	case structure.EntityIDSPDPBuiltinParticipantWriter:
		dp.spdpReader.HandleData(rc, d)
		return
	case structure.EntityIDSEDPBuiltinPublicationsWriter:
		dp.sedpPubReader.HandleData(rc, d)
		return
	case structure.EntityIDSEDPBuiltinSubscriptionsWriter:
		dp.sedpSubReader.HandleData(rc, d)
		return
	}

	dp.mu.RLock()
	defer dp.mu.RUnlock()
	if d.ReaderID != structure.EntityIDUnknown {
		if lr, ok := dp.localReaders[d.ReaderID]; ok {
			lr.reader.HandleData(rc, d)
		}
		return
	}
	for _, lr := range dp.localReaders {
		lr.reader.HandleData(rc, d)
	}
}

func (dp *DomainParticipant) dispatchDataFrag(rc messages.ReceiverContext, df *messages.DataFrag) {
	dp.mu.RLock()
	defer dp.mu.RUnlock()
	if df.ReaderID != structure.EntityIDUnknown {
		if lr, ok := dp.localReaders[df.ReaderID]; ok {
			lr.reader.HandleDataFrag(rc, df)
		}
		return
	}
	for _, lr := range dp.localReaders {
		lr.reader.HandleDataFrag(rc, df)
	}
}

func (dp *DomainParticipant) dispatchHeartbeat(rc messages.ReceiverContext, hb *messages.Heartbeat, from structure.Locator) {
	switch hb.WriterID {
	case structure.EntityIDSEDPBuiltinPublicationsWriter:
		dp.sedpPubReader.HandleHeartbeat(dp.ctx, rc, hb, from)
		return
	case structure.EntityIDSEDPBuiltinSubscriptionsWriter:
		dp.sedpSubReader.HandleHeartbeat(dp.ctx, rc, hb, from)
		return
	}

	dp.mu.RLock()
	defer dp.mu.RUnlock()
	if hb.ReaderID != structure.EntityIDUnknown {
		if lr, ok := dp.localReaders[hb.ReaderID]; ok {
			lr.reader.HandleHeartbeat(dp.ctx, rc, hb, from)
		}
		return
	}
	for _, lr := range dp.localReaders {
		lr.reader.HandleHeartbeat(dp.ctx, rc, hb, from)
	}
}

func (dp *DomainParticipant) dispatchAckNack(rc messages.ReceiverContext, ack *messages.AckNack) {
	switch ack.WriterID {
	case structure.EntityIDSEDPBuiltinPublicationsWriter:
		dp.sedpPubWriter.HandleAckNack(dp.ctx, rc.SourceGuidPrefix, ack)
		return
	case structure.EntityIDSEDPBuiltinSubscriptionsWriter:
		dp.sedpSubWriter.HandleAckNack(dp.ctx, rc.SourceGuidPrefix, ack)
		return
	}

	dp.mu.RLock()
	lw, ok := dp.localWriters[ack.WriterID]
	dp.mu.RUnlock()
	if ok {
		lw.writer.HandleAckNack(dp.ctx, rc.SourceGuidPrefix, ack)
	}
}

func (dp *DomainParticipant) dispatchGap(rc messages.ReceiverContext, g *messages.Gap) {
	dp.mu.RLock()
	defer dp.mu.RUnlock()
	if lr, ok := dp.localReaders[g.ReaderID]; ok {
		lr.reader.HandleGap(rc, g)
	}
}

func (dp *DomainParticipant) onSPDP(ch *structure.CacheChange) {
	pd, err := discovery.UnmarshalParticipantData(ch.Payload)
	if err != nil || pd.GUID.Prefix == dp.guid.Prefix {
		return
	}
	locs := pd.MetatrafficUnicastLocators
	if len(locs) == 0 {
		locs = pd.DefaultUnicastLocators
	}

	dp.mu.Lock()
	_, known := dp.peers[pd.GUID.Prefix]
	dp.peers[pd.GUID.Prefix] = pd
	dp.mu.Unlock()

	if !known {
		dp.emitDiagnostic(DiagnosticEvent{
			Code:        DiagPeerDiscovered,
			PeerGUID:    pd.GUID.String(),
			Explanation: fmt.Sprintf("discovered remote participant %s (vendor %02x.%02x)", pd.GUID.Prefix, pd.VendorID[0], pd.VendorID[1]),
		})

		// Wire SEDP builtin proxies to exchange publications & subscriptions.
		pubReaderGUID := structure.GUID{Prefix: pd.GUID.Prefix, EntityID: structure.EntityIDSEDPBuiltinPublicationsReader}
		subReaderGUID := structure.GUID{Prefix: pd.GUID.Prefix, EntityID: structure.EntityIDSEDPBuiltinSubscriptionsReader}
		pubWriterGUID := structure.GUID{Prefix: pd.GUID.Prefix, EntityID: structure.EntityIDSEDPBuiltinPublicationsWriter}
		subWriterGUID := structure.GUID{Prefix: pd.GUID.Prefix, EntityID: structure.EntityIDSEDPBuiltinSubscriptionsWriter}

		dp.sedpPubReader.AddWriterProxy(pubWriterGUID, locs, true)
		dp.sedpSubReader.AddWriterProxy(subWriterGUID, locs, true)
		dp.sedpPubWriter.AddReaderProxy(dp.ctx, behavior.ReaderProxy{RemoteGUID: pubReaderGUID, UnicastLocators: locs, Reliable: true}, true)
		dp.sedpSubWriter.AddReaderProxy(dp.ctx, behavior.ReaderProxy{RemoteGUID: subReaderGUID, UnicastLocators: locs, Reliable: true}, true)
	}
}

func (dp *DomainParticipant) onSEDPPublication(ch *structure.CacheChange) {
	ed, err := discovery.UnmarshalEndpointData(ch.Payload, true)
	if err != nil || ed.GUID.Prefix == dp.guid.Prefix {
		return
	}
	dp.mu.Lock()
	if len(ed.UnicastLocators) == 0 {
		if peer, ok := dp.peers[ed.GUID.Prefix]; ok {
			ed.UnicastLocators = peer.DefaultUnicastLocators
		}
	}
	dp.remoteWriters[ed.GUID] = ed
	readers := make([]*localReaderEntry, 0, len(dp.localReaders))
	for _, lr := range dp.localReaders {
		readers = append(readers, lr)
	}
	dp.mu.Unlock()

	for _, lr := range readers {
		dp.tryMatchReaderWithRemoteWriter(lr, ed)
	}
}

func (dp *DomainParticipant) onSEDPSubscription(ch *structure.CacheChange) {
	ed, err := discovery.UnmarshalEndpointData(ch.Payload, false)
	if err != nil || ed.GUID.Prefix == dp.guid.Prefix {
		return
	}
	dp.mu.Lock()
	if len(ed.UnicastLocators) == 0 {
		if peer, ok := dp.peers[ed.GUID.Prefix]; ok {
			ed.UnicastLocators = peer.DefaultUnicastLocators
		}
	}
	dp.remoteReaders[ed.GUID] = ed
	writers := make([]*localWriterEntry, 0, len(dp.localWriters))
	for _, lw := range dp.localWriters {
		writers = append(writers, lw)
	}
	dp.mu.Unlock()

	for _, lw := range writers {
		dp.tryMatchWriterWithRemoteReader(lw, ed)
	}
}

func (dp *DomainParticipant) tryMatchWriterWithRemoteReader(lw *localWriterEntry, rr discovery.EndpointData) {
	if lw.endpoint.TopicName != rr.TopicName {
		return
	}
	mr := discovery.CheckCompatibility(lw.endpoint, rr)
	if !mr.Compatible {
		dp.qosMismatches.Add(1)
		dp.metrics.RecordQoSIncompatible(dp.ctx, mr.PolicyName)
		dp.emitDiagnostic(DiagnosticEvent{
			Code:        DiagIncompatibleQoS,
			Topic:       lw.endpoint.TopicName,
			PeerGUID:    rr.GUID.String(),
			Policy:      mr.PolicyName,
			Explanation: mr.Reason,
			Remediation: mr.Remediation,
		})
		return
	}
	lw.rep.Store(uint32(mr.Negotiated))
	sendHistory := lw.endpoint.QoS.DurabilityKind >= qos.DurabilityTransientLocal && rr.QoS.DurabilityKind >= qos.DurabilityTransientLocal
	lw.writer.AddReaderProxy(dp.ctx, behavior.ReaderProxy{
		RemoteGUID:      rr.GUID,
		UnicastLocators: rr.UnicastLocators,
		Reliable:        rr.QoS.ReliabilityKind == structure.ReliabilityReliable,
	}, sendHistory)
	dp.emitDiagnostic(DiagnosticEvent{
		Code:        DiagEndpointMatched,
		Topic:       lw.endpoint.TopicName,
		PeerGUID:    rr.GUID.String(),
		Explanation: fmt.Sprintf("matched writer on %q with reader %s using %s", lw.endpoint.TopicName, rr.GUID, mr.Negotiated),
	})
}

func (dp *DomainParticipant) tryMatchReaderWithRemoteWriter(lr *localReaderEntry, rw discovery.EndpointData) {
	if lr.endpoint.TopicName != rw.TopicName {
		return
	}
	mr := discovery.CheckCompatibility(rw, lr.endpoint)
	if !mr.Compatible {
		dp.qosMismatches.Add(1)
		dp.metrics.RecordQoSIncompatible(dp.ctx, mr.PolicyName)
		dp.emitDiagnostic(DiagnosticEvent{
			Code:        DiagIncompatibleQoS,
			Topic:       lr.endpoint.TopicName,
			PeerGUID:    rw.GUID.String(),
			Policy:      mr.PolicyName,
			Explanation: mr.Reason,
			Remediation: mr.Remediation,
		})
		return
	}
	lr.reader.AddWriterProxy(rw.GUID, rw.UnicastLocators, rw.QoS.ReliabilityKind == structure.ReliabilityReliable)
	dp.emitDiagnostic(DiagnosticEvent{
		Code:        DiagEndpointMatched,
		Topic:       lr.endpoint.TopicName,
		PeerGUID:    rw.GUID.String(),
		Explanation: fmt.Sprintf("matched reader on %q with writer %s using %s", lr.endpoint.TopicName, rw.GUID, mr.Negotiated),
	})
}

func (dp *DomainParticipant) authorize(topic string, act security.Action) error {
	if dp.cfg.security == nil || dp.cfg.security.AccessController == nil {
		return nil
	}
	if err := dp.cfg.security.AccessController.Authorize(dp.subject, dp.cfg.domainID, topic, act); err != nil {
		dp.securityDenies.Add(1)
		dp.metrics.RecordSecurity(dp.ctx, "deny", "acl_"+string(act))
		o11y.Audit(dp.ctx, dp.logger, "dds_acl_denied",
			slog.String("subject", dp.subject),
			slog.Uint64("domain_id", uint64(dp.cfg.domainID)),
			slog.String("topic", topic),
			slog.String("action", string(act)),
		)
		dp.emitDiagnostic(DiagnosticEvent{
			Code:        DiagAccessDenied,
			Topic:       topic,
			Explanation: err.Error(),
			Remediation: "grant matching AccessRule for subject, domain, topic, and action",
		})
		return err
	}
	dp.metrics.RecordSecurity(dp.ctx, "allow", "acl_"+string(act))
	return nil
}

func (dp *DomainParticipant) emitDiagnostic(ev DiagnosticEvent) {
	ev.Time = time.Now().UTC()
	dp.mu.Lock()
	dp.recentDiags = append(dp.recentDiags, ev)
	if len(dp.recentDiags) > 64 {
		dp.recentDiags = dp.recentDiags[len(dp.recentDiags)-64:]
	}
	cb := dp.cfg.onDiagnostic
	dp.mu.Unlock()

	if cb != nil {
		cb(ev)
	}
}

func topicTypeName[T cdr.TopicType](zero T) string {
	// Guard against nil pointer zero values cleanly by instantiating T when it's a pointer type.
	v := newTopicInstance[T]()
	if any(v) != nil {
		return v.TypeName()
	}
	return zero.TypeName()
}

func newTopicInstance[T cdr.TopicType]() T {
	// T is typically *MyStruct generated by rtps-idl. Instantiate safely via reflection-free pointer allocation if needed.
	var zero T
	return allocIfNilPointer(zero)
}

func reliabilityLabel(k structure.ReliabilityKind) string {
	if k == structure.ReliabilityReliable {
		return "reliable"
	}
	return "best_effort"
}
