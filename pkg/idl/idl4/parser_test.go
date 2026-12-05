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

package idl4_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/shjtmy/go-rtps/pkg/idl/ast"
	"github.com/shjtmy/go-rtps/pkg/idl/idl4"
)

func TestParseIDL4AndOpenDDSPragmas(t *testing.T) {
	t.Parallel()

	src := `
#include "base.idl"
#pragma DCPS_DATA_TYPE "robotics::Telemetry"
#pragma DCPS_DATA_KEY "robotics::Telemetry device_id"

module robotics {
  const long MAX_ITEMS = 64;
  typedef sequence<octet, 128> PayloadBytes;

  enum Health {
    OK = 0,
    WARN = 1,
    FAIL = 2
  };

  @appendable
  @OpenDDS::data_representation(XCDR2)
  struct Telemetry {
    @id(1) string<64> device_id;
    @id(2) double celsius;
    @optional float humidity;
    @sensitive string<128> api_token;
    Health health;
    PayloadBytes raw;
    unsigned long counts[4];
  };
};
`
	f, err := idl4.Parse("telemetry.idl", src)
	require.NoError(t, err)
	assert.Equal(t, []string{"base.idl"}, f.Includes)
	require.Len(t, f.Pragmas, 2)
	require.Len(t, f.Modules, 1)

	mod := f.Modules[0]
	assert.Equal(t, "robotics", mod.Name)
	require.Len(t, mod.Structs, 1)
	require.Len(t, mod.Enums, 1)
	require.Len(t, mod.Consts, 1)
	require.Len(t, mod.Typedefs, 1)

	st := mod.Structs[0]
	assert.Equal(t, "robotics::Telemetry", st.DDSTypeName)
	assert.Equal(t, ast.ExtensibilityAppendable, st.Extensibility)
	assert.Equal(t, "XCDR2", st.DataRepresentation)
	require.Len(t, st.Fields, 7)
	assert.Equal(t, 1, st.Fields[0].MemberID)
	assert.True(t, st.Fields[2].IsOptional)
	assert.True(t, st.Fields[3].IsSensitive)
	assert.Equal(t, ast.KindArray, st.Fields[6].Type.Kind)
	assert.Equal(t, 4, st.Fields[6].Type.ArrayLen)
}

func TestParseIDL4ErrorSnippet(t *testing.T) {
	t.Parallel()

	_, err := idl4.Parse("broken.idl", "struct Broken { long x }")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "broken.idl:1:")
}

func FuzzParseIDL(f *testing.F) {
	f.Add(`@topic struct A { @key string<32> id; long v; };`)
	f.Add(`module m { enum E { X, Y = 3 }; };`)
	f.Add(`struct {`)
	f.Fuzz(func(t *testing.T, src string) {
		_, _ = idl4.Parse("fuzz.idl", src)
	})
}
