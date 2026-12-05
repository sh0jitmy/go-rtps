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

// ParameterID identifies parameters inside an RTPS PL_CDR ParameterList (OMG RTPS 2.3 Table 9.12 & XTypes).
type ParameterID uint16

const (
	PIDPad                         ParameterID = 0x0000
	PIDSentinel                    ParameterID = 0x0001
	PIDParticipantLeaseDuration    ParameterID = 0x0002
	PIDTopicName                   ParameterID = 0x0005
	PIDTypeName                    ParameterID = 0x0007
	PIDProtocolVersion             ParameterID = 0x0015
	PIDVendorID                    ParameterID = 0x0016
	PIDReliability                 ParameterID = 0x001A
	PIDLiveliness                  ParameterID = 0x001B
	PIDDurability                  ParameterID = 0x001D
	PIDDeadline                    ParameterID = 0x0023
	PIDLifespan                    ParameterID = 0x002B
	PIDUserData                    ParameterID = 0x002C
	PIDPartition                   ParameterID = 0x0029
	PIDUnicastLocator              ParameterID = 0x002F
	PIDMulticastLocator            ParameterID = 0x0030
	PIDDefaultUnicastLocator       ParameterID = 0x0031
	PIDMetatrafficUnicastLocator   ParameterID = 0x0032
	PIDMetatrafficMulticastLocator ParameterID = 0x0033
	PIDDefaultMulticastLocator     ParameterID = 0x0048
	PIDParticipantGUID             ParameterID = 0x0050
	PIDBuiltinEndpointSet          ParameterID = 0x0058
	PIDEndpointGUID                ParameterID = 0x005A
	PIDKeyHash                     ParameterID = 0x0070
	PIDStatusInfo                  ParameterID = 0x0071
	PIDDataRepresentation          ParameterID = 0x0073 // Critical for OpenDDS XCDR1/XCDR2 negotiation
	PIDTypeConsistencyEnforcement  ParameterID = 0x0074
	PIDIdentityToken               ParameterID = 0x1001 // DDS-Security Authentication Token
	PIDPermissionsToken            ParameterID = 0x1002 // DDS-Security Permissions Token
	PIDOtelTraceContext            ParameterID = 0x8001 // Vendor-specific opt-in W3C traceparent (ignored by peers)
)

// BuiltinEndpointSet bitflags (RTPS §9.6.1.4) for SPDP announcement.
const (
	BuiltinEndpointDiscParticipantAnnouncer uint32 = 1 << 0
	BuiltinEndpointDiscParticipantDetector  uint32 = 1 << 1
	BuiltinEndpointDiscPublicationsAnn      uint32 = 1 << 2
	BuiltinEndpointDiscPublicationsDet      uint32 = 1 << 3
	BuiltinEndpointDiscSubscriptionsAnn     uint32 = 1 << 4
	BuiltinEndpointDiscSubscriptionsDet     uint32 = 1 << 5
	BuiltinEndpointP2PMessageWriter         uint32 = 1 << 10
	BuiltinEndpointP2PMessageReader         uint32 = 1 << 11
)

// DefaultBuiltinEndpointSet advertises SPDP + SEDP Pub/Sub + P2P Liveliness.
const DefaultBuiltinEndpointSet = BuiltinEndpointDiscParticipantAnnouncer |
	BuiltinEndpointDiscParticipantDetector |
	BuiltinEndpointDiscPublicationsAnn |
	BuiltinEndpointDiscPublicationsDet |
	BuiltinEndpointDiscSubscriptionsAnn |
	BuiltinEndpointDiscSubscriptionsDet |
	BuiltinEndpointP2PMessageWriter |
	BuiltinEndpointP2PMessageReader
