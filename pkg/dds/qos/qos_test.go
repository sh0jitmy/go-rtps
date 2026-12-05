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

package qos_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/shjtmy/go-rtps/pkg/dds/qos"
	"github.com/shjtmy/go-rtps/pkg/rtps/structure"
)

func TestQoSOptionsAndGo127PromotedFields(t *testing.T) {
	t.Parallel()

	// Go 1.27 Struct Literal with Promoted Fields directly initializes embedded sub-policies!
	base := qos.Policy{
		ReliabilityKind:     structure.ReliabilityReliable,
		DurabilityKind:      qos.DurabilityTransientLocal,
		HistoryKind:         qos.HistoryKeepLast,
		Depth:               32,
		DataRepresentations: []qos.DataRepresentationID{qos.DataRepXCDR2},
	}

	p := qos.DefaultWriterPolicy()
	qos.WithPolicy(base)(&p)
	assert.Equal(t, 32, p.Depth)
	assert.Equal(t, qos.DurabilityTransientLocal, p.DurabilityKind)

	qos.Volatile()(&p)
	assert.Equal(t, qos.DurabilityVolatile, p.DurabilityKind)

	qos.KeepAll()(&p)
	assert.Equal(t, qos.HistoryKeepAll, p.HistoryKind)

	qos.Partitions("zone-a", "zone-b")(&p)
	assert.Equal(t, []string{"zone-a", "zone-b"}, p.Partitions)

	qos.BestEffort()(&p)
	assert.Equal(t, structure.ReliabilityBestEffort, p.ReliabilityKind)

	qos.DataRepresentations(qos.DataRepXCDR1)(&p)
	assert.Equal(t, []qos.DataRepresentationID{qos.DataRepXCDR1}, p.DataRepresentations)
}
