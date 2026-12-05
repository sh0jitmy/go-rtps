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

package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/shjtmy/go-rtps/pkg/dds"
	"github.com/shjtmy/go-rtps/pkg/rtps/transport"
)

func TestRTPSCtlCommands(t *testing.T) {
	t.Parallel()

	// 1. version
	var out, errOut bytes.Buffer
	assert.Equal(t, 0, run([]string{"version"}, &out, &errOut))
	assert.Contains(t, out.String(), "rtpsctl")

	// 2. doctor
	out.Reset()
	errOut.Reset()
	assert.Equal(t, 0, run([]string{"doctor", "--domain", "0"}, &out, &errOut))
	assert.Contains(t, out.String(), "7400")

	// 3. idl check & gen on a temp .msg file
	dir := t.TempDir()
	msgPath := filepath.Join(dir, "Status.msg")
	require.NoError(t, os.WriteFile(msgPath, []byte("string<=32 node_id # @key\nfloat64 cpu\n"), 0o600))

	out.Reset()
	errOut.Reset()
	assert.Equal(t, 0, run([]string{"idl", "check", "--ros-pkg", "sys_msgs", msgPath}, &out, &errOut))
	assert.Contains(t, out.String(), "OK:")

	genPath := filepath.Join(dir, "status_rtps.go")
	out.Reset()
	errOut.Reset()
	assert.Equal(t, 0, run([]string{"idl", "gen", "--pkg", "sys", "--ros-pkg", "sys_msgs", "--out", genPath, msgPath}, &out, &errOut))
	assert.Contains(t, out.String(), "generated")

	// 4. inspect against live Fail-Closed local UDS diagnostic server
	sockPath := filepath.Join(dir, "node.sock")
	bus := transport.NewMemoryBus()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	dp, err := dds.NewParticipant(ctx,
		dds.WithName("inspect-target"),
		dds.WithTransport(bus.NewEndpoint()),
		dds.WithDiagServer("", sockPath, false),
	)
	require.NoError(t, err)
	defer func() { _ = dp.Close() }()

	out.Reset()
	errOut.Reset()
	assert.Equal(t, 0, run([]string{"inspect", "--socket", sockPath}, &out, &errOut))
	assert.Contains(t, out.String(), "inspect-target")

	// Fail-Closed: inspect refuses non-loopback address.
	out.Reset()
	errOut.Reset()
	assert.Equal(t, 1, run([]string{"inspect", "--addr", "192.168.1.10:9464"}, &out, &errOut))
	assert.Contains(t, errOut.String(), "refusing to inspect non-loopback")
}
