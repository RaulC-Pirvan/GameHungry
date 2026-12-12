#!/bin/sh
# Adds ANSI colors to tool output that has none when not run in a terminal (go test, trivy).
# Usage: set -o pipefail; <command> 2>&1 | sh scripts/ci-colorize.sh
# Red = failures and serious findings, yellow = warnings and skips, green = passes.

esc=$(printf '\033')
red="${esc}[1;31m"
yellow="${esc}[33m"
green="${esc}[32m"
reset="${esc}[0m"

# Whole line for test results; single words for severities and log levels.
exec sed -E \
  -e "s/^(--- FAIL.*|FAIL.*|panic:.*)$/${red}\1${reset}/" \
  -e "s/^(--- SKIP.*)$/${yellow}\1${reset}/" \
  -e "s/^(ok .*|--- PASS.*|PASS)$/${green}\1${reset}/" \
  -e "s/(CRITICAL|HIGH|ERROR|FATAL)/${red}\1${reset}/g" \
  -e "s/(MEDIUM|WARN)/${yellow}\1${reset}/g"
