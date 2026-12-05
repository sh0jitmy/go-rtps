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

// Package idl4 implements a Pure Go lexer and recursive-descent parser for
// OMG IDL 4.2 with OpenDDS #pragma compatibility.
package idl4

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"

	"github.com/shjtmy/go-rtps/pkg/idl/ast"
)

type tokenKind int

const (
	tokEOF tokenKind = iota
	tokIdent
	tokInt
	tokFloat
	tokString
	tokSymbol
	tokAt
	tokScope // ::
)

type token struct {
	kind tokenKind
	lit  string
	pos  ast.Pos
}

// Parse parses an OMG IDL 4.2 source string into a unified ast.File.
func Parse(filename, src string) (*ast.File, error) {
	file := &ast.File{
		Path:   filename,
		Format: ast.FormatIDL4,
	}
	tokens, err := lex(filename, src, file)
	if err != nil {
		return nil, err
	}
	p := &parser{
		filename: filename,
		lines:    strings.Split(src, "\n"),
		tokens:   tokens,
		file:     file,
	}
	if err := p.parseTopLevel(nil); err != nil {
		return nil, err
	}
	return file, nil
}

func lex(filename, src string, file *ast.File) ([]token, error) {
	var out []token
	line, col := 1, 1
	i := 0
	n := len(src)

	advance := func() byte {
		ch := src[i]
		i++
		if ch == '\n' {
			line++
			col = 1
		} else {
			col++
		}
		return ch
	}

	for i < n {
		ch := src[i]
		// Whitespace
		if ch == ' ' || ch == '\t' || ch == '\r' || ch == '\n' {
			advance()
			continue
		}
		// Line comment
		if ch == '/' && i+1 < n && src[i+1] == '/' {
			for i < n && src[i] != '\n' {
				advance()
			}
			continue
		}
		// Block comment
		if ch == '/' && i+1 < n && src[i+1] == '*' {
			startPos := ast.Pos{File: filename, Line: line, Column: col}
			advance()
			advance()
			closed := false
			for i+1 < n {
				if src[i] == '*' && src[i+1] == '/' {
					advance()
					advance()
					closed = true
					break
				}
				advance()
			}
			if !closed {
				return nil, fmt.Errorf("%s: unterminated block comment", startPos)
			}
			continue
		}
		// Preprocessor directives (#include, #pragma DCPS_DATA_TYPE / DCPS_DATA_KEY)
		if ch == '#' {
			startPos := ast.Pos{File: filename, Line: line, Column: col}
			start := i
			for i < n && src[i] != '\n' {
				advance()
			}
			directive := strings.TrimSpace(src[start:i])
			parseDirective(directive, startPos, file)
			continue
		}
		// Scope operator ::
		if ch == ':' && i+1 < n && src[i+1] == ':' {
			pos := ast.Pos{File: filename, Line: line, Column: col}
			advance()
			advance()
			out = append(out, token{kind: tokScope, lit: "::", pos: pos})
			continue
		}
		// Annotation marker @
		if ch == '@' {
			pos := ast.Pos{File: filename, Line: line, Column: col}
			advance()
			out = append(out, token{kind: tokAt, lit: "@", pos: pos})
			continue
		}
		// String literal
		if ch == '"' {
			pos := ast.Pos{File: filename, Line: line, Column: col}
			advance()
			var sb strings.Builder
			closed := false
			for i < n {
				c := advance()
				if c == '\\' && i < n {
					sb.WriteByte(advance())
					continue
				}
				if c == '"' {
					closed = true
					break
				}
				sb.WriteByte(c)
			}
			if !closed {
				return nil, fmt.Errorf("%s: unterminated string literal", pos)
			}
			out = append(out, token{kind: tokString, lit: sb.String(), pos: pos})
			continue
		}
		// Identifier
		if unicode.IsLetter(rune(ch)) || ch == '_' {
			pos := ast.Pos{File: filename, Line: line, Column: col}
			start := i
			for i < n && (unicode.IsLetter(rune(src[i])) || unicode.IsDigit(rune(src[i])) || src[i] == '_') {
				advance()
			}
			out = append(out, token{kind: tokIdent, lit: src[start:i], pos: pos})
			continue
		}
		// Number (including optional leading '-' when followed by digit)
		if unicode.IsDigit(rune(ch)) || (ch == '-' && i+1 < n && unicode.IsDigit(rune(src[i+1]))) {
			pos := ast.Pos{File: filename, Line: line, Column: col}
			start := i
			if ch == '-' {
				advance()
			}
			isFloat := false
			if i+1 < n && src[i] == '0' && (src[i+1] == 'x' || src[i+1] == 'X') {
				advance()
				advance()
				for i < n && isHexDigit(src[i]) {
					advance()
				}
			} else {
				for i < n && unicode.IsDigit(rune(src[i])) {
					advance()
				}
				if i < n && src[i] == '.' {
					isFloat = true
					advance()
					for i < n && unicode.IsDigit(rune(src[i])) {
						advance()
					}
				}
				if i < n && (src[i] == 'e' || src[i] == 'E') {
					isFloat = true
					advance()
					if i < n && (src[i] == '+' || src[i] == '-') {
						advance()
					}
					for i < n && unicode.IsDigit(rune(src[i])) {
						advance()
					}
				}
			}
			k := tokInt
			if isFloat {
				k = tokFloat
			}
			out = append(out, token{kind: k, lit: src[start:i], pos: pos})
			continue
		}
		// Punctuation symbols
		if strings.ContainsRune("{};,<>()[]=", rune(ch)) {
			pos := ast.Pos{File: filename, Line: line, Column: col}
			advance()
			out = append(out, token{kind: tokSymbol, lit: string(ch), pos: pos})
			continue
		}
		return nil, fmt.Errorf("%s:%d:%d: unexpected character %q", filename, line, col, ch)
	}

	out = append(out, token{kind: tokEOF, pos: ast.Pos{File: filename, Line: line, Column: col}})
	return out, nil
}

