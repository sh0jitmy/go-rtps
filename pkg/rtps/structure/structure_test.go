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

package structure_test

import (
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/shjtmy/go-rtps/pkg/cdr"
	"github.com/shjtmy/go-rtps/pkg/rtps/structure"
)

func TestGuidPrefixAndEntityIDs(t *testing.T) {
	t.Parallel()

	p1 := structure.NewGuidPrefix()
	p2 := structure.NewGuidPrefix()
	assert.NotEqual(t, p1, p2)
	assert.Equal(t, structure.VendorIDGoRTPS[0], p1[0])
	assert.Equal(t, structure.VendorIDGoRTPS[1], p1[1])

	eid := structure.NewUserEntityID(42, structure.EntityKindUserWriterWithKey)
	assert.Equal(t, structure.EntityID{0x00, 0x00, 0x2A, 0x02}, eid)

	g := structure.GUID{Prefix: p1, EntityID: eid}
	assert.Contains(t, g.String(), ":")
}

func TestTimeAndDurationConversions(t *testing.T) {
	t.Parallel()

	now := time.Now().UTC().Truncate(time.Millisecond)
	rt := structure.TimeFromGo(now)
	assert.InDelta(t, now.UnixNano(), rt.ToGoTime().UnixNano(), float64(time.Microsecond))

	d := 2500 * time.Millisecond
	rd := structure.DurationFromGo(d)
	assert.InDelta(t, d.Nanoseconds(), rd.ToGoDuration().Nanoseconds(), float64(time.Microsecond))
	assert.Equal(t, structure.Duration{}, structure.DurationFromGo(-time.Second))
}

func TestSequenceNumberSetAndFragmentNumberSet(t *testing.T) {
	t.Parallel()

	base := structure.SeqFromInt64(10)
	missing := []structure.SequenceNumber{
		structure.SeqFromInt64(10),
		structure.SeqFromInt64(12),
		structure.SeqFromInt64(45),
	}
	set := structure.NewSequenceNumberSet(base, missing)
	assert.Equal(t, missing, set.Missing())

	for _, rep := range []cdr.RepresentationID{cdr.CDRLE, cdr.CDRBE} {
		enc := cdr.NewEncoder(rep, nil)
		require.NoError(t, set.MarshalCDR(enc))
		dec := cdr.NewDecoder(rep, enc.Bytes())
		got, err := structure.UnmarshalSequenceNumberSet(dec)
		require.NoError(t, err)
		assert.Equal(t, missing, got.Missing())
	}

	// Oversized numBits rejected (DoS defense).
	badEnc := cdr.NewEncoder(cdr.CDRLE, nil)
	base.MarshalCDR(badEnc)
	badEnc.WriteUint32(99999)
	_, err := structure.UnmarshalSequenceNumberSet(cdr.NewDecoder(cdr.CDRLE, badEnc.Bytes()))
	require.ErrorIs(t, err, cdr.ErrLimitExceeded)

	fset := structure.NewFragmentNumberSet(1, []structure.FragmentNumber{1, 3, 5})
	assert.Equal(t, []structure.FragmentNumber{1, 3, 5}, fset.Missing())
	fenc := cdr.NewEncoder(cdr.CDRLE, nil)
	require.NoError(t, fset.MarshalCDR(fenc))
	fgot, err := structure.UnmarshalFragmentNumberSet(cdr.NewDecoder(cdr.CDRLE, fenc.Bytes()))
	require.NoError(t, err)
	assert.Equal(t, []structure.FragmentNumber{1, 3, 5}, fgot.Missing())
}

func TestLocatorAndStandardPorts(t *testing.T) {
	t.Parallel()

	loc := structure.LocatorUDPv4(net.IPv4(127, 0, 0, 1), 7410)
	enc := cdr.NewEncoder(cdr.CDRLE, nil)
	loc.MarshalCDR(enc)
	got, err := structure.UnmarshalLocator(cdr.NewDecoder(cdr.CDRLE, enc.Bytes()))
	require.NoError(t, err)
	assert.Equal(t, loc, got)
	addr, err := got.UDPAddr()
	require.NoError(t, err)
	assert.Equal(t, "127.0.0.1:7410", addr.String())

	pp := structure.DefaultPortParams()
	assert.Equal(t, uint32(7400), pp.MetatrafficMulticastPort(0))
	assert.Equal(t, uint32(7410), pp.MetatrafficUnicastPort(0, 0))
	assert.Equal(t, uint32(7401), pp.UserMulticastPort(0))
	assert.Equal(t, uint32(7411), pp.UserUnicastPort(0, 0))
	assert.Equal(t, uint32(7650), pp.MetatrafficMulticastPort(1))
}

func TestHistoryCacheBoundedEviction(t *testing.T) {
	t.Parallel()

	hc := structure.NewHistoryCache(3)
	for i := int64(1); i <= 5; i++ {
		hc.Add(&structure.CacheChange{
			Kind:           structure.ChangeAlive,
			SequenceNumber: structure.SeqFromInt64(i),
			Payload:        []byte{byte(i)},
		})
	}
	assert.Equal(t, 3, hc.Len())
	assert.Equal(t, int64(3), hc.MinSeq().Value())
	assert.Equal(t, int64(5), hc.MaxSeq().Value())
	_, ok := hc.Get(structure.SeqFromInt64(1))
	assert.False(t, ok)

	hc.Remove(structure.SeqFromInt64(4))
	assert.Equal(t, 2, hc.Len())
	assert.Len(t, hc.All(), 2)
}
