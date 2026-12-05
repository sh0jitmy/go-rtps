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

// Package rosmsg implements a ROS 2 .msg parser producing the unified ast.File IR
// with ROS 2 / OpenDDS DDS type naming conventions (pkg::msg::dds_::Type_).
package rosmsg

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/shjtmy/go-rtps/pkg/idl/ast"
)

// Parse parses a ROS 2 .msg definition into an ast.File.
// pkgName specifies the ROS package name (e.g. "sensor_msgs"); if empty, it is inferred or omitted.
// msgName overrides the struct name; if empty, it is derived from filename without ".msg".
func Parse(filename, pkgName, msgName, src string) (*ast.File, error) {
	if msgName == "" {
		base := filepath.Base(filename)
		msgName = strings.TrimSuffix(base, filepath.Ext(base))
	}
	if msgName == "" {
		return nil, fmt.Errorf("rosmsg: cannot determine message name from %q", filename)
	}

	var modPath []string
	ddsTypeName := msgName
	if pkgName != "" {
		modPath = []string{pkgName, "msg"}
		ddsTypeName = fmt.Sprintf("%s::msg::dds_::%s_", pkgName, msgName)
	}

	st := &ast.Struct{
		Name:          msgName,
		ModulePath:    modPath,
		DDSTypeName:   ddsTypeName,
		IsTopic:       true,
		Extensibility: ast.ExtensibilityFinal,
		Pos:           ast.Pos{File: filename, Line: 1, Column: 1},
	}

	file := &ast.File{
		Path:    filename,
		Format:  ast.FormatROSMSG,
		Structs: []*ast.Struct{st},
	}

	lines := strings.Split(src, "\n")
	for idx, rawLine := range lines {
		lineNum := idx + 1
		pos := ast.Pos{File: filename, Line: lineNum, Column: 1}

		code, comment := splitComment(rawLine)
		code = strings.TrimSpace(code)

		// Struct-level comment directives (when no field code on line)
		if code == "" {
			applyStructDirectives(st, comment)
			continue
		}

		// Constant line: TYPE NAME=VALUE (ignore '<=' inside bounded types like string<=64 or uint8[<=32])
		if eqIdx := findConstAssign(code); eqIdx > 0 {
			lhs := strings.TrimSpace(code[:eqIdx])
			rhs := strings.TrimSpace(code[eqIdx+1:])
			parts := strings.Fields(lhs)
			if len(parts) != 2 {
				return nil, fmt.Errorf("rosmsg parse error at %s: invalid constant syntax %q", pos, code)
			}
			tr, err := parseROSType(parts[0], pos)
			if err != nil {
				return nil, err
			}
			file.Consts = append(file.Consts, &ast.Const{
				Name:       parts[1],
				ModulePath: modPath,
				Type:       tr,
				Value:      strings.Trim(rhs, `"'`),
				Pos:        pos,
			})
			continue
		}

		// Field line: TYPE NAME [DEFAULT]
		parts := strings.Fields(code)
		if len(parts) < 2 {
			return nil, fmt.Errorf("rosmsg parse error at %s: expected '<type> <name>', got %q", pos, code)
		}
		tr, err := parseROSType(parts[0], pos)
		if err != nil {
			return nil, err
		}
		defaultVal := ""
		if len(parts) > 2 {
			defaultVal = strings.Join(parts[2:], " ")
		}

		fld := &ast.Field{
			Name:       parts[1],
			Type:       tr,
			MemberID:   -1,
			DefaultVal: defaultVal,
			Pos:        pos,
		}
		applyFieldDirectives(fld, comment)
		st.Fields = append(st.Fields, fld)
	}

	return file, nil
}

func splitComment(line string) (string, string) {
	inSingle, inDouble := false, false
	for i := 0; i < len(line); i++ {
		switch line[i] {
		case '\'':
			if !inDouble {
				inSingle = !inSingle
			}
		case '"':
			if !inSingle {
				inDouble = !inDouble
			}
		case '#':
			if !inSingle && !inDouble {
				return line[:i], line[i+1:]
			}
		}
	}
	return line, ""
}

func findConstAssign(code string) int {
	depth := 0
	for i := 0; i < len(code); i++ {
		switch code[i] {
		case '[':
			depth++
		case ']':
			if depth > 0 {
				depth--
			}
		case '=':
			if depth == 0 && (i == 0 || code[i-1] != '<') {
				return i
			}
		}
	}
	return -1
}

