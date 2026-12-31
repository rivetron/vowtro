# 🧱 ADR-0008: Backups that remember later deletions

> _A small extra container makes, tries out and sends away backups, and keeps a journal of what came after each one._

| Field           | Value |
| --------------- | ----- |
| **Status**      | `Accepted` |
| **Date**        | 2026-12-28 |
| **Deciders**    | Tejas Nikhar |
| **Consulted**   | — |
| **Supersedes**  | — |
| **Related**     | [Self-hosting](../self-hosting.md) |

---

## 🔍 Context

- `backup.sh` makes an encrypted `pg_dump` when someone runs it. Nobody is told when nobody does.
- Restoring one forgets the deletions and withdrawn consents since then. A person who said no could be written to again.
- The app's image has no shell and no `pg_dump`, and should stay that way.

---

## ✅ Decision

We will add an optional `backup` container: Postgres's own image with the `vowtro` program in it. Each night it runs `pg_dump`, restores the result into a scratch database, checks the Evidence there, encrypts the file as `backup.sh` does, and sends it to any S3 storage.

Every few minutes it also writes a **journal**, if something changed: keyed hashes of deleted people, Requests that ended and consents that were withdrawn. It holds no names or addresses. After a restore, `restore.sh` applies the newest journal and lists the Requests that are missing.

It only adds to the storage and never removes anything there. Whoever takes over the server must not be able to delete the backups with it.

---

## 🔀 Alternatives considered

### Continuous archiving with pgBackRest or WAL-G

- **Summary** — Restores to any moment, so nothing is forgotten.
- **Rejected because** — Much more to run and to understand. Whoever has it already can go on using it.

### A backup format of our own, written by the app

- **Summary** — No extra container.
- **Rejected because** — `pg_dump` is better tested than anything we would write.

---

## ⚖️ Consequences

**Positive**

- A backup that cannot be restored is noticed the night it is made.
- Files from `backup.sh` and from the container open the same way.

**Negative / trade-offs**

- The container has the owner's password and the secret key.
- Whatever came after the last journal is still lost. It is minutes, not a day.
- The trial needs room for a second copy of the database.

**Follow-ups**

- [ ] Try it with a real storage provider

---

## 🗒️ Changelog

| Date         | Author | Change |
| ------------ | ------ | ------ |
| 2026-12-28 | Tejas Nikhar | Proposed |
| 2026-12-28 | Tejas Nikhar | Accepted |
