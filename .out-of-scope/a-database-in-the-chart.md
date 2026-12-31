# Postgres inside the Helm chart

Proposed: `helm install` brings its own database, so that one command is enough.

## Why this is out of scope

Whoever installs it that way owns a database without backups or updates, and finds out when it is lost. Compose is the simple way for one server.
[ADR-0009](../docs/adr/0009-kubernetes.md) has the comparison.

## What would change this

Nothing planned. A company on Kubernetes has a Postgres, or an operator that makes one.
