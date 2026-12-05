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

package discovery_test

import (
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/shjtmy/go-rtps/pkg/cdr"
	"github.com/shjtmy/go-rtps/pkg/dds/qos"
	"github.com/shjtmy/go-rtps/pkg/rtps/discovery"
	"github.com/shjtmy/go-rtps/pkg/rtps/structure"
)

func TestSPDPAndSEDPRoundTrip(t *testing.T) {
	t.Parallel()

	pd := discovery.ParticipantData{
		GUID:                       structure.GUID{Prefix: structure.NewGuidPrefix(), EntityID: structure.EntityIDParticipant},
		ProtocolVersion:            structure.ProtocolVersion24,
		VendorID:                   structure.VendorIDOpenDDS,
		BuiltinEndpointSet:         structure.DefaultBuiltinEndpointSet,
		LeaseDuration:              30 * time.Second,
		DefaultUnicastLocators:     []structure.Locator{structure.LocatorUDPv4(net.IPv4(127, 0, 0, 1), 7411)},
		MetatrafficUnicastLocators: []structure.Locator{structure.LocatorUDPv4(net.IPv4(127, 0, 0, 1), 7410)},
		IdentitySubject:            "opendds-node",
	}
	raw, err := discovery.MarshalParticipantData(pd)
	require.NoError(t, err)
	got, err := discovery.UnmarshalParticipantData(raw)
	require.NoError(t, err)
	assert.Equal(t, pd.GUID, got.GUID)
	assert.Equal(t, pd.VendorID, got.VendorID)
	assert.Equal(t, pd.IdentitySubject, got.IdentitySubject)
	require.Len(t, got.DefaultUnicastLocators, 1)

	ed := discovery.EndpointData{
		GUID:            structure.GUID{Prefix: pd.GUID.Prefix, EntityID: structure.NewUserEntityID(1, structure.EntityKindUserWriterWithKey)},
		IsWriter:        true,
		TopicName:       "robotics/temp",
		TypeName:        "sensor_msgs::msg::dds_::Temperature_",
		UnicastLocators: pd.DefaultUnicastLocators,
		QoS:             qos.DefaultWriterPolicy(),
	}
	ed.QoS.Partitions = []string{"factory-a"}
	rawED, err := discovery.MarshalEndpointData(ed)
	require.NoError(t, err)
	gotED, err := discovery.UnmarshalEndpointData(rawED, true)
	require.NoError(t, err)
	assert.Equal(t, ed.TopicName, gotED.TopicName)
	assert.Equal(t, ed.TypeName, gotED.TypeName)
	assert.Equal(t, []qos.DataRepresentationID{qos.DataRepXCDR2}, gotED.QoS.DataRepresentations)
	assert.Equal(t, []string{"factory-a"}, gotED.QoS.Partitions)
}

func TestRxOCompatibilityAndOpenDDSXCDR2Negotiation(t *testing.T) {
	t.Parallel()

	w := discovery.EndpointData{TopicName: "t", TypeName: "T", QoS: qos.DefaultWriterPolicy()}
	r := discovery.EndpointData{TopicName: "t", TypeName: "T", QoS: qos.DefaultReaderPolicy()}

	// OpenDDS default: Writer offers XCDR2, Reader accepts [XCDR2, XCDR1] -> XCDR2_LE.
	res := discovery.CheckCompatibility(w, r)
	assert.True(t, res.Compatible)
	assert.Equal(t, cdr.XCDR2LE, res.Negotiated)

	// Reliability RxO mismatch: BestEffort writer vs Reliable reader.
	wBE := w
	wBE.QoS.ReliabilityKind = structure.ReliabilityBestEffort
	res = discovery.CheckCompatibility(wBE, r)
	assert.False(t, res.Compatible)
	assert.Equal(t, "Reliability", res.PolicyName)
	assert.NotEmpty(t, res.Remediation)

	// DataRepresentation mismatch: Writer XCDR2 only vs Reader XCDR1 only.
	rX1 := r
	rX1.QoS.DataRepresentations = []qos.DataRepresentationID{qos.DataRepXCDR1}
	res = discovery.CheckCompatibility(w, rX1)
	assert.False(t, res.Compatible)
	assert.Equal(t, "DataRepresentation", res.PolicyName)
}
