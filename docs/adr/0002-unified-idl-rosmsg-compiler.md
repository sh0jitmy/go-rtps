# ADR-0002: Unified OMG IDL 4.2 + OpenDDS Pragma + ROS 2 `.msg` IR Compiler

**English** | [日本語](ja/0002-unified-idl-rosmsg-compiler.md)

- **Status**: Accepted
- **Date**: 2026-11-29

## Context
OpenDDS users author schemas in OMG IDL 4.2 (`@topic`, `@key`, `@appendable`, `@OpenDDS::data_representation`) as well as legacy `#pragma DCPS_DATA_TYPE` / `DCPS_DATA_KEY`, while robotics developers commonly author ROS 2 `.msg` files.

## Decision
Parse both OMG IDL 4.2 (`pkg/idl/idl4`) and ROS 2 `.msg` (`pkg/idl/rosmsg`) into a single unified intermediate representation (`pkg/idl/ast`), sharing semantic analysis and security/interop linting (`pkg/idl/sem`) as well as zero-reflection Go 1.27 code generation (`pkg/idl/codegen`).

## Consequences
- Both `.idl` and `.msg` inputs automatically receive identical XCDR1/XCDR2 codecs, `KeyHash()`, `@sensitive` `slog.LogValuer` redaction, and compile-time security lints (`IDL-SEC001`, `IDL-SEC002`).
- ROS 2 `.msg` types map by default to `pkg::msg::dds_::Type_`, matching ROS 2 and OpenDDS conventions.
