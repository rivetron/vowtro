# 🧱 ADR-0006: Outside timestamps for the Evidence

> _Once a day, an outside clock signs the newest Evidence entry, if the customer wants it._

| Field           | Value |
| --------------- | ----- |
| **Status**      | `Accepted` |
| **Date**        | 2026-12-28 |
| **Deciders**    | Tejas Nikhar |
| **Consulted**   | — |
| **Supersedes**  | — |
| **Related**     | [Security](../security.md) |

---

## 🔍 Context

- Each Evidence entry is hashed with the installation's key and covers the one before it. Edits show.
- Whoever has the database and the key can still remove the newest entries, or write all of them again.
- Vowtro promises that a customer's server never has to call out.

---

## ✅ Decision

We will let an admin choose a timestamp service that speaks **RFC 3161**. Once a day, when there is something new, Vowtro sends it a SHA-256 of the newest entry's hash and keeps the signed answer. Nothing else leaves the server. It is off by default.

Checking the Evidence also checks each stamp. If the entry it covers is missing or different, Vowtro says so. Each stamp also goes out as an event, so that a copy can live where the operator cannot reach it.

---

## 🔀 Alternatives considered

### A public transparency log

- **Summary** — Write each hash to a log such as Rekor, or run our own.
- **Rejected because** — An own log needs outside witnesses to mean more than a stamp. A public one tells the world when a customer is busy.

### OpenTimestamps

- **Summary** — Free, and anchored in Bitcoin.
- **Rejected because** — Proof takes hours to complete, and lawyers and auditors know RFC 3161.

### Only exporting by hand

- **Summary** — What Vowtro has today.
- **Rejected because** — Nobody does it regularly.

---

## ⚖️ Consequences

**Positive**

- An auditor can check a stamp with `openssl`, without Vowtro.
- Any service works, so the customer can choose one they trust.

**Negative / trade-offs**

- A stamp proves when an entry existed, not that it was true.
- Entries since the last stamp are only covered by the chain.
- Someone who removes both entries and stamps is only caught by a copy kept elsewhere.

**Follow-ups**

- [ ] Name one or two services in the documents after reading their terms

---

## 🗒️ Changelog

| Date         | Author | Change |
| ------------ | ------ | ------ |
| 2026-12-28 | Tejas Nikhar | Proposed |
| 2026-12-28 | Tejas Nikhar | Accepted |
