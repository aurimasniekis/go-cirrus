#!/bin/sh
# Builds and runs the backend for development behind the Vite dev server.
# DEV_PUBLIC is the origin browsers use (the Vite server), so OAuth
# callbacks and links point there.
set -eu
cd "$(dirname "$0")/.."
go build -o bin/cirrus ./cmd/cirrus
export CIRRUS_HTTP_LISTEN="${CIRRUS_HTTP_LISTEN:-127.0.0.1:8097}"
export CIRRUS_HTTP_EXTERNAL_URL="${DEV_PUBLIC:-http://localhost:5173}"
export CIRRUS_HTTP_TRUSTED_PROXIES="127.0.0.1/32"
export CIRRUS_DATA_DIR="${CIRRUS_DATA_DIR:-.data/dev}"
export CIRRUS_LOG_FORMAT=text
export CIRRUS_BOOTSTRAP_PASSWORD="${CIRRUS_BOOTSTRAP_PASSWORD:-cirrus-dev-password}"
exec ./bin/cirrus serve
