# ADR-0003: OpenDDS-First Interoperability (XCDR2/XCDR1 & PID_DATA_REPRESENTATION)

**English** | [日本語](ja/0003-opendds-interop-xcdr2.md)

- **Status**: Accepted
- **Date**: 2026-11-29

## Context
OpenDDS 3.20+ DataWriters default to **XCDR2** (max 4-byte alignment and 4-byte `DHEADER` for `@appendable` structs), while DataReaders accept both XCDR2 and XCDR1. An XCDR1-only implementation fails to interoperate with modern OpenDDS defaults.

## Decision
1. Implement both XCDR1 (`CDR_LE`/`CDR_BE`, max 8-byte alignment) and XCDR2 (`XCDR2_LE`/`XCDR2_BE`/`D_CDR2_*`, max 4-byte alignment + `DHEADER`) natively in `pkg/cdr`.
2. Advertise and negotiate `PID_DATA_REPRESENTATION` (`0x0073`) in SEDP (`pkg/rtps/discovery`), defaulting Writers to `[XCDR2]` and Readers to `[XCDR2, XCDR1]`.
3. Surface representation mismatches immediately as structured `DiagnosticEvent` (`DDS_INCOMPATIBLE_QOS`) entries with remediation hints.

## Consequences
- Out-of-the-box interoperability with OpenDDS 3.20+ defaults as well as legacy XCDR1 peers via automatic negotiation.
