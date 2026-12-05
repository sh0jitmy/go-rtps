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

package idl_test

import (
	"go/parser"
	"go/token"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/shjtmy/go-rtps/pkg/idl"
	"github.com/shjtmy/go-rtps/pkg/idl/codegen"
	"github.com/shjtmy/go-rtps/pkg/idl/sem"
)

func TestCompileIDL4GeneratesValidGoAndRedactsSensitive(t *testing.T) {
	t.Parallel()

	src := `
#pragma DCPS_DATA_TYPE "robotics::SensorReading"
#pragma DCPS_DATA_KEY "robotics::SensorReading sensor_id"

module robotics {
  enum Mode { AUTO, MANUAL };

  @appendable
  struct SensorReading {
    string<64> sensor_id;
    double value;
    @sensitive string<128> operator_token;
    @optional float battery;
    Mode mode;
    sequence<uint8, 64> raw;
  };
};
`
	out, err := idl.Compile([]idl.Input{{Filename: "sensor.idl", Source: src}}, codegen.Options{
		PackageName:   "sensor",
		IncludeHeader: true,
	})
	require.NoError(t, err)
	assert.Empty(t, out.Diagnostics)

	code := string(out.Code)
	assert.Contains(t, code, `return "robotics::SensorReading"`)
	assert.Contains(t, code, `"[REDACTED]"`)
	assert.Contains(t, code, `func (m *SensorReading) KeyHash()`)
	assert.Contains(t, code, `BeginDelimited()`)

	// Ensure generated Go code parses cleanly as valid Go.
	fset := token.NewFileSet()
	_, parseErr := parser.ParseFile(fset, "sensor_rtps.go", out.Code, parser.AllErrors)
	require.NoError(t, parseErr)
}

func TestCompileROSMSGAndSecurityLints(t *testing.T) {
	t.Parallel()

	src := `
string unbounded_name
string api_secret
uint8[] unbounded_bytes
`
	out, err := idl.Compile([]idl.Input{{
		Filename:   "Alert.msg",
		ROSPackage: "fleet_msgs",
		Source:     src,
	}}, codegen.Options{PackageName: "fleet"})
	require.NoError(t, err)

	var codes []string
	for _, d := range out.Diagnostics {
		codes = append(codes, d.Code)
	}
	assert.Contains(t, codes, "IDL-SEC001")
	assert.Contains(t, codes, "IDL-SEC002")
	assert.Contains(t, string(out.Code), `fleet_msgs::msg::dds_::Alert_`)
}

func TestCompileAllPrimitivesAndNestedStruct(t *testing.T) {
	t.Parallel()

	src := `
@final
struct Header {
  uint32 seq;
  int64 stamp_ns;
};

@topic @final
struct AllTypes {
  Header hdr;
  boolean b;
  int8 i8;
  uint8 u8;
  short i16;
  unsigned short u16;
  long i32;
  unsigned long u32;
  long long i64;
  unsigned long long u64;
  float f32;
  double f64;
  string<32> s;
  sequence<long, 16> nums;
  double vec[3];
};
`
	out, err := idl.Compile([]idl.Input{{Filename: "all.idl", Source: src}}, codegen.Options{
		PackageName:   "alltypes",
		IncludeHeader: true,
	})
	require.NoError(t, err)
	assert.Empty(t, out.Diagnostics)

	fset := token.NewFileSet()
	_, parseErr := parser.ParseFile(fset, "all_rtps.go", out.Code, parser.AllErrors)
	require.NoError(t, parseErr)
}

func TestCompileDetectsUnknownTypeWithSuggestion(t *testing.T) {
	t.Parallel()

	src := `
enum HealthStatus { OK, BAD };
@topic @final
struct Report {
  HelthStatus status;
};
`
	out, err := idl.Compile([]idl.Input{{Filename: "report.idl", Source: src}}, codegen.Options{PackageName: "rep"})
	require.Error(t, err)
	require.NotNil(t, out)
	var found bool
	for _, d := range out.Diagnostics {
		if d.Code == "IDL0204" && d.Severity == sem.SeverityError {
			found = true
			assert.Contains(t, d.Remediation, "HealthStatus")
		}
	}
	assert.True(t, found)
}
