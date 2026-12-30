#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"
go_bin="${GO:-$(command -v go || true)}"
if [[ -z "$go_bin" ]]; then echo "Go 1.26.12+ is required to run pgBackFleet against the disposable lab"; exit 1; fi
state="$PWD/state"
mkdir -p "$state"
chmod 700 "$state"
rm -f "$state/history.sqlite" "$state/history.sqlite-wal" "$state/history.sqlite-shm"
log="$state/lab.log"
exec > >(tee -a "$log") 2>&1
printf 'lab-start %s\n' "$(date -u +%FT%TZ)"
if [[ ! -f "$state/id_ed25519" ]]; then ssh-keygen -q -t ed25519 -N '' -f "$state/id_ed25519"; fi
cp "$state/id_ed25519.pub" "$state/authorized_keys"
chmod 600 "$state/authorized_keys"
for id in pg15 pg17 slow; do
cat > "$state/$id.conf" <<CONF
[global]
repo1-path=/repo/$id/repo1
repo2-path=/repo/$id/repo2
repo1-retention-full=2
repo2-retention-full=2
archive-async=n
log-level-file=off
log-level-console=off
[$([[ $id == pg15 ]] && echo stanza15 || ([[ $id == pg17 ]] && echo stanza17 || echo stanza-slow))]
pg1-path=/var/lib/postgresql/data
CONF
chmod 644 "$state/$id.conf"
done
docker compose -f compose.yaml up -d --build
for service in pg15 pg17 slow; do
  ready=0
  for attempt in $(seq 1 60); do
    if docker compose -f compose.yaml exec -T "$service" pg_isready -U postgres >/dev/null 2>&1; then ready=1; break; fi
    sleep 1
  done
  if [[ $ready -ne 1 ]]; then echo "PostgreSQL in $service did not become ready"; exit 1; fi
done
pg15_system_id="$(docker compose -f compose.yaml exec -T pg15 psql -U postgres -Atqc 'SELECT system_identifier FROM pg_control_system()' | tr -d '\r\n')"
pg17_system_id="$(docker compose -f compose.yaml exec -T pg17 psql -U postgres -Atqc 'SELECT system_identifier FROM pg_control_system()' | tr -d '\r\n')"
slow_system_id="$(docker compose -f compose.yaml exec -T slow psql -U postgres -Atqc 'SELECT system_identifier FROM pg_control_system()' | tr -d '\r\n')"
for system_id in "$pg15_system_id" "$pg17_system_id" "$slow_system_id"; do
  if [[ ! "$system_id" =~ ^[0-9]+$ ]]; then echo "PostgreSQL generation identity is missing or invalid"; exit 1; fi
done
: > "$state/known_hosts"
for entry in 'pg15 2222 stanza15' 'pg17 2223 stanza17' 'slow 2224 stanza-slow'; do
  read -r service port stanza <<<"$entry"
  hostkey="$(docker compose -f compose.yaml exec -T "$service" cat /etc/ssh/ssh_host_ed25519_key.pub | tr -d '\r\n')"
  printf '[127.0.0.1]:%s %s\n' "$port" "$hostkey" >> "$state/known_hosts"
  docker compose -f compose.yaml exec -T -u postgres "$service" pgbackrest --config=/etc/pgbackrest/pgbackrest.conf --stanza="$stanza" stanza-create
  docker compose -f compose.yaml exec -T -u postgres "$service" pgbackrest --config=/etc/pgbackrest/pgbackrest.conf --stanza="$stanza" --repo=1 --type=full backup
  docker compose -f compose.yaml exec -T -u postgres "$service" pgbackrest --config=/etc/pgbackrest/pgbackrest.conf --stanza="$stanza" --repo=2 --type=full backup