func isHexDigit(b byte) bool {
	return (b >= '0' && b <= '9') || (b >= 'a' && b <= 'f') || (b >= 'A' && b <= 'F')
}

func parseDirective(line string, pos ast.Pos, file *ast.File) {
	rest := strings.TrimSpace(strings.TrimPrefix(line, "#"))
	switch {
	case strings.HasPrefix(rest, "include"):
		inc := strings.TrimSpace(strings.TrimPrefix(rest, "include"))
		inc = strings.Trim(inc, `"<>`)
		if inc != "" {
			file.Includes = append(file.Includes, inc)
		}
	case strings.HasPrefix(rest, "pragma"):
		p := strings.TrimSpace(strings.TrimPrefix(rest, "pragma"))
		fields := strings.Fields(p)
		if len(fields) >= 2 && (fields[0] == "DCPS_DATA_TYPE" || fields[0] == "DCPS_DATA_KEY") {
			val := strings.TrimSpace(strings.TrimPrefix(p, fields[0]))
			val = strings.Trim(val, `"`)
			file.Pragmas = append(file.Pragmas, ast.Pragma{
				Kind:  fields[0],
				Value: val,
				Pos:   pos,
			})
		}
	}
}

type parser struct {
	filename string
	lines    []string
	tokens   []token
	pos      int
	file     *ast.File
}

func (p *parser) cur() token {
	if p.pos >= len(p.tokens) {
		return token{kind: tokEOF}
	}
	return p.tokens[p.pos]
}

func (p *parser) next() token {
	t := p.cur()
	if p.pos < len(p.tokens) {
		p.pos++
	}
	return t
}

func (p *parser) expectSymbol(sym string) error {
	t := p.cur()
	if t.kind != tokSymbol || t.lit != sym {
		return p.errAt(t.pos, fmt.Sprintf("expected %q, got %q", sym, t.lit))
	}
	p.next()
	return nil
}

func (p *parser) errAt(pos ast.Pos, msg string) error {
	var snippet string
	if pos.Line > 0 && pos.Line <= len(p.lines) {
		lineText := p.lines[pos.Line-1]
		caretPad := strings.Repeat(" ", max(0, pos.Column-1))
		snippet = fmt.Sprintf("\n  %d | %s\n    | %s^", pos.Line, lineText, caretPad)
	}
	return fmt.Errorf("idl4 parse error at %s: %s%s", pos, msg, snippet)
}

