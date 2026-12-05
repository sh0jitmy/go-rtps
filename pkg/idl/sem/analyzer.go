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

// Package sem performs semantic analysis, OpenDDS pragma binding, and
// security/interoperability linting over unified IDL/MSG ASTs.
package sem

import (
	"fmt"
	"strings"

	"github.com/shjtmy/go-rtps/pkg/idl/ast"
)

// Severity classifies semantic diagnostic messages.
type Severity string

const (
	SeverityError   Severity = "error"
	SeverityWarning Severity = "warning"
)

// Diagnostic represents a compiler error or security/interop lint finding.
type Diagnostic struct {
	Code        string
	Severity    Severity
	Pos         ast.Pos
	Message     string
	Remediation string
}

// String renders the diagnostic in a developer-friendly format.
func (d Diagnostic) String() string {
	base := fmt.Sprintf("%s[%s] at %s: %s", d.Severity, d.Code, d.Pos, d.Message)
	if d.Remediation != "" {
		base += fmt.Sprintf(" (hint: %s)", d.Remediation)
	}
	return base
}

// Result holds all collected structs, enums, consts, and diagnostics.
type Result struct {
	Structs     []*ast.Struct
	Enums       []*ast.Enum
	Consts      []*ast.Const
	Typedefs    map[string]*ast.Typedef
	Diagnostics []Diagnostic
}

// HasErrors reports whether any SeverityError diagnostic was emitted.
func (r *Result) HasErrors() bool {
	for _, d := range r.Diagnostics {
		if d.Severity == SeverityError {
			return true
		}
	}
	return false
}

var sensitiveFieldTokens = []string{
	"password", "passwd", "secret", "token", "apikey", "api_key",
	"credential", "private_key", "privkey", "ssn", "auth_key",
}

