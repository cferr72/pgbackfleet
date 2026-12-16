#!/bin/sh
set -eu
cd "$(dirname "$0")"
go build -o pgbackfleet ./cmd/pgbackfleet
exec ./pgbackfleet tui --demo "$@"