func (p *parser) parseTopLevel(mod *ast.Module) error {
	for p.cur().kind != tokEOF {
		if mod != nil && p.cur().kind == tokSymbol && p.cur().lit == "}" {
			return nil
		}
		anns, err := p.parseAnnotations()
		if err != nil {
			return err
		}
		t := p.cur()
		if t.kind != tokIdent {
			return p.errAt(t.pos, fmt.Sprintf("expected declaration keyword, got %q", t.lit))
		}
		switch t.lit {
		case "module":
			m, err := p.parseModule(mod)
			if err != nil {
				return err
			}
			if mod == nil {
				p.file.Modules = append(p.file.Modules, m)
			} else {
				mod.Modules = append(mod.Modules, m)
			}
		case "struct":
			s, err := p.parseStruct(anns, modulePathOf(mod))
			if err != nil {
				return err
			}
			if mod == nil {
				p.file.Structs = append(p.file.Structs, s)
			} else {
				mod.Structs = append(mod.Structs, s)
			}
		case "enum":
			e, err := p.parseEnum(modulePathOf(mod))
			if err != nil {
				return err
			}
			if mod == nil {
				p.file.Enums = append(p.file.Enums, e)
			} else {
				mod.Enums = append(mod.Enums, e)
			}
		case "typedef":
			td, err := p.parseTypedef(modulePathOf(mod))
			if err != nil {
				return err
			}
			if mod == nil {
				p.file.Typedefs = append(p.file.Typedefs, td)
			} else {
				mod.Typedefs = append(mod.Typedefs, td)
			}
		case "const":
			c, err := p.parseConst(modulePathOf(mod))
			if err != nil {
				return err
			}
			if mod == nil {
				p.file.Consts = append(p.file.Consts, c)
			} else {
				mod.Consts = append(mod.Consts, c)
			}
		default:
			return p.errAt(t.pos, fmt.Sprintf("unsupported or unknown keyword %q", t.lit))
		}
	}
	return nil
}

func modulePathOf(m *ast.Module) []string {
	if m == nil {
		return nil
	}
	return []string{m.Name}
}

func (p *parser) parseAnnotations() ([]ast.Annotation, error) {
	var anns []ast.Annotation
	for p.cur().kind == tokAt {
		atPos := p.next().pos
		name, err := p.parseScopedName()
		if err != nil {
			return nil, err
		}
		ann := ast.Annotation{
			Name:   name,
			Params: make(map[string]string),
			Pos:    atPos,
		}
		if p.cur().kind == tokSymbol && p.cur().lit == "(" {
			p.next()
			idx := 0
			for p.cur().kind != tokEOF && (p.cur().kind != tokSymbol || p.cur().lit != ")") {
				keyOrVal := p.next()
				if p.cur().kind == tokSymbol && p.cur().lit == "=" {
					p.next()
					val := p.next()
					ann.Params[keyOrVal.lit] = val.lit
				} else {
					ann.Params[fmt.Sprintf("_%d", idx)] = keyOrVal.lit
					ann.Params["value"] = keyOrVal.lit
				}
				idx++
				if p.cur().kind == tokSymbol && p.cur().lit == "," {
					p.next()
				}
			}
			if err := p.expectSymbol(")"); err != nil {
				return nil, err
			}
		}
		anns = append(anns, ann)
	}
	return anns, nil
}

func (p *parser) parseScopedName() (string, error) {
	var parts []string
	if p.cur().kind == tokScope {
		p.next()
	}
	t := p.cur()
	if t.kind != tokIdent {
		return "", p.errAt(t.pos, fmt.Sprintf("expected identifier, got %q", t.lit))
	}
	parts = append(parts, p.next().lit)
	for p.cur().kind == tokScope {
		p.next()
		t = p.cur()
		if t.kind != tokIdent {
			return "", p.errAt(t.pos, fmt.Sprintf("expected identifier after ::, got %q", t.lit))
		}
		parts = append(parts, p.next().lit)
	}
	return strings.Join(parts, "::"), nil
}

func (p *parser) parseModule(parent *ast.Module) (*ast.Module, error) {
	pos := p.next().pos // consume 'module'
	nameTok := p.cur()
	if nameTok.kind != tokIdent {
		return nil, p.errAt(nameTok.pos, "expected module name")
	}
	p.next()
	if err := p.expectSymbol("{"); err != nil {
		return nil, err
	}
	m := &ast.Module{Name: nameTok.lit, Pos: pos}
	if err := p.parseTopLevel(m); err != nil {
		return nil, err
	}
	if err := p.expectSymbol("}"); err != nil {
		return nil, err
	}
	if err := p.expectSymbol(";"); err != nil {
		return nil, err
	}
	// Prepend parent module names recursively when attaching structs/enums/consts/typedefs.
	prefix := []string{m.Name}
	if parent != nil {
		prefix = append([]string{parent.Name}, prefix...)
	}
	propagateModulePath(m, prefix[:len(prefix)-1])
	return m, nil
}

