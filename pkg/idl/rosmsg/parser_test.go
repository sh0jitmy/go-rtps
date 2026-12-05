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

package rosmsg_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/shjtmy/go-rtps/pkg/idl/ast"
	"github.com/shjtmy/go-rtps/pkg/idl/rosmsg"
)

func TestParseROSMSG(t *testing.T) {
	t.Parallel()

	src := `
# @appendable
uint8 STATUS_OK=0
string<=64 sensor_id    # @key
float64 temperature 20.0
string<=128 auth_token  # @sensitive
uint8[<=32] raw_data
float32[3] accel
`
	f, err := rosmsg.Parse("Temperature.msg", "sensor_msgs", "", src)
	require.NoError(t, err)
	require.Len(t, f.Structs, 1)
	require.Len(t, f.Consts, 1)

	st := f.Structs[0]
	assert.Equal(t, "sensor_msgs::msg::dds_::Temperature_", st.DDSTypeName)
	assert.Equal(t, ast.ExtensibilityAppendable, st.Extensibility)
	require.Len(t, st.Fields, 5)
	assert.True(t, st.Fields[0].IsKey)
	assert.Equal(t, 64, st.Fields[0].Type.Bound)
	assert.True(t, st.Fields[2].IsSensitive)
	assert.Equal(t, ast.KindSequence, st.Fields[3].Type.Kind)
	assert.Equal(t, 32, st.Fields[3].Type.Bound)
	assert.Equal(t, ast.KindArray, st.Fields[4].Type.Kind)
	assert.Equal(t, 3, st.Fields[4].Type.ArrayLen)
}

func FuzzParseROSMSG(f *testing.F) {
	f.Add("string<=32 id # @key\nfloat64 val\n")
	f.Add("uint8[4] arr\nint32[] seq\n")
	f.Add("invalid")
	f.Fuzz(func(t *testing.T, src string) {
		_, _ = rosmsg.Parse("Fuzz.msg", "pkg", "", src)
	})
}
