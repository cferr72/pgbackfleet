#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"
state="$PWD/state"
go_bin="${GO:-$(command -v go || true)}"
if [[ -z "$go_bin" ]]; then echo "Go 1.26.12+ is required"; exit 1; fi
bin="$state/pgbackfleet"
"$go_bin" -C .. build -trimpath -o "$bin" ./cmd/pgbackfleet
log="$state/lab.log"
exec > >(tee -a "$log") 2>&1
eval "$(ssh-agent -s)"
trap 'ssh-agent -k >/dev/null 2>&1 || true' EXIT
ssh-add "$state/id_ed25519"
expect_unknown() {
  name="$1"; shift
  set +e
  "$bin" collect --config "$state/$name.yaml" "$@"
  code=$?
  set -e
  if [[ $code -ne 3 ]]; then echo "expected partial/unknown exit 3 for $name, got $code"; exit 1; fi
  printf 'negative-case-pass %s exit=%s %s\n' "$name" "$code" "$(date -u +%FT%TZ)"
}
sed '/id: pg17/s/address: 127.0.0.1/address: unreachable.invalid/' "$state/fleet.yaml" > "$state/unreachable.yaml"
expect_unknown unreachable --host pg17
sed '/id: pg17/s/user: pgbackfleet/user: missinguser/' "$state/fleet.yaml" > "$state/auth-failure.yaml"
expect_unknown auth-failure --host pg17
sed -n '1s/:2222/:2223/p' "$state/known_hosts" > "$state/wrong-known-hosts"
sed "s|known_hosts_file: [^,}]*|known_hosts_file: $state/wrong-known-hosts|" "$state/fleet.yaml" > "$state/host-key-mismatch.yaml"
expect_unknown host-key-mismatch --host pg17
slow_system_id="$(docker compose -f compose.yaml exec -T slow psql -U postgres -Atqc 'SELECT system_identifier FROM pg_control_system()' | tr -d '\r\n')"
if [[ ! "$slow_system_id" =~ ^[0-9]+$ ]]; then echo "PostgreSQL generation identity is missing or invalid"; exit 1; fi
cat > "$state/slow-command.yaml" <<YAML
schema_version: 2
fleet: {id: disposable-lab-slow}
hosts:
  - {id: slow, kind: execution, address: 127.0.0.1, transport: ssh, user: pgbackfleet, port: 2224, known_hosts_file: $state/known_hosts, resource_groups: [slow-host]}
clusters:
  - {id: cluster-slow, host_id: slow, postgres_host_id: slow, system_id: "$slow_system_id", criticality: high}
targets:
  - id: target-slow
    execution_host: slow
    cluster_id: cluster-slow
    stanza: stanza-slow
    config_path: /etc/pgbackrest/pgbackrest.conf
    policy: lab-policy
    repositories:
      - {id: repo-slow, pgbackrest_index: 1, physical_id: slow-repo, resource_groups: [slow-host]}
policies: {lab-policy: {full_max_age: 168h, observation_max_age: 48h, time_zone: UTC, estimator: p90, fallback_duration: 30m}}
resources:
  slow-host: {capacity: 1, kind: host, physical_id: slow-host}
YAML
expect_unknown slow-command --host slow --target-timeout 1s
python3 - "$state/fleet.yaml" "$state/partial-repository.yaml" <<'PY'
import sys
src, dst = sys.argv[1:]
text = open(src, encoding="utf-8").read()
needle = '      - {id: repo15-b, pgbackrest_index: 2, physical_id: shared-san, resource_groups: [shared-san]}\n'
replacement = needle + '      - {id: repo15-invalid, pgbackrest_index: 3, physical_id: shared-san, resource_groups: [shared-san]}\n'
assert needle in text
open(dst, "w", encoding="utf-8").write(text.replace(needle, replacement, 1))
PY
expect_unknown partial-repository --host pg15
sed -E 's/, system_id: "[0-9]+"//' "$state/fleet.yaml" > "$state/missing-generation.yaml"
set +e
"$bin" collect --config "$state/missing-generation.yaml" --host pg15 --json > "$state/missing-generation.json"
code=$?
set -e
if [[ $code -ne 3 ]]; then echo "missing configured PostgreSQL identity did not produce UNKNOWN (exit $code)"; exit 1; fi
python3 - "$state/missing-generation.json" <<'PY'
import json, sys
report = json.load(open(sys.argv[1], encoding="utf-8"))
observations = [o for target in report["targets"] for o in target["observations"]]
if report.get("collection_errors", []) or len(observations) != 2 or report["state"] != "UNKNOWN":
    raise SystemExit("missing generation identity was confused with a transport or normalization failure")
print("transport=success metadata=normalized:2 policy=UNKNOWN missing-generation-identity")
PY
printf 'negative-case-pass missing-generation-identity policy=UNKNOWN exit=%s %s\n' "$code" "$(date -u +%FT%TZ)"
printf '{broken json\n' > "$state/invalid.json"
set +e
"$bin" status --config "$state/fleet.yaml" --fixture "$state/invalid.json"
code=$?
set -e
if [[ $code -ne 3 ]]; then echo "invalid metadata did not produce UNKNOWN (exit $code)"; exit 1; fi
printf 'negative-case-pass invalid-metadata exit=%s %s\n' "$code" "$(date -u +%FT%TZ)"
printf 'schema_version: invalid\n' > "$state/invalid-config.yaml"
set +e
"$bin" config validate --config "$state/invalid-config.yaml"
code=$?
set -e
if [[ $code -ne 1 ]]; then echo "invalid configuration did not produce the configuration-error exit (got $code)"; exit 1; fi
printf 'negative-case-pass invalid-configuration exit=%s %s\n' "$code" "$(date -u +%FT%TZ)"
