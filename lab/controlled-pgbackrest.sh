#!/bin/sh
# Controlled pgBackRest response emulator for the isolated Phase 7 SSH lab.
set -eu
case " $* " in
  *" info --output=json "*) ;;
  *) exec /usr/bin/pgbackrest "$@" ;;
esac
delay_ms=$(cat /lab/delay-ms)
endpoint_id=$(cat /lab/endpoint-id)
fault=none
if [ -r /lab/fault-map ]; then
  fault=$(awk -F= -v id="$endpoint_id" '$1 == id {print $2; exit}' /lab/fault-map)
fi
case "$fault" in
  slow) delay_ms=$((delay_ms + 400));;
  intermittent)
    count=0
    [ ! -r "/tmp/$endpoint_id-count" ] || count=$(cat "/tmp/$endpoint_id-count")
    count=$((count + 1))
    printf '%s\n' "$count" > "/tmp/$endpoint_id-count"
    if [ $((count % 5)) -eq 0 ]; then echo 'controlled emulator interruption' >&2; exit 255; fi
    ;;
  malformed) printf '{malformed-json'; exit 0 ;;
  oversized) head -c 16777217 /dev/zero; exit 0 ;;
  error) echo 'controlled emulator command failure' >&2; exit 32 ;;
esac
sleep "$(awk -v ms="$delay_ms" 'BEGIN { printf "%.3f", ms / 1000 }')"
cat /lab/response.json
