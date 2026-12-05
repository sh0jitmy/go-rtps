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

// Package transport implements network-boundary-aware RTPS transports:
//   - UDPv4Transport (Multicast + Unicast + CIDR Allowlist)
//   - MemoryTransport (deterministic, zero-network in-memory bus with packet-loss injection for testing)
package transport

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sync"

	"github.com/shjtmy/go-rtps/pkg/rtps/structure"
)

// ErrPeerBlocked is returned when an incoming or outgoing address violates the configured CIDR allowlist.
var ErrPeerBlocked = errors.New("transport: peer address blocked by allowlist")

// PacketHandler handles an inbound raw RTPS datagram and its sender locator.
type PacketHandler func(payload []byte, from structure.Locator)

// Transport abstracts sending and receiving RTPS datagrams.
type Transport interface {
	Send(ctx context.Context, payload []byte, dest structure.Locator) error
	LocalLocator() structure.Locator
	Start(ctx context.Context, handler PacketHandler) error
	Close() error
}

// MemoryBus interconnects multiple MemoryTransport endpoints in-process for deterministic testing.
type MemoryBus struct {
	mu       sync.RWMutex
	nextPort uint32
	peers    map[uint32]*MemoryTransport
	dropHook func(from, to structure.Locator, payload []byte) bool
}

// NewMemoryBus creates a new in-memory RTPS transport bus.
func NewMemoryBus() *MemoryBus {
	return &MemoryBus{
		nextPort: 7410,
		peers:    make(map[uint32]*MemoryTransport),
	}
}

// SetDropHook installs an optional deterministic packet-drop predicate (returns true to drop).
func (b *MemoryBus) SetDropHook(fn func(from, to structure.Locator, payload []byte) bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.dropHook = fn
}

// NewEndpoint attaches a new MemoryTransport endpoint to the bus.
func (b *MemoryBus) NewEndpoint() *MemoryTransport {
	b.mu.Lock()
	defer b.mu.Unlock()
	port := b.nextPort
	b.nextPort += 2
	t := &MemoryTransport{
		bus: b,
		loc: structure.LocatorUDPv4(net.IPv4(127, 0, 0, 1), port),
	}
	b.peers[port] = t
	return t
}

// MemoryTransport is an in-process Transport attached to a MemoryBus.
type MemoryTransport struct {
	bus     *MemoryBus
	loc     structure.Locator
	mu      sync.RWMutex
	handler PacketHandler
	closed  bool
}

func (m *MemoryTransport) LocalLocator() structure.Locator { return m.loc }

func (m *MemoryTransport) Start(_ context.Context, handler PacketHandler) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.handler = handler
	return nil
}

func (m *MemoryTransport) Send(_ context.Context, payload []byte, dest structure.Locator) error {
	cp := make([]byte, len(payload))
	copy(cp, payload)

	m.bus.mu.RLock()
	drop := m.bus.dropHook
	var targets []*MemoryTransport
	if dest.IP() != nil && dest.IP().IsMulticast() {
		for _, p := range m.bus.peers {
			if p.loc.Port != m.loc.Port {
				targets = append(targets, p)
			}
		}
	} else if p, ok := m.bus.peers[dest.Port]; ok {
		targets = append(targets, p)
	}
	m.bus.mu.RUnlock()

	for _, t := range targets {
		if drop != nil && drop(m.loc, t.loc, cp) {
			continue
		}
		t.mu.RLock()
		h := t.handler
		closed := t.closed
		t.mu.RUnlock()
		if !closed && h != nil {
			h(cp, m.loc)
		}
	}
	return nil
}

func (m *MemoryTransport) Close() error {
	m.mu.Lock()
	m.closed = true
	m.handler = nil
	m.mu.Unlock()

	m.bus.mu.Lock()
	delete(m.bus.peers, m.loc.Port)
	m.bus.mu.Unlock()
	return nil
}

