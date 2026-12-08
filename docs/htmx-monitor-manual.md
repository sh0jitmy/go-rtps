<!--
Copyright 2026 [Copyright Holder]

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.

Author: [YOUR_NAME]
-->

# `rtpsctl ui` — HTMX RTPS Monitor User Manual

**English** | [日本語](htmx-monitor-manual.ja.md)

`rtpsctl ui` is a **Read-Only, Air-gapped, zero-npm** web dashboard embedded inside the `rtpsctl` binary (`//go:embed` + `html/template` + HTMX). It lets you inspect RTPS / DDS communication status, OpenDDS interoperability, QoS mismatches, and security/audit events in real time without exposing user payloads or opening external ports.

---

## 1. Security Guarantees

- **Loopback Only (Fail-Closed)**: The UI server only binds to `127.0.0.1`, `::1`, or `localhost`. Passing `0.0.0.0` or an external IP fails immediately at startup.
- **Strictly Read-Only**: Only `GET` and `HEAD` requests are accepted (`405 Method Not Allowed` for all other methods). The UI cannot publish samples, alter QoS, or modify ACLs.
- **Zero-Payload & Redaction**: Application payloads, `@sensitive` fields, keys, and raw internal stack traces are never rendered into HTML.
- **Air-gapped**: `htmx.min.js` and CSS are compiled directly into `rtpsctl` with strict `Content-Security-Policy` headers (`default-src 'self'`). No external CDN access is required.

---

## 2. Enabling the Diagnostic Plane on `go-rtps` Nodes

To attach `rtpsctl ui` to a running `go-rtps` application, enable `dds.WithDiagServer` on your `DomainParticipant`:

```go
// Option A: Local loopback TCP (recommended for local dev & SSH tunneling)
dp, err := dds.NewParticipant(ctx,
    dds.Domain(0),
    dds.WithName("edge-sensor-01"),
    dds.WithDiagServer("127.0.0.1:9464", "", true),
)

// Option B: Owner-only (0600) Unix Domain Socket (recommended for production Linux)
dp, err := dds.NewParticipant(ctx,
    dds.Domain(0),
    dds.WithName("edge-sensor-01"),
    dds.WithDiagServer("", "/run/go-rtps/edge-sensor-01.sock", false),
)
```

---

## 3. Launch Modes & Quick Start

First, build `rtpsctl` (or use the release binary):

```bash
make build
```

### Mode A: Attach to Local `go-rtps` Node(s)
Monitor one or multiple local nodes (comma-separated) — including nodes using AES-256-GCM encrypted RTPS:

```bash
# Single loopback target
./bin/rtpsctl ui --addr 127.0.0.1:9464

# Multiple targets aggregated into one dashboard
./bin/rtpsctl ui --addr 127.0.0.1:9464,127.0.0.1:9465

# Local 0600 Unix Domain Socket(s)
./bin/rtpsctl ui --socket /run/go-rtps/node-a.sock,/run/go-rtps/node-b.sock
```

Open `http://127.0.0.1:8088` in your browser.

### Mode B: Passive OpenDDS / ROS 2 Domain Observer
No diagnostic socket is required on peer nodes. `rtpsctl ui` joins the domain passively via SPDP/SEDP to display **OpenDDS**, **ROS 2**, **Fast DDS**, **Cyclone DDS**, and `go-rtps` participants:

```bash
# Multicast SPDP discovery on Domain 0
./bin/rtpsctl ui --passive --domain 0

# Unicast InitialPeers (for Docker / VPN / multicast-disabled networks)
./bin/rtpsctl ui --passive --domain 0 --peers 127.0.0.1:7410,10.0.0.12:7410
```

*(Running `./bin/rtpsctl ui` with no `--addr` or `--socket` automatically starts in Passive Mode on Domain 0.)*

### Mode C: Hybrid Monitoring (Local `go-rtps` + Passive OpenDDS)
Combine both modes to see internal encrypted `go-rtps` metrics alongside external OpenDDS peers in one view:

```bash
./bin/rtpsctl ui --addr 127.0.0.1:9464 --passive --domain 0
```

### Mode D: One-Shot Offline HTML Snapshot Export (SSG)
Capture a self-contained single-file HTML report (with inlined CSS, no server required) for incident tickets or audit evidence:

```bash
./bin/rtpsctl ui --socket /run/go-rtps/node-a.sock --export ./rtps-snapshot.html
```

---

## 4. CLI Flags Reference (`rtpsctl ui`)

| Flag | Default | Description |
| :--- | :--- | :--- |
| `--listen` | `127.0.0.1:8088` | Loopback address for the HTMX web server (non-loopback is rejected) |
| `--addr` | `""` | Comma-separated loopback diagnostic addresses (`127.0.0.1:PORT`) |
| `--socket` | `""` | Comma-separated `0600` Unix Domain Socket paths |
| `--passive` | `false` | Enable passive SPDP/SEDP discovery observer (auto-enabled when no `--addr`/`--socket` is given) |
| `--domain` | `0` | DDS Domain ID for passive discovery |
| `--peers` | `""` | Comma-separated unicast initial peers (`host:port`) for passive discovery |
| `--export` | `""` | Write a standalone offline HTML snapshot (SSG) to the given file path and exit |

