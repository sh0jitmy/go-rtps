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

package transport_test

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/shjtmy/go-rtps/pkg/rtps/structure"
	"github.com/shjtmy/go-rtps/pkg/rtps/transport"
)

func TestUDPv4AllowlistBlocksDisallowedPeers(t *testing.T) {
	t.Parallel()

	_, loopbackCIDR, err := net.ParseCIDR("127.0.0.0/8")
	require.NoError(t, err)

	u1, err := transport.NewUDPv4Transport(transport.UDPv4Config{
		BindIP:       net.IPv4(127, 0, 0, 1),
		AllowedCIDRs: []*net.IPNet{loopbackCIDR},
	})
	require.NoError(t, err)
	defer func() { _ = u1.Close() }()

	u2, err := transport.NewUDPv4Transport(transport.UDPv4Config{
		BindIP: net.IPv4(127, 0, 0, 1),
	})
	require.NoError(t, err)
	defer func() { _ = u2.Close() }()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	got := make(chan []byte, 1)
	require.NoError(t, u2.Start(ctx, func(payload []byte, _ structure.Locator) {
		got <- payload
	}))

	// Sending to allowed loopback peer succeeds.
	require.NoError(t, u1.Send(ctx, []byte("ping"), u2.LocalLocator()))
	select {
	case p := <-got:
		assert.Equal(t, []byte("ping"), p)
	case <-ctx.Done():
		t.Fatal("timed out waiting for UDP packet")
	}

	// Sending outside allowlist fails closed.
	blockedLoc := structure.LocatorUDPv4(net.IPv4(192, 0, 2, 10), 7410)
	err = u1.Send(ctx, []byte("blocked"), blockedLoc)
	require.ErrorIs(t, err, transport.ErrPeerBlocked)
}