// Analyze validates one or more parsed files, applies OpenDDS pragmas, resolves types,
// and emits security/interoperability lint warnings.
func Analyze(files ...*ast.File) *Result {
	res := &Result{
		Typedefs: make(map[string]*ast.Typedef),
	}

	structByName := make(map[string]*ast.Struct)
	enumByName := make(map[string]*ast.Enum)
	var allPragmas []ast.Pragma

	collectModule := func(collect func(*ast.Module)) {}
	_ = collectModule

	var walkModule func(m *ast.Module)
	walkModule = func(m *ast.Module) {
		for _, s := range m.Structs {
			res.Structs = append(res.Structs, s)
			registerStruct(structByName, s)
		}
		for _, e := range m.Enums {
			res.Enums = append(res.Enums, e)
			registerEnum(enumByName, e)
		}
		res.Consts = append(res.Consts, m.Consts...)
		for _, td := range m.Typedefs {
			registerTypedef(res.Typedefs, td)
		}
		for _, child := range m.Modules {
			walkModule(child)
		}
	}

	for _, f := range files {
		allPragmas = append(allPragmas, f.Pragmas...)
		for _, s := range f.Structs {
			res.Structs = append(res.Structs, s)
			registerStruct(structByName, s)
		}
		for _, e := range f.Enums {
			res.Enums = append(res.Enums, e)
			registerEnum(enumByName, e)
		}
		res.Consts = append(res.Consts, f.Consts...)
		for _, td := range f.Typedefs {
			registerTypedef(res.Typedefs, td)
		}
		for _, m := range f.Modules {
			walkModule(m)
		}
	}

	// Apply OpenDDS #pragma DCPS_DATA_TYPE and DCPS_DATA_KEY directives.
	for _, pr := range allPragmas {
		switch pr.Kind {
		case "DCPS_DATA_TYPE":
			if st, ok := structByName[pr.Value]; ok {
				st.IsTopic = true
			} else {
				res.Diagnostics = append(res.Diagnostics, Diagnostic{
					Code:        "IDL0101",
					Severity:    SeverityWarning,
					Pos:         pr.Pos,
					Message:     fmt.Sprintf("#pragma DCPS_DATA_TYPE target %q not found", pr.Value),
					Remediation: "verify the module-qualified struct name matches the pragma",
				})
			}
		case "DCPS_DATA_KEY":
			parts := strings.Fields(pr.Value)
			if len(parts) == 2 {
				if st, ok := structByName[parts[0]]; ok {
					found := false
					for _, fld := range st.Fields {
						if fld.Name == parts[1] {
							fld.IsKey = true
							found = true
							break
						}
					}
					if !found {
						res.Diagnostics = append(res.Diagnostics, Diagnostic{
							Code:     "IDL0102",
							Severity: SeverityError,
							Pos:      pr.Pos,
							Message:  fmt.Sprintf("#pragma DCPS_DATA_KEY field %q not found on %q", parts[1], parts[0]),
						})
					}
				}
			}
		}
	}

	knownNames := make([]string, 0, len(structByName)+len(enumByName)+len(res.Typedefs))
	for k := range structByName {
		knownNames = append(knownNames, k)
	}
	for k := range enumByName {
		knownNames = append(knownNames, k)
	}
	for k := range res.Typedefs {
		knownNames = append(knownNames, k)
	}

	// Validate fields, duplicate member IDs, type resolution, and security/interop lints.
	for _, st := range res.Structs {
		seenFields := make(map[string]bool)
		seenIDs := make(map[int]string)

		if st.IsTopic && st.Extensibility == ast.ExtensibilityUnspecified {
			res.Diagnostics = append(res.Diagnostics, Diagnostic{
				Code:        "IDL-INTEROP001",
				Severity:    SeverityWarning,
				Pos:         st.Pos,
				Message:     fmt.Sprintf("topic struct %q does not declare @final/@appendable/@mutable", st.Name),
				Remediation: "add @final or @appendable for deterministic OpenDDS XCDR2 interoperability",
			})
		}

		for _, fld := range st.Fields {
			if seenFields[fld.Name] {
				res.Diagnostics = append(res.Diagnostics, Diagnostic{
					Code:     "IDL0201",
					Severity: SeverityError,
					Pos:      fld.Pos,
					Message:  fmt.Sprintf("duplicate field %q in struct %q", fld.Name, st.Name),
				})
			}
			seenFields[fld.Name] = true

			if fld.MemberID >= 0 {
				if prev, dup := seenIDs[fld.MemberID]; dup {
					res.Diagnostics = append(res.Diagnostics, Diagnostic{
						Code:     "IDL0202",
						Severity: SeverityError,
						Pos:      fld.Pos,
						Message:  fmt.Sprintf("duplicate @id(%d) on field %q (already used by %q)", fld.MemberID, fld.Name, prev),
					})
				}
				seenIDs[fld.MemberID] = fld.Name
			}

			// Resolve typedefs and verify named references.
			fld.Type = resolveTypedef(fld.Type, res.Typedefs, 0)
			checkTypeRef(fld.Type, st.ModulePath, structByName, enumByName, res.Typedefs, knownNames, res)

			// Security lint: unbounded string / sequence DoS risk.
			if fld.Type.Kind == ast.KindString && fld.Type.Bound == 0 {
				res.Diagnostics = append(res.Diagnostics, Diagnostic{
					Code:        "IDL-SEC001",
					Severity:    SeverityWarning,
					Pos:         fld.Pos,
					Message:     fmt.Sprintf("unbounded string field %q in %q increases DoS/OOM surface", fld.Name, st.Name),
					Remediation: "use string<N> (or string<=N in .msg) to enforce a schema bound",
				})
			}
			if fld.Type.Kind == ast.KindSequence && fld.Type.Bound == 0 {
				res.Diagnostics = append(res.Diagnostics, Diagnostic{
					Code:        "IDL-SEC001",
					Severity:    SeverityWarning,
					Pos:         fld.Pos,
					Message:     fmt.Sprintf("unbounded sequence field %q in %q increases DoS/OOM surface", fld.Name, st.Name),
					Remediation: "use sequence<T, N> (or T[<=N] in .msg) to enforce an upper bound",
				})
			}

			// Security lint: likely sensitive field name without @sensitive.
			if !fld.IsSensitive && looksSensitive(fld.Name) {
				res.Diagnostics = append(res.Diagnostics, Diagnostic{
					Code:        "IDL-SEC002",
					Severity:    SeverityWarning,
					Pos:         fld.Pos,
					Message:     fmt.Sprintf("field %q in %q looks sensitive but lacks @sensitive annotation", fld.Name, st.Name),
					Remediation: "annotate with @sensitive (or '# @sensitive' in .msg) to auto-redact in logs and rtpsctl",
				})
			}
		}
	}

	return res
}