func propagateModulePath(m *ast.Module, ancestors []string) {
	full := append(append([]string(nil), ancestors...), m.Name)
	for _, s := range m.Structs {
		s.ModulePath = append([]string(nil), full...)
		s.DDSTypeName = strings.Join(append(append([]string(nil), full...), s.Name), "::")
	}
	for _, e := range m.Enums {
		e.ModulePath = append([]string(nil), full...)
	}
	for _, c := range m.Consts {
		c.ModulePath = append([]string(nil), full...)
	}
	for _, td := range m.Typedefs {
		td.ModulePath = append([]string(nil), full...)
	}
	for _, child := range m.Modules {
		propagateModulePath(child, full)
	}
}

func (p *parser) parseStruct(anns []ast.Annotation, modPath []string) (*ast.Struct, error) {
	pos := p.next().pos // consume 'struct'
	nameTok := p.cur()
	if nameTok.kind != tokIdent {
		return nil, p.errAt(nameTok.pos, "expected struct name")
	}
	p.next()
	if err := p.expectSymbol("{"); err != nil {
		return nil, err
	}
	st := &ast.Struct{
		Name:        nameTok.lit,
		ModulePath:  modPath,
		DDSTypeName: strings.Join(append(append([]string(nil), modPath...), nameTok.lit), "::"),
		Annotations: anns,
		Pos:         pos,
	}
	applyStructAnnotations(st, anns)

	for p.cur().kind != tokEOF && (p.cur().kind != tokSymbol || p.cur().lit != "}") {
		fAnns, err := p.parseAnnotations()
		if err != nil {
			return nil, err
		}
		ft, err := p.parseTypeRef()
		if err != nil {
			return nil, err
		}
		fNameTok := p.cur()
		if fNameTok.kind != tokIdent {
			return nil, p.errAt(fNameTok.pos, "expected field name")
		}
		p.next()
		// Optional array dimension: T field[N]
		if p.cur().kind == tokSymbol && p.cur().lit == "[" {
			p.next()
			dimTok := p.cur()
			if dimTok.kind != tokInt {
				return nil, p.errAt(dimTok.pos, "expected integer array bound")
			}
			p.next()
			arrLen, err := strconv.Atoi(dimTok.lit)
			if err != nil || arrLen <= 0 {
				return nil, p.errAt(dimTok.pos, "invalid array length")
			}
			if err := p.expectSymbol("]"); err != nil {
				return nil, err
			}
			elem := ft
			ft = ast.TypeRef{
				Kind:     ast.KindArray,
				Elem:     &elem,
				ArrayLen: arrLen,
				Pos:      ft.Pos,
			}
		}
		if err := p.expectSymbol(";"); err != nil {
			return nil, err
		}
		fld := &ast.Field{
			Name:        fNameTok.lit,
			Type:        ft,
			MemberID:    -1,
			Annotations: fAnns,
			Pos:         fNameTok.pos,
		}
		if err := applyFieldAnnotations(fld, fAnns); err != nil {
			return nil, p.errAt(fNameTok.pos, err.Error())
		}
		st.Fields = append(st.Fields, fld)
	}
	if err := p.expectSymbol("}"); err != nil {
		return nil, err
	}
	if err := p.expectSymbol(";"); err != nil {
		return nil, err
	}
	return st, nil
}

func applyStructAnnotations(st *ast.Struct, anns []ast.Annotation) {
	for _, a := range anns {
		switch strings.ToLower(a.Name) {
		case "topic":
			st.IsTopic = true
		case "final":
			st.Extensibility = ast.ExtensibilityFinal
		case "appendable":
			st.Extensibility = ast.ExtensibilityAppendable
		case "mutable":
			st.Extensibility = ast.ExtensibilityMutable
		case "extensibility":
			switch strings.ToUpper(a.Params["value"]) {
			case "FINAL":
				st.Extensibility = ast.ExtensibilityFinal
			case "APPENDABLE":
				st.Extensibility = ast.ExtensibilityAppendable
			case "MUTABLE":
				st.Extensibility = ast.ExtensibilityMutable
			}
		case "opendds::data_representation", "data_representation":
			st.DataRepresentation = strings.ToUpper(a.Params["value"])
		}
	}
}