// UDPv4Config configures a UDPv4 RTPS transport with optional network boundary controls.
type UDPv4Config struct {
	BindIP        net.IP       // Defaults to 127.0.0.1 if nil (safe loopback default)
	UnicastPort   int          // 0 for OS-assigned ephemeral port
	MulticastPort int          // Optional multicast listen port (e.g. 7400); 0 disables multicast listener
	MulticastAddr net.IP       // Defaults to 239.255.0.1
	AllowedCIDRs  []*net.IPNet // Optional allowlist of permitted peer subnets
}

// UDPv4Transport implements real UDP unicast + optional multicast RTPS transport.
type UDPv4Transport struct {
	uniConn   *net.UDPConn
	mcastConn *net.UDPConn
	localLoc  structure.Locator
	allowed   []*net.IPNet

	mu     sync.Mutex
	closed bool
	wg     sync.WaitGroup
}

// NewUDPv4Transport binds a UDPv4 unicast socket (and optional multicast socket).
func NewUDPv4Transport(cfg UDPv4Config) (*UDPv4Transport, error) {
	bindIP := cfg.BindIP
	if bindIP == nil {
		bindIP = net.IPv4(127, 0, 0, 1)
	}
	uniConn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: bindIP, Port: cfg.UnicastPort})
	if err != nil {
		return nil, fmt.Errorf("transport: listen udp4: %w", err)
	}
	boundAddr := uniConn.LocalAddr().(*net.UDPAddr)
	locIP := boundAddr.IP
	if locIP.IsUnspecified() {
		locIP = net.IPv4(127, 0, 0, 1)
	}

	t := &UDPv4Transport{
		uniConn:  uniConn,
		localLoc: structure.LocatorUDPv4(locIP, uint32(boundAddr.Port)), // #nosec G115 -- valid UDP port.
		allowed:  cfg.AllowedCIDRs,
	}

	if cfg.MulticastPort > 0 {
		group := cfg.MulticastAddr
		if group == nil {
			group = structure.DefaultSPDPGroup
		}
		mc, err := net.ListenMulticastUDP("udp4", nil, &net.UDPAddr{IP: group, Port: cfg.MulticastPort})
		if err == nil {
			t.mcastConn = mc
		}
	}
	return t, nil
}

func (u *UDPv4Transport) LocalLocator() structure.Locator { return u.localLoc }

func (u *UDPv4Transport) isAllowed(ip net.IP) bool {
	if len(u.allowed) == 0 {
		return true
	}
	if ip != nil && ip.IsMulticast() {
		return true
	}
	for _, n := range u.allowed {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

func (u *UDPv4Transport) Send(_ context.Context, payload []byte, dest structure.Locator) error {
	addr, err := dest.UDPAddr()
	if err != nil {
		return err
	}
	if !u.isAllowed(addr.IP) {
		return fmt.Errorf("%w: dest %s", ErrPeerBlocked, addr.IP)
	}
	_, err = u.uniConn.WriteToUDP(payload, addr)
	return err
}

func (u *UDPv4Transport) Start(ctx context.Context, handler PacketHandler) error {
	startLoop := func(conn *net.UDPConn) {
		u.wg.Add(1)
		go func() {
			defer u.wg.Done()
			buf := make([]byte, 65535)
			for {
				n, raddr, err := conn.ReadFromUDP(buf)
				if err != nil {
					return
				}
				if !u.isAllowed(raddr.IP) {
					continue
				}
				cp := make([]byte, n)
				copy(cp, buf[:n])
				handler(cp, structure.LocatorUDPv4(raddr.IP, uint32(raddr.Port))) // #nosec G115 -- valid UDP port.
			}
		}()
	}

	startLoop(u.uniConn)
	if u.mcastConn != nil {
		startLoop(u.mcastConn)
	}

	go func() {
		<-ctx.Done()
		_ = u.Close()
	}()
	return nil
}

func (u *UDPv4Transport) Close() error {
	u.mu.Lock()
	if u.closed {
		u.mu.Unlock()
		return nil
	}
	u.closed = true
	u.mu.Unlock()

	err := u.uniConn.Close()
	if u.mcastConn != nil {
		_ = u.mcastConn.Close()
	}
	u.wg.Wait()
	return err
}
