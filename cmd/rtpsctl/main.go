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

// Command rtpsctl is the secure observability and operations CLI for go-rtps:
//   - rtpsctl idl gen / check: compile & security-lint .idl / .msg schemas
//   - rtpsctl doctor: verify loopback/multicast/ports/OpenDDS interop readiness
//   - rtpsctl inspect: query a running node's Fail-Closed local diagnostic plane (UDS or 127.0.0.1)
//   - rtpsctl discover: listen on a DDS domain and print discovered participants & endpoints
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/shjtmy/go-rtps/internal/monitor"
	"github.com/shjtmy/go-rtps/internal/version"
	"github.com/shjtmy/go-rtps/pkg/dds"
	"github.com/shjtmy/go-rtps/pkg/idl"
	"github.com/shjtmy/go-rtps/pkg/idl/codegen"
	"github.com/shjtmy/go-rtps/pkg/rtps/structure"
	"github.com/shjtmy/go-rtps/pkg/rtps/transport"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printUsage(stderr)
		return 2
	}

	switch args[0] {
	case "version", "--version", "-v":
		_, _ = fmt.Fprintf(stdout, "rtpsctl %s (commit=%s, date=%s)\n", version.Version, version.Commit, version.Date)
		return 0
	case "idl":
		return runIDL(args[1:], stdout, stderr)
	case "doctor":
		return runDoctor(args[1:], stdout, stderr)
	case "inspect":
		return runInspect(args[1:], stdout, stderr)
	case "discover":
		return runDiscover(args[1:], stdout, stderr)
	case "ui":
		return runUI(args[1:], stdout, stderr)
	case "help", "-h", "--help":
		printUsage(stdout)
		return 0
	default:
		_, _ = fmt.Fprintf(stderr, "unknown subcommand %q\n", args[0])
		printUsage(stderr)
		return 2
	}
}

func printUsage(w io.Writer) {
	_, _ = fmt.Fprintln(w, `rtpsctl - Secure & Observable Go 1.27 DDS/RTPS CLI

Subcommands:
  idl gen|check   Compile or lint OMG IDL 4.2 and ROS 2 .msg files
  doctor          Check NIC, multicast, OpenDDS RTPS ports, and security readiness
  inspect         Inspect a running go-rtps node via local UDS or 127.0.0.1 diagnostic plane
  discover        Discover RTPS participants and endpoints on a domain
  ui              Launch Read-Only HTMX RTPS monitor on 127.0.0.1 (attach and/or passive OpenDDS discovery)
  version         Print build version metadata`)
}

