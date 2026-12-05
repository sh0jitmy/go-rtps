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
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRTPSIDLCLI(t *testing.T) {
	t.Parallel()

	var out, errOut bytes.Buffer
	assert.Equal(t, 0, run([]string{"--version"}, &out, &errOut))
	assert.Contains(t, out.String(), "rtps-idl")

	dir := t.TempDir()
	idlPath := filepath.Join(dir, "demo.idl")
	require.NoError(t, os.WriteFile(idlPath, []byte(`
@topic @final
struct Ping {
  @key string<32> id;
  long seq;
};
`), 0o600))

	genPath := filepath.Join(dir, "ping_rtps.go")
	out.Reset()
	errOut.Reset()
	assert.Equal(t, 0, run([]string{"--in", idlPath, "--out", genPath, "--pkg", "ping"}, &out, &errOut))
	assert.Contains(t, out.String(), "generated")

	raw, err := os.ReadFile(genPath) // #nosec G304 -- test reads temp file created in t.TempDir().
	require.NoError(t, err)
	assert.Contains(t, string(raw), "type Ping struct")

	// --strict-lint fails on unbounded string warning.
	badPath := filepath.Join(dir, "warn.idl")
	require.NoError(t, os.WriteFile(badPath, []byte(`@topic @final struct W { string unbounded; };`), 0o600))
	out.Reset()
	errOut.Reset()
	assert.Equal(t, 1, run([]string{"--check", "--strict-lint", badPath}, &out, &errOut))
	assert.Contains(t, errOut.String(), "IDL-SEC001")
}
