# 🧱 ADR-0009: Kubernetes with an outside Postgres

> _We offer a Helm chart for the app, and leave the database to the operator._

| Field           | Value |
| --------------- | ----- |
| **Status**      | `Accepted` |
| **Date**        | 2026-12-28 |
| **Deciders**    | Tejas Nikhar |
| **Consulted**   | — |
| **Supersedes**  | — |
| **Related**     | [ADR-0001](0001-portable-stack.md) · [ADR-0002](0002-one-instance-per-customer.md) |

---

## 🔍 Context

- 8 of 12 comparable projects offer an official Helm chart. Vowtro has none.
- [ADR-0001](0001-portable-stack.md) turned down building Vowtro as many services on Kubernetes. It said nothing against running the one image there.
- Free Postgres charts have become hard to rely on, and larger projects have stopped bundling a database.
- Sign-in limits were counted in each copy, so two copies allowed twice as many tries.

---

## ✅ Decision

We will keep a small Helm chart in `deploy/chart`. It runs the same image as `serve` and `worker`, updates the tables in a job before each upgrade, and meets the "restricted" pod rules. It **requires** a Postgres address and an existing Secret, and makes neither.

The limits on sign-ins, codes, emails and the public form move into Postgres, so that they hold across copies.

---

## 🔀 Alternatives considered

### A chart that brings its own Postgres

- **Summary** — One command and it runs.
- **Rejected because** — Whoever installs it that way owns a database without backups. Compose is the simple way.

### Plain YAML files

- **Summary** — Nothing to learn.
- **Rejected because** — Everyone would change them by hand and lose that at each update.

### Leave it out until someone asks

- **Summary** — What the research suggests as the second step.
- **Rejected because** — Tejas wants the infrastructure to be no weaker than the alternatives, and this is the gap that comparisons show first.

---

## ⚖️ Consequences

**Positive**

- The web app can run in two copies, and updates without a gap.

**Negative / trade-offs**

- One more way to install that every release has to be tried on.
- Two limits that only keep a page from being flooded still count in each copy: opening My choices, and going to the sign-in provider.

**Follow-ups**

- [x] Put the chart into each signed release
- [ ] Publish the chart next to the images, once there is a registry

---

## 🗒️ Changelog

| Date         | Author | Change |
| ------------ | ------ | ------ |
| 2026-12-28 | Tejas Nikhar | Proposed |
| 2026-12-28 | Tejas Nikhar | Accepted |
