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

// Package ast defines the unified intermediate representation shared by
// the OMG IDL 4.2 parser and the ROS 2 .msg parser.
package ast

import "fmt"

// SourceFormat identifies the source schema language.
type SourceFormat string

const (
	FormatIDL4   SourceFormat = "idl4"
	FormatROSMSG SourceFormat = "rosmsg"
)

// Pos represents a source location for diagnostics.
type Pos struct {
	File   string
	Line   int
	Column int
}

// String formats Pos as file:line:col.
func (p Pos) String() string {
	if p.File == "" {
		return fmt.Sprintf("%d:%d", p.Line, p.Column)
	}
	return fmt.Sprintf("%s:%d:%d", p.File, p.Line, p.Column)
}

// Extensibility defines OMG XTypes extensibility for structs.
type Extensibility string

const (
	ExtensibilityUnspecified Extensibility = ""
	ExtensibilityFinal       Extensibility = "FINAL"
	ExtensibilityAppendable  Extensibility = "APPENDABLE"
	ExtensibilityMutable     Extensibility = "MUTABLE"
)

// TypeKind categorizes an IDL / ROS .msg type reference.
type TypeKind int

const (
	KindBool TypeKind = iota + 1
	KindInt8
	KindUint8
	KindInt16
	KindUint16
	KindInt32
	KindUint32
	KindInt64
	KindUint64
	KindFloat32
	KindFloat64
	KindString
	KindSequence
	KindArray
	KindNamed
)

// TypeRef represents a field, constant, or typedef type.
type TypeRef struct {
	Kind     TypeKind
	Name     string   // For KindNamed (may be module-qualified e.g. "std_msgs::Header")
	Elem     *TypeRef // For KindSequence / KindArray
	Bound    int      // >0 for bounded string<N> or sequence<T, N>
	ArrayLen int      // >0 for fixed array T[N]
	Pos      Pos
}

// Annotation represents an IDL 4.2 @annotation or .msg directive.
type Annotation struct {
	Name   string
	Params map[string]string
	Pos    Pos
}

// Pragma captures OpenDDS legacy directives (#pragma DCPS_DATA_TYPE / DCPS_DATA_KEY).
type Pragma struct {
	Kind  string // "DCPS_DATA_TYPE" or "DCPS_DATA_KEY"
	Value string
	Pos   Pos
}

// File is the root AST node for a single .idl or .msg source file.
type File struct {
	Path     string
	Format   SourceFormat
	Includes []string
	Pragmas  []Pragma
	Modules  []*Module
	Structs  []*Struct
	Enums    []*Enum
	Consts   []*Const
	Typedefs []*Typedef
}

// Module groups nested declarations (IDL module or ROS package namespace).
type Module struct {
	Name     string
	Pos      Pos
	Modules  []*Module
	Structs  []*Struct
	Enums    []*Enum
	Consts   []*Const
	Typedefs []*Typedef
}

// Struct represents a DDS/RTPS data structure.
type Struct struct {
	Name               string
	ModulePath         []string // Enclosing module hierarchy
	DDSTypeName        string   // Canonical DDS type name (e.g. "robotics::Temperature" or "pkg::msg::dds_::Temp_")
	IsTopic            bool
	Extensibility      Extensibility
	DataRepresentation string // Optional OpenDDS representation hint ("XCDR1" or "XCDR2")
	Annotations        []Annotation
	Fields             []*Field
	Pos                Pos
}

// Field is a single member of a Struct.
type Field struct {
	Name        string
	Type        TypeRef
	IsKey       bool
	IsOptional  bool
	IsSensitive bool // Auto-redacted in logs, traces, and rtpsctl output
	MemberID    int  // -1 if unspecified
	DefaultVal  string
	Annotations []Annotation
	Pos         Pos
}

// Enum represents an enumerated type.
type Enum struct {
	Name       string
	ModulePath []string
	Values     []EnumValue
	Pos        Pos
}

// EnumValue is a single enumerator constant.
type EnumValue struct {
	Name     string
	Value    int32
	HasValue bool
	Pos      Pos
}

// Const represents a constant declaration.
type Const struct {
	Name       string
	ModulePath []string
	Type       TypeRef
	Value      string
	Pos        Pos
}

// Typedef represents a type alias.
type Typedef struct {
	Name       string
	ModulePath []string
	Target     TypeRef
	Pos        Pos
}
