# ADR-0001: Pure Library & CLI Layout (Plan B) and Go 1.27 Adoption

**English** | [日本語](ja/0001-go-rtps-plan-b-go127.md)

- **Status**: Accepted
- **Date**: 2026-11-29

## Context
`go-rtps` provides a Pure Go OMG DDSI-RTPS 2.3/2.4 protocol stack and unified IDL/ROS `.msg` compiler. Template-originated Web UI (Gin/HTMX), SQLite/ent ORM, and OpenAPI CRUD boilerplate introduce unnecessary dependency bloat for DDS/RTPS library consumers.

## Alternatives Considered
1. **Plan A**: Retain HTMX dashboard and observability stack as an embedded RTPS Inspector UI.
2. **Plan B**: Remove Web/DB boilerplate and provide a slim, minimal-dependency Pure Go library (`pkg/...`) + CLI (`cmd/rtps-idl`, `cmd/rtpsctl`).
3. **Plan C**: Keep template web services alongside `pkg/`.

## Decision
Adopt **Plan B**, targeting **`go 1.27.4`** under module `github.com/shjtmy/go-rtps`. Leverage Go 1.27 language and stdlib features directly: **Generic Methods** (`dp.Publish[T]`, `dp.Subscribe[T]`), **Promoted-Field Struct Literals** (`pkg/dds/qos`), standard **`uuid`** (`GuidPrefix`), and **`crypto/mldsa`** (post-quantum signing).

## Consequences
- Ships as a zero-CGo (`CGO_ENABLED=0`) Go library and standalone cross-compiled CLI binaries (`rtps-idl`, `rtpsctl`).
- Eliminates `gin`, `ent`, `pgx`, and `sqlite` dependencies, improving build speed and supply-chain security.