func applyFieldAnnotations(f *ast.Field, anns []ast.Annotation) error {
	for _, a := range anns {
		switch strings.ToLower(a.Name) {
		case "key":
			f.IsKey = true
		case "optional":
			f.IsOptional = true
		case "sensitive", "redact":
			f.IsSensitive = true
		case "id":
			raw, ok := a.Params["value"]
			if !ok {
				return fmt.Errorf("@id requires an integer parameter")
			}
			id, err := strconv.Atoi(raw)
			if err != nil || id < 0 {
				return fmt.Errorf("invalid @id value %q", raw)
			}
			f.MemberID = id
		}
	}
	return nil
}

func (p *parser) parseEnum(modPath []string) (*ast.Enum, error) {
	pos := p.next().pos // consume 'enum'
	nameTok := p.cur()
	if nameTok.kind != tokIdent {
		return nil, p.errAt(nameTok.pos, "expected enum name")
	}
	p.next()
	if err := p.expectSymbol("{"); err != nil {
		return nil, err
	}
	en := &ast.Enum{
		Name:       nameTok.lit,
		ModulePath: modPath,
		Pos:        pos,
	}
	var nextVal int32
	for p.cur().kind != tokEOF && (p.cur().kind != tokSymbol || p.cur().lit != "}") {
		valTok := p.cur()
		if valTok.kind != tokIdent {
			return nil, p.errAt(valTok.pos, "expected enum value identifier")
		}
		p.next()
		ev := ast.EnumValue{Name: valTok.lit, Value: nextVal, Pos: valTok.pos}
		if p.cur().kind == tokSymbol && p.cur().lit == "=" {
			p.next()
			numTok := p.cur()
			if numTok.kind != tokInt {
				return nil, p.errAt(numTok.pos, "expected integer enum value")
			}
			p.next()
			parsed, err := strconv.ParseInt(numTok.lit, 0, 32)
			if err != nil {
				return nil, p.errAt(numTok.pos, "invalid int32 enum value")
			}
			ev.Value = int32(parsed)
			ev.HasValue = true
			nextVal = ev.Value
		}
		nextVal++
		en.Values = append(en.Values, ev)
		if p.cur().kind == tokSymbol && p.cur().lit == "," {
			p.next()
		}
	}
	if err := p.expectSymbol("}"); err != nil {
		return nil, err
	}
	if err := p.expectSymbol(";"); err != nil {
		return nil, err
	}
	return en, nil
}

func (p *parser) parseTypedef(modPath []string) (*ast.Typedef, error) {
	pos := p.next().pos // consume 'typedef'
	target, err := p.parseTypeRef()
	if err != nil {
		return nil, err
	}
	nameTok := p.cur()
	if nameTok.kind != tokIdent {
		return nil, p.errAt(nameTok.pos, "expected typedef alias name")
	}
	p.next()
	if err := p.expectSymbol(";"); err != nil {
		return nil, err
	}
	return &ast.Typedef{
		Name:       nameTok.lit,
		ModulePath: modPath,
		Target:     target,
		Pos:        pos,
	}, nil
}

func (p *parser) parseConst(modPath []string) (*ast.Const, error) {
	pos := p.next().pos // consume 'const'
	ct, err := p.parseTypeRef()
	if err != nil {
		return nil, err
	}
	nameTok := p.cur()
	if nameTok.kind != tokIdent {
		return nil, p.errAt(nameTok.pos, "expected const name")
	}
	p.next()
	if err := p.expectSymbol("="); err != nil {
		return nil, err
	}
	valTok := p.next()
	if err := p.expectSymbol(";"); err != nil {
		return nil, err
	}
	return &ast.Const{
		Name:       nameTok.lit,
		ModulePath: modPath,
		Type:       ct,
		Value:      valTok.lit,
		Pos:        pos,
	}, nil
}