func applyStructDirectives(st *ast.Struct, comment string) {
	lower := strings.ToLower(comment)
	if strings.Contains(lower, "@appendable") {
		st.Extensibility = ast.ExtensibilityAppendable
	}
	if strings.Contains(lower, "@mutable") {
		st.Extensibility = ast.ExtensibilityMutable
	}
	if strings.Contains(lower, "@final") {
		st.Extensibility = ast.ExtensibilityFinal
	}
}

func applyFieldDirectives(f *ast.Field, comment string) {
	lower := strings.ToLower(comment)
	if strings.Contains(lower, "@key") {
		f.IsKey = true
	}
	if strings.Contains(lower, "@sensitive") || strings.Contains(lower, "@redact") {
		f.IsSensitive = true
	}
	if strings.Contains(lower, "@optional") {
		f.IsOptional = true
	}
}

func parseROSType(raw string, pos ast.Pos) (ast.TypeRef, error) {
	// Check array/sequence suffix: T[], T[N], T[<=N]
	if lb := strings.LastIndexByte(raw, '['); lb >= 0 && strings.HasSuffix(raw, "]") {
		baseStr := raw[:lb]
		bracket := raw[lb+1 : len(raw)-1]
		elem, err := parseROSType(baseStr, pos)
		if err != nil {
			return ast.TypeRef{}, err
		}
		if bracket == "" {
			return ast.TypeRef{Kind: ast.KindSequence, Elem: &elem, Pos: pos}, nil
		}
		if strings.HasPrefix(bracket, "<=") {
			b, bErr := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(bracket, "<=")))
			if bErr != nil || b <= 0 {
				return ast.TypeRef{}, fmt.Errorf("rosmsg parse error at %s: invalid bounded sequence %q", pos, raw)
			}
			return ast.TypeRef{Kind: ast.KindSequence, Elem: &elem, Bound: b, Pos: pos}, nil
		}
		n, nErr := strconv.Atoi(strings.TrimSpace(bracket))
		if nErr != nil || n <= 0 {
			return ast.TypeRef{}, fmt.Errorf("rosmsg parse error at %s: invalid array length %q", pos, raw)
		}
		return ast.TypeRef{Kind: ast.KindArray, Elem: &elem, ArrayLen: n, Pos: pos}, nil
	}

	// Bounded string: string<=N or wstring<=N
	if strings.HasPrefix(raw, "string<=") || strings.HasPrefix(raw, "wstring<=") {
		idx := strings.Index(raw, "<=")
		b, err := strconv.Atoi(raw[idx+2:])
		if err != nil || b <= 0 {
			return ast.TypeRef{}, fmt.Errorf("rosmsg parse error at %s: invalid string bound %q", pos, raw)
		}
		return ast.TypeRef{Kind: ast.KindString, Bound: b, Pos: pos}, nil
	}

	switch raw {
	case "bool":
		return ast.TypeRef{Kind: ast.KindBool, Pos: pos}, nil
	case "byte", "char", "uint8":
		return ast.TypeRef{Kind: ast.KindUint8, Pos: pos}, nil
	case "int8":
		return ast.TypeRef{Kind: ast.KindInt8, Pos: pos}, nil
	case "int16":
		return ast.TypeRef{Kind: ast.KindInt16, Pos: pos}, nil
	case "uint16":
		return ast.TypeRef{Kind: ast.KindUint16, Pos: pos}, nil
	case "int32":
		return ast.TypeRef{Kind: ast.KindInt32, Pos: pos}, nil
	case "uint32":
		return ast.TypeRef{Kind: ast.KindUint32, Pos: pos}, nil
	case "int64":
		return ast.TypeRef{Kind: ast.KindInt64, Pos: pos}, nil
	case "uint64":
		return ast.TypeRef{Kind: ast.KindUint64, Pos: pos}, nil
	case "float32":
		return ast.TypeRef{Kind: ast.KindFloat32, Pos: pos}, nil
	case "float64":
		return ast.TypeRef{Kind: ast.KindFloat64, Pos: pos}, nil
	case "string", "wstring":
		return ast.TypeRef{Kind: ast.KindString, Pos: pos}, nil
	default:
		// Nested ROS message type: e.g. "std_msgs/Header" or "geometry_msgs/msg/Vector3"
		normalized := strings.ReplaceAll(raw, "/", "::")
		return ast.TypeRef{Kind: ast.KindNamed, Name: normalized, Pos: pos}, nil
	}
}