done
chmod 600 "$state/known_hosts"
cat > "$state/fleet.yaml" <<YAML
schema_version: 2
fleet: {id: disposable-lab}
hosts:
  - {id: pg15, kind: execution, address: 127.0.0.1, transport: ssh, user: pgbackfleet, port: 2222, known_hosts_file: LAB_KNOWN_HOSTS, resource_groups: [shared-san, pg15-host]}
  - {id: pg17, kind: execution, address: 127.0.0.1, transport: ssh, user: pgbackfleet, port: 2223, known_hosts_file: LAB_KNOWN_HOSTS, resource_groups: [shared-san, pg17-host]}
clusters:
  - {id: cluster15, host_id: pg15, postgres_host_id: pg15, system_id: "$pg15_system_id", criticality: high}
  - {id: cluster17, host_id: pg17, postgres_host_id: pg17, system_id: "$pg17_system_id", criticality: high}
targets:
  - id: target15
    execution_host: pg15
    cluster_id: cluster15
    stanza: stanza15
    config_path: /etc/pgbackrest/pgbackrest.conf
    policy: lab-policy
    repositories:
      - {id: repo15-a, pgbackrest_index: 1, physical_id: shared-san, resource_groups: [shared-san]}
      - {id: repo15-b, pgbackrest_index: 2, physical_id: shared-san, resource_groups: [shared-san]}
  - id: target17
    execution_host: pg17
    cluster_id: cluster17
    stanza: stanza17
    config_path: /etc/pgbackrest/pgbackrest.conf
    policy: lab-policy
    repositories:
      - {id: repo17-a, pgbackrest_index: 1, physical_id: shared-san, resource_groups: [shared-san]}
      - {id: repo17-b, pgbackrest_index: 2, physical_id: shared-san, resource_groups: [shared-san]}
policies: {lab-policy: {full_max_age: 168h, observation_max_age: 48h, time_zone: UTC, estimator: p90, fallback_duration: 30m}}
resources:
  shared-san: {capacity: 2, kind: storage, physical_id: shared-san}
  pg15-host: {capacity: 1, kind: host, physical_id: pg15-host}
  pg17-host: {capacity: 1, kind: host, physical_id: pg17-host}
existing_schedules:
  - {target: target15, repository: repo15-a, backup_type: full, at: "02:15", time_zone: UTC}
YAML
sed -i "s|LAB_KNOWN_HOSTS|$state/known_hosts|g" "$state/fleet.yaml"
eval "$(ssh-agent -s)"
trap 'ssh-agent -k >/dev/null 2>&1 || true' EXIT
ssh-add "$state/id_ed25519"
printf 'lab-collect %s\n' "$(date -u +%FT%TZ)"
"$go_bin" -C .. build -trimpath -o "$state/pgbackfleet" ./cmd/pgbackfleet
"$state/pgbackfleet" config validate --config "$state/fleet.yaml"
collect_status=0
set +e
"$state/pgbackfleet" collect --config "$state/fleet.yaml" --ingest-history --history-db "$state/history.sqlite" --json > "$state/collect.json"
collect_status=$?
classify_status=0
python3 check-collection.py "$state/collect.json" 4
classify_status=$?
set -e
if [[ $collect_status -ne $classify_status ]]; then
  echo "collection exit $collect_status disagrees with transport/metadata/policy classification $classify_status"
  exit 1
fi
if [[ $classify_status -ne 0 ]]; then exit "$classify_status"; fi
printf 'lab-collection-complete targets=2 repositories=4 policy=PASS-or-WARNING %s\n' "$(date -u +%FT%TZ)"
"$state/pgbackfleet" schedule recommend --config "$state/fleet.yaml" --history "$state/history.sqlite" --horizon 30d --format json > "$state/schedule.json"
python3 check-schedule.py "$state/schedule.json"
printf 'lab-advisory-schedule-complete %s\n' "$(date -u +%FT%TZ)"
printf 'lab-seeded %s\n' "$(date -u +%FT%TZ)"
printf 'known_hosts: %s\nfleet config: %s/fleet.yaml\n' "$state/known_hosts" "$state"