func (p *parser) parseTypeRef() (ast.TypeRef, error) {
	t := p.cur()
	if t.kind != tokIdent && t.kind != tokScope {
		return ast.TypeRef{}, p.errAt(t.pos, fmt.Sprintf("expected type name, got %q", t.lit))
	}

	if t.kind == tokIdent {
		switch t.lit {
		case "boolean", "bool":
			p.next()
			return ast.TypeRef{Kind: ast.KindBool, Pos: t.pos}, nil
		case "octet", "uint8", "char":
			p.next()
			return ast.TypeRef{Kind: ast.KindUint8, Pos: t.pos}, nil
		case "int8":
			p.next()
			return ast.TypeRef{Kind: ast.KindInt8, Pos: t.pos}, nil
		case "short", "int16":
			p.next()
			return ast.TypeRef{Kind: ast.KindInt16, Pos: t.pos}, nil
		case "uint16":
			p.next()
			return ast.TypeRef{Kind: ast.KindUint16, Pos: t.pos}, nil
		case "int32":
			p.next()
			return ast.TypeRef{Kind: ast.KindInt32, Pos: t.pos}, nil
		case "uint32":
			p.next()
			return ast.TypeRef{Kind: ast.KindUint32, Pos: t.pos}, nil
		case "int64":
			p.next()
			return ast.TypeRef{Kind: ast.KindInt64, Pos: t.pos}, nil
		case "uint64":
			p.next()
			return ast.TypeRef{Kind: ast.KindUint64, Pos: t.pos}, nil
		case "float":
			p.next()
			return ast.TypeRef{Kind: ast.KindFloat32, Pos: t.pos}, nil
		case "double":
			p.next()
			return ast.TypeRef{Kind: ast.KindFloat64, Pos: t.pos}, nil
		case "long":
			p.next()
			if p.cur().kind == tokIdent && p.cur().lit == "long" {
				p.next()
				return ast.TypeRef{Kind: ast.KindInt64, Pos: t.pos}, nil
			}
			if p.cur().kind == tokIdent && p.cur().lit == "double" {
				p.next()
				return ast.TypeRef{Kind: ast.KindFloat64, Pos: t.pos}, nil
			}
			return ast.TypeRef{Kind: ast.KindInt32, Pos: t.pos}, nil
		case "unsigned":
			p.next()
			next := p.cur()
			if next.kind != tokIdent {
				return ast.TypeRef{}, p.errAt(next.pos, "expected short or long after unsigned")
			}
			p.next()
			switch next.lit {
			case "short":
				return ast.TypeRef{Kind: ast.KindUint16, Pos: t.pos}, nil
			case "long":
				if p.cur().kind == tokIdent && p.cur().lit == "long" {
					p.next()
					return ast.TypeRef{Kind: ast.KindUint64, Pos: t.pos}, nil
				}
				return ast.TypeRef{Kind: ast.KindUint32, Pos: t.pos}, nil
			default:
				return ast.TypeRef{}, p.errAt(next.pos, fmt.Sprintf("unexpected unsigned %q", next.lit))
			}
		case "string", "wstring":
			p.next()
			bound := 0
			if p.cur().kind == tokSymbol && p.cur().lit == "<" {
				p.next()
				bTok := p.cur()
				if bTok.kind != tokInt {
					return ast.TypeRef{}, p.errAt(bTok.pos, "expected integer string bound")
				}
				p.next()
				var err error
				bound, err = strconv.Atoi(bTok.lit)
				if err != nil || bound <= 0 {
					return ast.TypeRef{}, p.errAt(bTok.pos, "invalid string bound")
				}
				if err := p.expectSymbol(">"); err != nil {
					return ast.TypeRef{}, err
				}
			}
			return ast.TypeRef{Kind: ast.KindString, Bound: bound, Pos: t.pos}, nil
		case "sequence":
			p.next()
			if err := p.expectSymbol("<"); err != nil {
				return ast.TypeRef{}, err
			}
			elem, err := p.parseTypeRef()
			if err != nil {
				return ast.TypeRef{}, err
			}
			bound := 0
			if p.cur().kind == tokSymbol && p.cur().lit == "," {
				p.next()
				bTok := p.cur()
				if bTok.kind != tokInt {
					return ast.TypeRef{}, p.errAt(bTok.pos, "expected integer sequence bound")
				}
				p.next()
				bound, err = strconv.Atoi(bTok.lit)
				if err != nil || bound <= 0 {
					return ast.TypeRef{}, p.errAt(bTok.pos, "invalid sequence bound")
				}
			}
			if err := p.expectSymbol(">"); err != nil {
				return ast.TypeRef{}, err
			}
			return ast.TypeRef{
				Kind:  ast.KindSequence,
				Elem:  &elem,
				Bound: bound,
				Pos:   t.pos,
			}, nil
		}
	}

	name, err := p.parseScopedName()
	if err != nil {
		return ast.TypeRef{}, err
	}
	return ast.TypeRef{Kind: ast.KindNamed, Name: name, Pos: t.pos}, nil
}
