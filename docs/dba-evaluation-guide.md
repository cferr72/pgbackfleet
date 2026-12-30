# Independent DBA evaluation guide

1. Build locally with Go 1.26.12 or newer and start `./run-demo.sh`; note terminal type and size.
2. Inspect the 50-cluster Fleet screen, search for a cluster, cycle sort/grouping, open detail, and inspect PITR's four explicit unknown statements.
3. Start `./run-demo.sh --clusters 250`; observe startup, filtering and rendering without connecting infrastructure.
4. Review the limitations in `security-and-limitations.md`, scheduler ADR, and history provenance docs.
5. If providing longitudinal evidence, obtain explicit organizational authorization first, follow `longitudinal-ingestion.md`, and share only reviewed sanitized copies.
6. Report confusing labels, false-health interpretations, navigation friction, and features that would materially improve DBA review. Do not run against production or grant operational access for this evaluation.
