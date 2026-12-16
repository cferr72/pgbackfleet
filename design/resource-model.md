# Resource groups

Resource IDs are stable inventory entities, independent of names/hosts: host, cluster, repository, storage group, network group, optional CPU and IO group. A cluster can have several storage/network groups. Group limits are capacity units (jobs or weighted units), with explicit per-job demand. Default group membership should be unknown until configured; do not guess SAN layout or cloud egress topology from DNS.

Example:

```yaml
scheduler:
  max_concurrent_global: 6
  default_max_concurrent_per_host: 1
resource_groups:
  shared_storage_a: {kind: storage, max_concurrent: 2}
  remote_network_b: {kind: network, max_concurrent: 1}
repositories:
  repo01: {max_concurrent: 3, resource_groups: [shared_storage_a, remote_network_b]}
clusters:
  ledger-a: {host: pg-a, stanza: ledger-a, repository: repo01,
    resource_groups: [shared_storage_a, remote_network_b]}
```

Resource usage model v1 is discrete jobs/capacity; bytes/sec, IO queue depth, CPU and WAL archive are observe-only thresholds until measurements are validated. Do not add utilization-based admission control using sparse or delayed metrics. Run a safety reserve for WAL archiving (and streaming replicas) because backup may compete with archive-push and checkpoint IO. Handle queue saturation, failed archive pushes and pgBackRest `archive-push-queue-max` behavior as critical alerts; WAL loss is not a scheduler backlog to conceal.

When a resource group is unknown or telemetry stale, surface UNKNOWN and follow policy: Observe reports uncertainty; Recommend proposes alternatives; Orchestrate fails closed for configured critical groups.