func registerStruct(m map[string]*ast.Struct, s *ast.Struct) {
	m[s.Name] = s
	if len(s.ModulePath) > 0 {
		m[strings.Join(append(append([]string(nil), s.ModulePath...), s.Name), "::")] = s
	}
}

func registerEnum(m map[string]*ast.Enum, e *ast.Enum) {
	m[e.Name] = e
	if len(e.ModulePath) > 0 {
		m[strings.Join(append(append([]string(nil), e.ModulePath...), e.Name), "::")] = e
	}
}

func registerTypedef(m map[string]*ast.Typedef, td *ast.Typedef) {
	m[td.Name] = td
	if len(td.ModulePath) > 0 {
		m[strings.Join(append(append([]string(nil), td.ModulePath...), td.Name), "::")] = td
	}
}

func resolveTypedef(tr ast.TypeRef, tds map[string]*ast.Typedef, depth int) ast.TypeRef {
	if depth > 16 {
		return tr
	}
	if tr.Kind == ast.KindNamed {
		if td, ok := tds[tr.Name]; ok {
			return resolveTypedef(td.Target, tds, depth+1)
		}
	}
	if tr.Elem != nil {
		e := resolveTypedef(*tr.Elem, tds, depth+1)
		tr.Elem = &e
	}
	return tr
}

func checkTypeRef(
	tr ast.TypeRef,
	modPath []string,
	structs map[string]*ast.Struct,
	enums map[string]*ast.Enum,
	tds map[string]*ast.Typedef,
	known []string,
	res *Result,
) {
	if tr.Elem != nil {
		checkTypeRef(*tr.Elem, modPath, structs, enums, tds, known, res)
		return
	}
	if tr.Kind != ast.KindNamed {
		return
	}
	candidates := []string{tr.Name}
	if len(modPath) > 0 {
		candidates = append(candidates, strings.Join(append(append([]string(nil), modPath...), tr.Name), "::"))
	}
	for _, c := range candidates {
		if _, ok := structs[c]; ok {
			return
		}
		if _, ok := enums[c]; ok {
			return
		}
		if _, ok := tds[c]; ok {
			return
		}
	}

	hint := "check spelling or include the file defining this type"
	if suggestion := closestMatch(tr.Name, known); suggestion != "" {
		hint = fmt.Sprintf("did you mean %q?", suggestion)
	}
	res.Diagnostics = append(res.Diagnostics, Diagnostic{
		Code:        "IDL0204",
		Severity:    SeverityError,
		Pos:         tr.Pos,
		Message:     fmt.Sprintf("unknown type %q", tr.Name),
		Remediation: hint,
	})
}

func looksSensitive(name string) bool {
	lower := strings.ToLower(name)
	for _, tok := range sensitiveFieldTokens {
		if strings.Contains(lower, tok) {
			return true
		}
	}
	return false
}

func closestMatch(target string, candidates []string) string {
	best := ""
	bestDist := 3
	for _, c := range candidates {
		d := levenshtein(strings.ToLower(target), strings.ToLower(c))
		if d < bestDist {
			bestDist = d
			best = c
		}
	}
	return best
}

func levenshtein(a, b string) int {
	la, lb := len(a), len(b)
	if la == 0 {
		return lb
	}
	if lb == 0 {
		return la
	}
	prev := make([]int, lb+1)
	curr := make([]int, lb+1)
	for j := 0; j <= lb; j++ {
		prev[j] = j
	}
	for i := 1; i <= la; i++ {
		curr[0] = i
		for j := 1; j <= lb; j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			curr[j] = min(prev[j]+1, curr[j-1]+1, prev[j-1]+cost)
		}
		prev, curr = curr, prev
	}
	return prev[lb]
}
