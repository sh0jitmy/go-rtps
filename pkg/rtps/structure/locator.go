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

package structure

import (
	"fmt"
	"net"

	"github.com/shjtmy/go-rtps/pkg/cdr"
)

// LocatorKind identifies the transport address family in an RTPS Locator_t.
type LocatorKind int32

const (
	LocatorKindInvalid  LocatorKind = -1
	LocatorKindReserved LocatorKind = 0
	LocatorKindUDPv4    LocatorKind = 1
	LocatorKindUDPv6    LocatorKind = 2
)

// Locator represents an OMG RTPS 24-byte Locator_t (Kind + Port + 16-byte Address).
type Locator struct {
	Kind    LocatorKind
	Port    uint32
	Address [16]byte
}

// DefaultSPDPGroup is the OMG RTPS standard IPv4 multicast address for SPDP discovery.
var DefaultSPDPGroup = net.IPv4(239, 255, 0, 1)

// LocatorUDPv4 constructs a UDPv4 Locator from an IPv4 address and UDP port.
func LocatorUDPv4(ip net.IP, port uint32) Locator {
	var addr [16]byte
	if v4 := ip.To4(); v4 != nil {
		copy(addr[12:16], v4)
	}
	return Locator{
		Kind:    LocatorKindUDPv4,
		Port:    port,
		Address: addr,
	}
}

// IP returns the Go net.IP representation of this Locator.
func (l Locator) IP() net.IP {
	switch l.Kind {
	case LocatorKindUDPv4:
		return net.IPv4(l.Address[12], l.Address[13], l.Address[14], l.Address[15])
	case LocatorKindUDPv6:
		ip := make(net.IP, 16)
		copy(ip, l.Address[:])
		return ip
	default:
		return nil
	}
}

// UDPAddr returns a *net.UDPAddr for UDPv4/UDPv6 locators.
func (l Locator) UDPAddr() (*net.UDPAddr, error) {
	ip := l.IP()
	if ip == nil {
		return nil, fmt.Errorf("locator: unsupported kind %d", l.Kind)
	}
	return &net.UDPAddr{IP: ip, Port: int(l.Port)}, nil
}

// String formats Locator cleanly.
func (l Locator) String() string {
	ip := l.IP()
	if ip == nil {
		return fmt.Sprintf("invalid(%d):%d", l.Kind, l.Port)
	}
	return fmt.Sprintf("udp://%s:%d", ip.String(), l.Port)
}

// MarshalCDR writes the 24-byte Locator_t wire format.
func (l Locator) MarshalCDR(enc *cdr.Encoder) {
	enc.WriteInt32(int32(l.Kind))
	enc.WriteUint32(l.Port)
	enc.WriteBytes(l.Address[:])
}

// UnmarshalLocator reads a 24-byte Locator_t from dec.
func UnmarshalLocator(dec *cdr.Decoder) (Locator, error) {
	k, err := dec.ReadInt32()
	if err != nil {
		return Locator{}, err
	}
	port, err := dec.ReadUint32()
	if err != nil {
		return Locator{}, err
	}
	rawAddr, err := dec.ReadBytes(16)
	if err != nil {
		return Locator{}, err
	}
	var addr [16]byte
	copy(addr[:], rawAddr)
	return Locator{Kind: LocatorKind(k), Port: port, Address: addr}, nil
}

// PortParams holds the OMG RTPS 2.3 Section 9.6.1.1 UDP port mapping constants
// (matching OpenDDS default RTPS discovery port calculations).
type PortParams struct {
	PB uint32 // Port Base (7400)
	DG uint32 // Domain ID Gain (250)
	PG uint32 // Participant ID Gain (2)
	D0 uint32 // Multicast Metatraffic offset (0)
	D1 uint32 // Unicast Metatraffic offset (10)
	D2 uint32 // Multicast User offset (1)
	D3 uint32 // Unicast User offset (11)
}

// DefaultPortParams returns the OMG RTPS standard port calculation parameters.
func DefaultPortParams() PortParams {
	return PortParams{
		PB: 7400,
		DG: 250,
		PG: 2,
		D0: 0,
		D1: 10,
		D2: 1,
		D3: 11,
	}
}

// MetatrafficMulticastPort computes PB + DG*domainID + D0.
func (p PortParams) MetatrafficMulticastPort(domainID uint32) uint32 {
	return p.PB + p.DG*domainID + p.D0
}

// MetatrafficUnicastPort computes PB + DG*domainID + D1 + PG*participantID.
func (p PortParams) MetatrafficUnicastPort(domainID, participantID uint32) uint32 {
	return p.PB + p.DG*domainID + p.D1 + p.PG*participantID
}

// UserMulticastPort computes PB + DG*domainID + D2.
func (p PortParams) UserMulticastPort(domainID uint32) uint32 {
	return p.PB + p.DG*domainID + p.D2
}

// UserUnicastPort computes PB + DG*domainID + D3 + PG*participantID.
func (p PortParams) UserUnicastPort(domainID, participantID uint32) uint32 {
	return p.PB + p.DG*domainID + p.D3 + p.PG*participantID
}