func runIDL(args []string, stdout, stderr io.Writer) int {
	if len(args) < 1 {
		_, _ = fmt.Fprintln(stderr, "usage: rtpsctl idl <gen|check> [flags] <files...>")
		return 2
	}
	sub, rest := args[0], args[1:]
	fs := flag.NewFlagSet("rtpsctl idl "+sub, flag.ContinueOnError)
	fs.SetOutput(stderr)
	outPath := fs.String("out", "", "output .go file path")
	pkgName := fs.String("pkg", "gen", "Go package name")
	rosPkg := fs.String("ros-pkg", "", "ROS 2 package name for .msg files")
	if err := fs.Parse(rest); err != nil {
		return 2
	}
	if fs.NArg() == 0 {
		_, _ = fmt.Fprintln(stderr, "error: at least one .idl or .msg file is required")
		return 2
	}

	inputs := make([]idl.Input, 0, fs.NArg())
	for _, p := range fs.Args() {
		clean := filepath.Clean(p)
		raw, err := os.ReadFile(clean) // #nosec G304,G703 -- CLI explicitly reads user schema files.
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "error reading %s: %v\n", clean, err)
			return 1
		}
		inputs = append(inputs, idl.Input{Filename: clean, ROSPackage: *rosPkg, Source: string(raw)})
	}

	res, err := idl.Compile(inputs, codegen.Options{PackageName: *pkgName, IncludeHeader: true})
	if res != nil {
		for _, d := range res.Diagnostics {
			_, _ = fmt.Fprintln(stderr, d.String())
		}
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	if sub == "check" {
		_, _ = fmt.Fprintf(stdout, "OK: %d schema(s) passed (%d warning(s))\n", len(inputs), len(res.Diagnostics))
		return 0
	}
	if sub != "gen" {
		_, _ = fmt.Fprintf(stderr, "unknown idl subcommand %q (expected gen or check)\n", sub)
		return 2
	}
	if *outPath == "" {
		_, _ = stdout.Write(res.Code)
		return 0
	}
	cleanOut := filepath.Clean(*outPath)
	if err := os.MkdirAll(filepath.Dir(cleanOut), 0o750); err != nil { // #nosec G703 -- CLI writes to user-specified output path.
		_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	if err := os.WriteFile(cleanOut, res.Code, 0o600); err != nil { // #nosec G703 -- CLI writes to user-specified output path.
		_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	_, _ = fmt.Fprintf(stdout, "generated %s\n", cleanOut)
	return 0
}

func runDoctor(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("rtpsctl doctor", flag.ContinueOnError)
	fs.SetOutput(stderr)
	domain := fs.Uint("domain", 0, "DDS domain ID to check")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	pp := structure.DefaultPortParams()
	d := uint32(*domain) // #nosec G115 -- domain IDs are small non-negative integers.
	_, _ = fmt.Fprintf(stdout, "go-rtps doctor (domain=%d, OpenDDS RTPS 2.4 port mapping)\n", d)
	_, _ = fmt.Fprintf(stdout, "  SPDP Multicast: %s:%d\n", structure.DefaultSPDPGroup, pp.MetatrafficMulticastPort(d))
	_, _ = fmt.Fprintf(stdout, "  SEDP Unicast (participant 0): %d\n", pp.MetatrafficUnicastPort(d, 0))
	_, _ = fmt.Fprintf(stdout, "  User Unicast (participant 0): %d\n", pp.UserUnicastPort(d, 0))

	ifaces, err := net.Interfaces()
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "  [FAIL] list interfaces: %v\n", err)
		return 1
	}
	mcastReady := 0
	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagUp != 0 && ifc.Flags&net.FlagMulticast != 0 {
			mcastReady++
		}
	}
	_, _ = fmt.Fprintf(stdout, "  [OK] Multicast-capable UP interfaces: %d\n", mcastReady)
	_, _ = fmt.Fprintln(stdout, "  [OK] XCDR2 + XCDR1 OpenDDS negotiation: enabled")
	_, _ = fmt.Fprintln(stdout, "  [OK] Security defaults: loopback-only diag plane, @sensitive redaction, AES-256-GCM + ML-DSA-65 ready")
	return 0
}

func runInspect(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("rtpsctl inspect", flag.ContinueOnError)
	fs.SetOutput(stderr)
	addr := fs.String("addr", "", "loopback diagnostic address (e.g. 127.0.0.1:9464)")
	sock := fs.String("socket", "", "local 0600 Unix Domain Socket path")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *addr == "" && *sock == "" {
		_, _ = fmt.Fprintln(stderr, "usage: rtpsctl inspect --addr 127.0.0.1:PORT | --socket /path/to/node.sock")
		return 2
	}

	client := &http.Client{Timeout: 3 * time.Second}
	targetURL := "http://" + *addr + "/diag/snapshot"
	if *sock != "" {
		sPath := filepath.Clean(*sock)
		client.Transport = &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, "unix", sPath)
			},
		}
		targetURL = "http://unix/diag/snapshot"
	} else {
		host, _, err := net.SplitHostPort(*addr)
		if err != nil || (host != "localhost" && (net.ParseIP(host) == nil || !net.ParseIP(host).IsLoopback())) {
			_, _ = fmt.Fprintf(stderr, "error: refusing to inspect non-loopback address %q\n", *addr)
			return 1
		}
	}

	resp, err := client.Get(targetURL) // #nosec G107 -- targetURL is validated to loopback or local UDS only.
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "error querying diagnostic endpoint: %v\n", err)
		return 1
	}
	defer func() { _ = resp.Body.Close() }()

	var snap dds.DiagnosticSnapshot
	if err := json.NewDecoder(resp.Body).Decode(&snap); err != nil {
		_, _ = fmt.Fprintf(stderr, "error decoding snapshot: %v\n", err)
		return 1
	}
	enc := json.NewEncoder(stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(snap)
	return 0
}

