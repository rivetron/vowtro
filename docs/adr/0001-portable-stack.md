# 🧱 ADR-0001: One portable build on Go and Postgres

> _Vowtro runs as one container image plus Postgres, so it can move between clouds or onto a customer's server._

| Field           | Value |
| --------------- | ----- |
| **Status**      | `Accepted` |
| **Date**        | 2026-12-22 |
| **Deciders**    | Tejas Nikhar |
| **Consulted**   | — |
| **Supersedes**  | — |
| **Related**     | — |

---

## 🔍 Context

- One person builds and runs Vowtro at first, on a very small budget.
- The PRD requires the same build hosted and self-hosted, installed with Docker Compose.
- The author wants to change clouds without rewriting, and to hand the code to a team later.
- Tasks need retries, schedules and evidence that agree with each other after a crash.
- Rivetron's Cortex, Comet and Tether are written in Go. Its websites use Next.js.

---

## ✅ Decision

We will build one Go application, split into modules inside one codebase, shipped as one container image. The image runs as a web server or a background worker, chosen by a command.

- **Postgres** holds application data, the job queue and evidence. A Task and its Evidence are saved in one transaction.
- **The interface** is React, built to static files and served by the Go application.
- **Files** go through the S3 API, which many providers and self-hosted servers support.
- **Email** goes through SMTP. **Login** uses standard OpenID Connect where a customer has it.
- **Settings** come from environment variables. **Telemetry** uses OpenTelemetry.
- **No cloud-only service** may be required to run Vowtro.

---

## 🔀 Alternatives considered

### NestJS and TypeScript

- **Summary** — One language for the interface and server, with existing workbench skills.
- **Rejected because** — Go gives a small single binary that is easier for customers to run. This is the closest alternative. Choose it if you build noticeably faster in it.

### Managed cloud services

- **Summary** — Functions, managed queues and a cloud database.
- **Rejected because** — Cheap to start, but hard to move or self-host.

### Kubernetes and microservices

- **Summary** — Separate services from day one.
- **Rejected because** — Too much to operate for one person and a few customers.

---

## ⚖️ Consequences

**Positive**

- Moving clouds means moving one image, one database and one bucket.
- Self-hosted customers run what we run.
- New modules reuse accounts, jobs and evidence.

**Negative / trade-offs**

- We run and patch more ourselves than with managed services.
- A Postgres queue will need replacing at very high volume.
- Go and TypeScript are both needed.

**Follow-ups**

- [x] Accept, or change to NestJS
- [x] Jobs: a small queue inside the app, so a Task, its Evidence and its job are saved together
- [ ] Add OpenID Connect, S3 files and OpenTelemetry when a customer needs them. None is built yet

---

## 🗒️ Changelog

| Date         | Author       | Change   |
| ------------ | ------------ | -------- |
| 2026-12-22   | Tejas Nikhar | Proposed |
| 2026-12-23   | Tejas Nikhar | Accepted |
