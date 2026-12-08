# go-rtps — Pure Go 1.27 DDS / RTPS Protocol & IDL / ROS `.msg` Compiler

**English** | [日本語](README.ja.md)

`go-rtps` is a **Pure Go 1.27** (`CGO_ENABLED=0`) implementation of the **OMG DDSI-RTPS 2.3/2.4** wire protocol and a unified **OMG IDL 4.2 / OpenDDS `#pragma` / ROS 2 `.msg`** schema compiler.
Inspired by the specification-faithful layered architecture of [Klapeyron/rtps-rs](https://github.com/Klapeyron/rtps-rs), `go-rtps` prioritizes **OpenDDS interoperability** and a **Secure-by-Default × High-Observability UX** with zero C/C++ or OpenSSL dependencies.

---

## Key Features

1. **Idiomatic Go 1.27 DDS API (`pkg/dds`)**:
   - **Generic Methods**: Ergonomic, type-safe method calls directly on participants and endpoints (`dp.Topic[T](...)`, `dp.Publish[T](...)`, `dp.Subscribe[T](...)`).
   - **Standard Iterators (`iter.Seq2`)**: Consume live samples naturally with `for sample, err := range reader.Samples(ctx)`.
   - **Promoted-Field QoS Struct Literals (`pkg/dds/qos`)**: Combine flat declarative QoS literals with functional options.
   - **Go 1.27 Stdlib `uuid` & `crypto/mldsa`**: Zero-CGo `GuidPrefix` generation and FIPS 204 post-quantum ML-DSA-65 digital signatures.
2. **Unified OMG IDL 4.2 + OpenDDS `#pragma` + ROS 2 `.msg` Compiler (`cmd/rtps-idl`, `pkg/idl`)**:
   - Generates zero-reflection **XCDR1** (LE/BE, 8-byte align) and **XCDR2** (4-byte align + `@appendable` `DHEADER`) codecs.
   - Supports OpenDDS `#pragma DCPS_DATA_TYPE` / `DCPS_DATA_KEY` and ROS 2 DDS type naming (`pkg::msg::dds_::Type_`).
   - Built-in compile-time security & interop linting (`IDL-SEC001` unbounded DoS warning, `IDL-SEC002` unannotated sensitive field warning, `IDL-INTEROP001` extensibility hint).
   - Automatic `@sensitive` field redaction via generated `slog.LogValuer` and `json:"-"` tags.
3. **OpenDDS-First RTPS 2.3/2.4 Interoperability (`pkg/rtps/...`)**:
   - SPDP / SEDP automatic discovery with `PID_DATA_REPRESENTATION` negotiation (OpenDDS 3.20+ XCDR2 default + XCDR1 compatibility).
   - Stateful Reliable delivery (`HEARTBEAT` / `ACKNACK` / `GAP`) with strict in-order delivery and automatic `DATA_FRAG` fragmentation/reassembly for payloads exceeding MTU.
   - Actionable RxO QoS incompatibility diagnostics (`DiagnosticEvent` with root cause and remediation hint).
4. **Secure-by-Default × High-Observability (`pkg/security`, `pkg/o11y`, `cmd/rtpsctl`)**:
   - Whole-message AES-256-GCM protection (`SRTPS_PREFIX` / `SEC_BODY` / `SRTPS_POSTFIX`) with monotonic per-peer replay defense, Fail-Closed Domain/Topic ACLs, and X.509 + ML-DSA-65 authentication.
   - Automatic secret redaction (`o11y.SanitizingHandler`) with `log_type="audit"` separation for security events.
   - Low-cardinality OpenTelemetry / Prometheus metrics and a **Fail-Closed local-only diagnostic plane** (`127.0.0.1` or `0600` Unix Domain Socket).

---

## Quick Start

### 1. Generate Go 1.27 Code from `.idl` or `.msg`

```bash
make build
./bin/rtps-idl --in test/interop/opendds/telemetry.idl --out gen/telemetry_rtps.go --pkg gen
./bin/rtps-idl --in test/interop/opendds/Temperature.msg --ros-pkg sensor_msgs --out gen/temperature_rtps.go --pkg gen
```

### 2. Publish & Subscribe with Go 1.27 Generic Methods

```go
dp, err := dds.NewParticipant(ctx,
    dds.Domain(0),
    dds.WithName("edge-node-01"),
    dds.WithDiagServer("127.0.0.1:9464", "", true),
)
defer dp.Close()

writer, err := dp.Publish[*gen.Telemetry]("TelemetryTopic", qos.Reliable(), qos.TransientLocal())
reader, err := dp.Subscribe[*gen.Telemetry]("TelemetryTopic", qos.Reliable())

_ = writer.Write(ctx, &gen.Telemetry{SensorID: "s-01", TemperatureC: 24.5})
for sample, err := range reader.Samples(ctx) {
    if err != nil {
        break
    }
    // @sensitive fields are automatically redacted to "[REDACTED]" via slog.LogValuer
    slog.InfoContext(ctx, "sample received", "data", sample.Data)
}
```

### 3. Secure Diagnostics with `rtpsctl`

```bash
./bin/rtpsctl doctor --domain 0
./bin/rtpsctl idl check test/interop/opendds/telemetry.idl
./bin/rtpsctl inspect --addr 127.0.0.1:9464
./bin/rtpsctl discover --domain 0 --duration 3s
./bin/rtpsctl ui --addr 127.0.0.1:9464 --passive --domain 0   # Read-Only HTMX Monitor on 127.0.0.1:8088
./bin/rtpsctl ui --addr 127.0.0.1:9464 --export snapshot.html # Offline SSG HTML snapshot
```

---

## Development & Verification Commands

| Command | Description |
| :--- | :--- |
| `make test` | Run unit & integration tests with `-race`, `goleak`, and `pkg/...` coverage >= 80% |
| `make e2e` | Run end-to-end tests (`rtps-idl`/`rtpsctl` binaries, encrypted UDPv4, OpenDDS interop) |
| `make e2e-report` | Run full E2E/unit suites and generate sanitized GitHub Pages HTML report (`test_reports/index.html`) |
| `make fuzz` | Run fuzz tests on `pkg/cdr`, `pkg/rtps/messages`, `pkg/idl/idl4`, and `pkg/idl/rosmsg` |
| `make lint` | Run `golangci-lint` (v2) with zero-issue enforcement |
| `make vulncheck` | Run `govulncheck` vulnerability scan |
| `make build` | Build Pure Go binaries `bin/rtps-idl` and `bin/rtpsctl` |
| `make interop-opendds` | Run OpenDDS schema & XCDR2/XCDR1 interoperability suite |
| `make license-check` | Verify Apache-2.0 & Author headers across all Go files |
| `make self-eval` | Evaluate and update compliance score in `REQUIREMENTS.md` |

---

## Documentation

- **Architecture & Technical Specifications**: [docs/architecture.md](docs/architecture.md) ([日本語](docs/architecture.ja.md))
- **HTMX RTPS Monitor User Manual (`rtpsctl ui`)**: [docs/htmx-monitor-manual.md](docs/htmx-monitor-manual.md) ([日本語](docs/htmx-monitor-manual.ja.md))
- **Architecture Decision Records (ADRs)**: [docs/adr/](docs/adr/) ([日本語](docs/adr/ja/))
- **Requirements Checklist**: [REQUIREMENTS.en.md](REQUIREMENTS.en.md) ([日本語](REQUIREMENTS.md))
- **Security Policy**: [SECURITY.md](SECURITY.md)
- **Live E2E Verification Report (GitHub Pages)**: `https://sh0jitmy.github.io/go-rtps/`