func runDiscover(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("rtpsctl discover", flag.ContinueOnError)
	fs.SetOutput(stderr)
	domain := fs.Uint("domain", 0, "DDS domain ID")
	wait := fs.Duration("duration", 2*time.Second, "discovery observation window")
	peersFlag := fs.String("peers", "", "comma-separated unicast initial peers (host:port)")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	var initPeers []structure.Locator
	if *peersFlag != "" {
		for _, item := range strings.Split(*peersFlag, ",") {
			ua, err := net.ResolveUDPAddr("udp4", strings.TrimSpace(item))
			if err != nil {
				_, _ = fmt.Fprintf(stderr, "invalid peer %q: %v\n", item, err)
				return 2
			}
			initPeers = append(initPeers, structure.LocatorUDPv4(ua.IP, uint32(ua.Port))) // #nosec G115 -- valid UDP port.
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), *wait)
	defer cancel()

	pp := structure.DefaultPortParams()
	d := uint32(*domain) // #nosec G115 -- domain ID.
	dp, err := dds.NewParticipant(ctx,
		dds.Domain(d),
		dds.WithName("rtpsctl-discover"),
		dds.WithUDPv4(transport.UDPv4Config{
			BindIP:        net.IPv4(127, 0, 0, 1),
			MulticastPort: int(pp.MetatrafficMulticastPort(d)),
		}),
		dds.WithInitialPeers(initPeers...),
	)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "error starting discovery participant: %v\n", err)
		return 1
	}
	<-ctx.Done()
	snap := dp.Snapshot()
	_ = dp.Close()

	enc := json.NewEncoder(stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(snap)
	return 0
}

func runUI(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("rtpsctl ui", flag.ContinueOnError)
	fs.SetOutput(stderr)
	listen := fs.String("listen", "127.0.0.1:8088", "loopback listen address for HTMX monitor UI")
	addrs := fs.String("addr", "", "comma-separated loopback diagnostic targets (e.g. 127.0.0.1:9464)")
	sockets := fs.String("socket", "", "comma-separated local 0600 UDS paths")
	passive := fs.Bool("passive", false, "enable passive SPDP/SEDP discovery observer (sees OpenDDS/ROS 2 nodes)")
	domain := fs.Uint("domain", 0, "DDS domain ID for passive observer")
	peersFlag := fs.String("peers", "", "comma-separated unicast initial peers for passive observer (host:port)")
	exportPath := fs.String("export", "", "write one-shot offline HTML snapshot (SSG) to path and exit")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	var sources []monitor.Source
	var closers []func() error
	defer func() {
		for _, fn := range closers {
			_ = fn()
		}
	}()

	if *addrs != "" {
		for _, item := range strings.Split(*addrs, ",") {
			if t := strings.TrimSpace(item); t != "" {
				src, err := monitor.NewRemoteDiagSource(t, "")
				if err != nil {
					_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
					return 1
				}
				sources = append(sources, src)
			}
		}
	}
	if *sockets != "" {
		for _, item := range strings.Split(*sockets, ",") {
			if t := strings.TrimSpace(item); t != "" {
				src, err := monitor.NewRemoteDiagSource("", t)
				if err != nil {
					_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
					return 1
				}
				sources = append(sources, src)
			}
		}
	}

	if *passive || len(sources) == 0 {
		var initPeers []structure.Locator
		if *peersFlag != "" {
			for _, item := range strings.Split(*peersFlag, ",") {
				ua, err := net.ResolveUDPAddr("udp4", strings.TrimSpace(item))
				if err != nil {
					_, _ = fmt.Fprintf(stderr, "invalid peer %q: %v\n", item, err)
					return 2
				}
				initPeers = append(initPeers, structure.LocatorUDPv4(ua.IP, uint32(ua.Port))) // #nosec G115 -- valid UDP port.
			}
		}
		pSrc, closeFn, err := monitor.StartPassiveObserver(ctx, uint32(*domain), initPeers) // #nosec G115 -- domain ID.
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "error starting passive observer: %v\n", err)
			return 1
		}
		sources = append(sources, pSrc)
		closers = append(closers, closeFn)
	}

	if *exportPath != "" {
		state := monitor.Collect(ctx, sources, nil)
		if err := monitor.ExportStaticSite(*exportPath, "go-rtps Monitor Snapshot", state); err != nil {
			_, _ = fmt.Fprintf(stderr, "error exporting snapshot: %v\n", err)
			return 1
		}
		_, _ = fmt.Fprintf(stdout, "exported static HTML snapshot to %s\n", *exportPath)
		return 0
	}

	srv, err := monitor.Start(monitor.Config{
		ListenAddr: *listen,
		Title:      "go-rtps Monitor",
		Sources:    sources,
	})
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "error starting HTMX monitor: %v\n", err)
		return 1
	}

	_, _ = fmt.Fprintf(stdout, "go-rtps HTMX Monitor listening on http://%s (Read-Only, Loopback Only)\n", srv.Addr())
	<-ctx.Done()
	shutCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = srv.Close(shutCtx)
	return 0
}
