#!/bin/bash
# Copyright 2026 [Copyright Holder]
# Licensed under the Apache License, Version 2.0 (the "License");

set -e

COVERPKG=$(go list ./... | grep -v -E '/test/' | paste -sd, -)

echo "==> Running tests with coverage profile..."
go test -race -coverprofile=coverage.out -coverpkg="$COVERPKG" ./...

echo "==> Verifying core package coverage (pkg/...)..."
awk '
BEGIN { total = 0; covered = 0; }
/:/ {
    if ($0 ~ /\/pkg\//) {
        block = $1;
        stmts[block] = $2;
        if ($3 > max_count[block]) {
            max_count[block] = $3;
        }
    }
}
END {
    for (b in stmts) {
        total += stmts[b];
        if (max_count[b] > 0) {
            covered += stmts[b];
        }
    }
    if (total == 0) {
        print "ERROR: No statements found in pkg/."
        exit 1
    }
    rate = (covered / total) * 100
    printf "=========================================\n"
    printf "Core Package Coverage (pkg/...) Summary:\n"
    printf "  Covered Statements: %d\n", covered
    printf "  Total Statements:   %d\n", total
    printf "  Coverage Rate:      %.2f%%\n", rate
    printf "=========================================\n"
    if (rate < 80.0) {
        printf "ERROR: Core package coverage is %.2f%%, which is below the required 80.0%%!\n", rate
        exit 1
    }
    printf "SUCCESS: Core package coverage is %.2f%% (>= 80.0%%)\n", rate
}
' coverage.out
