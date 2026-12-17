#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"
go_bin="${GO:-$(command -v go || true)}"
if [[ -z "$go_bin" && -x /home/claudio/.local/opt/go1.27.5/go/bin/go ]]; then go_bin=/home/claudio/.local/opt/go1.27.5/go/bin/go; fi
if [[ -z "$go_bin" ]]; then echo "Go 1.25+ is required to run pgBackFleet against the disposable lab"; exit 1; fi
state="$PWD/state"
mkdir -p "$state"
chmod 700 "$state"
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
cat > "$state/fleet.yaml" <<'YAML'
schema_version: 2
fleet: {id: disposable-lab}
hosts:
  - {id: pg15, kind: execution, address: 127.0.0.1, transport: ssh, user: pgbackfleet, port: 2222, known_hosts_file: LAB_KNOWN_HOSTS, resource_groups: [shared-san, pg15-host]}
  - {id: pg17, kind: execution, address: 127.0.0.1, transport: ssh, user: pgbackfleet, port: 2223, known_hosts_file: LAB_KNOWN_HOSTS, resource_groups: [shared-san, pg17-host]}
clusters:
  - {id: cluster15, host_id: pg15, postgres_host_id: pg15, criticality: high}
  - {id: cluster17, host_id: pg17, postgres_host_id: pg17, criticality: high}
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
YAML
sed -i "s|LAB_KNOWN_HOSTS|$state/known_hosts|g" "$state/fleet.yaml"
eval "$(ssh-agent -s)"
trap 'ssh-agent -k >/dev/null 2>&1 || true' EXIT
ssh-add "$state/id_ed25519"
printf 'lab-collect %s\n' "$(date -u +%FT%TZ)"
"$go_bin" -C .. run ./cmd/pgbackfleet config validate --config lab/state/fleet.yaml
"$go_bin" -C .. run ./cmd/pgbackfleet collect --config lab/state/fleet.yaml
printf 'lab-seeded %s\n' "$(date -u +%FT%TZ)"
printf 'known_hosts: %s\nfleet config: %s/fleet.yaml\n' "$state/known_hosts" "$state"
