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

// Command rtps-idl compiles OMG IDL 4.2 (with OpenDDS #pragma support) and
// ROS 2 .msg files into zero-reflection Go 1.27 XCDR1/XCDR2 types.
package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/shjtmy/go-rtps/internal/version"
	"github.com/shjtmy/go-rtps/pkg/idl"
	"github.com/shjtmy/go-rtps/pkg/idl/codegen"
	"github.com/shjtmy/go-rtps/pkg/idl/sem"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("rtps-idl", flag.ContinueOnError)
	fs.SetOutput(stderr)

	inFlag := fs.String("in", "", "comma-separated input .idl or .msg files")
	outFlag := fs.String("out", "", "output .go file path (defaults to stdout when empty)")
	pkgFlag := fs.String("pkg", "gen", "Go package name for generated code")
	rosPkgFlag := fs.String("ros-pkg", "", "ROS 2 package name for .msg inputs (e.g. sensor_msgs)")
	headerFlag := fs.Bool("header", true, "include Apache-2.0 license header")
	checkOnly := fs.Bool("check", false, "validate schemas and security/interop lints without writing output")
	strictLint := fs.Bool("strict-lint", false, "treat security/interop warnings as non-zero exit errors")
	showVer := fs.Bool("version", false, "print version information")

	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *showVer {
		_, _ = fmt.Fprintf(stdout, "rtps-idl %s (commit=%s, date=%s)\n", version.Version, version.Commit, version.Date)
		return 0
	}

	var paths []string
	if *inFlag != "" {
		for _, p := range strings.Split(*inFlag, ",") {
			if trimmed := strings.TrimSpace(p); trimmed != "" {
				paths = append(paths, trimmed)
			}
		}
	}
	paths = append(paths, fs.Args()...)
	if len(paths) == 0 {
		_, _ = fmt.Fprintln(stderr, "usage: rtps-idl [--in a.idl,b.msg] [--out gen.go] [--pkg gen] [--ros-pkg pkg] [--check] [--strict-lint]")
		return 2
	}

	inputs := make([]idl.Input, 0, len(paths))
	for _, p := range paths {
		cleanPath := filepath.Clean(p)
		raw, err := os.ReadFile(cleanPath) // #nosec G304 -- CLI compiler intentionally reads user-specified schema paths.
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "error reading %s: %v\n", cleanPath, err)
			return 1
		}
		inputs = append(inputs, idl.Input{
			Filename:   cleanPath,
			ROSPackage: *rosPkgFlag,
			Source:     string(raw),
		})
	}

	out, err := idl.Compile(inputs, codegen.Options{
		PackageName:   *pkgFlag,
		IncludeHeader: *headerFlag,
	})
	if out != nil {
		for _, d := range out.Diagnostics {
			_, _ = fmt.Fprintln(stderr, d.String())
		}
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "compile failed: %v\n", err)
		return 1
	}

	if *strictLint && out != nil {
		for _, d := range out.Diagnostics {
			if d.Severity == sem.SeverityWarning {
				_, _ = fmt.Fprintln(stderr, "strict-lint enabled: failing on warnings")
				return 1
			}
		}
	}

	if *checkOnly {
		_, _ = fmt.Fprintf(stdout, "OK: %d file(s) validated (%d diagnostic(s))\n", len(inputs), len(out.Diagnostics))
		return 0
	}

	if *outFlag == "" {
		_, _ = stdout.Write(out.Code)
		return 0
	}

	outPath := filepath.Clean(*outFlag)
	if err := os.MkdirAll(filepath.Dir(outPath), 0o750); err != nil {
		_, _ = fmt.Fprintf(stderr, "error creating output dir: %v\n", err)
		return 1
	}
	if err := os.WriteFile(outPath, out.Code, 0o600); err != nil {
		_, _ = fmt.Fprintf(stderr, "error writing %s: %v\n", outPath, err)
		return 1
	}
	_, _ = fmt.Fprintf(stdout, "generated %s (%d bytes)\n", outPath, len(out.Code))
	return 0
}
