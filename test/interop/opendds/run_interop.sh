#!/bin/bash
# Copyright 2026 [Copyright Holder]
# Licensed under the Apache License, Version 2.0 (the "License");

set -euo pipefail

echo "==> Running go-rtps OpenDDS wire & schema interoperability tests..."
go test -v -race ./test/interop/opendds/...

if command -v docker >/dev/null 2>&1; then
  echo "==> Docker detected: verifying OpenDDS rtps.ini & schema files..."
  ./bin/rtps-idl --check test/interop/opendds/telemetry.idl
  ./bin/rtps-idl --check --ros-pkg sensor_msgs test/interop/opendds/Temperature.msg
  echo "==> OpenDDS interop validation complete."
else
  echo "==> Docker not available; completed pure-Go OpenDDS protocol interop suite."
fi