---

## 5. Dashboard Screen Guide

1. **Top Bar**:
   - Displays security badges (`Read-Only • Loopback Only`), target count, and the **Export Snapshot (HTML)** download button.
2. **KPI Summary Bar** *(auto-refreshes every 2s)*:
   - **Monitored Nodes**: Healthy vs. total configured targets.
   - **Discovered Peers**: Unique remote RTPS participants detected.
   - **Samples Pub / Sub**: Total published and received samples.
   - **Retransmits**: Reliable `ACKNACK` retransmission count (highlights yellow when > 0).
   - **QoS Mismatches**: RxO / XCDR incompatibility count (highlights yellow when > 0).
   - **Security Denies / Drops**: ACL denials, AEAD failures, replay rejections, and malformed packet drops (highlights red when > 0).
3. **Topology & Endpoint Matching** *(auto-refreshes every 3s)*:
   - **Peers Table**: Remote `GUID`, Vendor badge (`OpenDDS`, `go-rtps`, `Fast DDS`, `Cyclone DDS`), certificate `Subject`, and `Last Seen`.
   - **Local Endpoints Table**: Node name, `Writer` / `Reader` role, Topic, canonical DDS TypeName, Reliability, and `Matched` peer count (green when >= 1, yellow when 0).
4. **Security & Target Health** *(auto-refreshes every 5s)*:
   - Shows whether each target is `OK` or `UNREACHABLE` (internal dial errors are masked for UI safety), `Protected` vs `Plaintext`, and Domain ID.
5. **Live Error & Diagnostic Stream** *(auto-refreshes every 2s)*:
   - Filter instantly by **Diagnostic Code** dropdown or free-text search (**topic, peer GUID, or explanation**).
   - Each incompatibility or security event displays an inline **Hint** explaining how to resolve it.

---

## 6. Diagnostic Code Troubleshooting Playbook

| Code | Severity | Meaning & Recommended Action |
| :--- | :--- | :--- |
| `DDS_INCOMPATIBLE_QOS` | Warning | Writer and Reader QoS failed RxO check (e.g. `BestEffort` Writer vs `Reliable` Reader, or OpenDDS `XCDR2` vs `XCDR1`). Follow the inline **Hint** to align `qos.Reliable()` / `qos.DataRepresentations(...)`. |
| `DDS_SECURITY_ACCESS_DENIED` | Error | Publish or Subscribe was blocked by Fail-Closed ACL. Add a matching `security.AccessRule` for `(Subject, DomainID, Topic, Action)`. |
| `DDS_SECURITY_CRYPTO_INVALID` | Error | AES-256-GCM tag verification failed or key ID mismatch. Verify shared session keys and `CryptoTransform` configuration across peers. |
| `DDS_SECURITY_REPLAY_DETECTED` | Error | Duplicate or stale IV sequence counter detected. Investigate network packet duplication or replay attack. |
| `DDS_WIRE_MALFORMED_PACKET` | Warning | Truncated RTPS packet or CDR decode failure. Confirm matching `.idl`/`.msg` schemas and XCDR representation. |
| `DDS_PEER_DISCOVERED` | Info | New remote participant discovered via SPDP. |
| `DDS_ENDPOINT_MATCHED` | Info | Local Writer/Reader successfully matched a remote endpoint (displays negotiated `XCDR2_LE` or `CDR_LE`). |

---

## 7. Viewing from a Remote Machine (SSH Tunnel)

Because `rtpsctl ui` intentionally refuses non-loopback binds (`0.0.0.0`), view a headless edge/Linux server safely via SSH port forwarding:

```bash
# On the remote edge host
rtpsctl ui --socket /run/go-rtps/node.sock --listen 127.0.0.1:8088

# On your local workstation
ssh -N -L 8088:127.0.0.1:8088 user@edge-host
```

Then open `http://127.0.0.1:8088` locally.

---

## 8. HTTP Endpoints Reference

| Endpoint | Method | Description |
| :--- | :--- | :--- |
| `/` | `GET` | Main HTMX dashboard |
| `/healthz` | `GET` | JSON liveness check (`{"status":"ok"}`) |
| `/ui/partials/kpi` | `GET` | KPI summary HTML fragment |
| `/ui/partials/topology` | `GET` | Peers & Endpoints HTML fragment |
| `/ui/partials/security` | `GET` | Target health & security HTML fragment |
| `/ui/partials/diagnostics?code=&q=` | `GET` | Filtered diagnostics HTML fragment |
| `/ui/export/snapshot.html` | `GET` | Downloadable self-contained offline HTML snapshot |
| `/static/js/htmx.min.js`, `/static/css/monitor.css` | `GET` | Embedded Air-gapped static assets |
