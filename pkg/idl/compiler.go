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

// Package idl provides a unified compiler pipeline supporting both OMG IDL 4.2
// (including OpenDDS #pragma directives) and ROS 2 .msg files.
package idl

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/shjtmy/go-rtps/pkg/idl/ast"
	"github.com/shjtmy/go-rtps/pkg/idl/codegen"
	"github.com/shjtmy/go-rtps/pkg/idl/idl4"
	"github.com/shjtmy/go-rtps/pkg/idl/rosmsg"
	"github.com/shjtmy/go-rtps/pkg/idl/sem"
)

// Input represents a single schema file to compile.
type Input struct {
	Filename   string
	ROSPackage string // Optional ROS package name for .msg inputs (e.g. "sensor_msgs")
	Source     string
}

// Output holds the generated Go source and semantic/security diagnostics.
type Output struct {
	Code        []byte
	Result      *sem.Result
	Diagnostics []sem.Diagnostic
}

// Compile parses one or more .idl or .msg inputs, runs semantic & security linting,
// and generates Go 1.27 source code when no semantic errors exist.
func Compile(inputs []Input, opts codegen.Options) (*Output, error) {
	if len(inputs) == 0 {
		return nil, fmt.Errorf("idl: no input files provided")
	}

	files := make([]*ast.File, 0, len(inputs))
	for _, in := range inputs {
		ext := strings.ToLower(filepath.Ext(in.Filename))
		var (
			f   *ast.File
			err error
		)
		switch ext {
		case ".msg":
			f, err = rosmsg.Parse(in.Filename, in.ROSPackage, "", in.Source)
		case ".idl", "":
			f, err = idl4.Parse(in.Filename, in.Source)
		default:
			return nil, fmt.Errorf("idl: unsupported file extension %q for %s", ext, in.Filename)
		}
		if err != nil {
			return nil, err
		}
		files = append(files, f)
	}

	res := sem.Analyze(files...)
	out := &Output{
		Result:      res,
		Diagnostics: res.Diagnostics,
	}
	if res.HasErrors() {
		var msgs []string
		for _, d := range res.Diagnostics {
			if d.Severity == sem.SeverityError {
				msgs = append(msgs, d.String())
			}
		}
		return out, fmt.Errorf("idl semantic errors:\n%s", strings.Join(msgs, "\n"))
	}

	code, err := codegen.Generate(res, opts)
	if err != nil {
		return out, err
	}
	out.Code = code
	return out, nil
}
