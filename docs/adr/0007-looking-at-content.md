# 🧱 ADR-0007: Looking at content, one System at a time

> _Vowtro may read a sample of values to find personal data, where an admin switched it on, and keeps none of them._

| Field           | Value |
| --------------- | ----- |
| **Status**      | `Accepted` |
| **Date**        | 2026-12-28 |
| **Deciders**    | Tejas Nikhar |
| **Consulted**   | — |
| **Supersedes**  | — |
| **Related**     | [Connect your systems](../integrate.md) |

---

## 🔍 Context

- Vowtro suggests fields by their names. It misses `notes` and `col_7`.
- The documents promise that it reads names, never the data.
- Reading content is what makes discovery tools hard to approve at a customer.

---

## ✅ Decision

We will add looking at content as a switch on each System, **off by default**. When it is on, Vowtro reads up to 200 rows of each table once a day, tests the values in memory, and keeps only the kind of data, how many values matched and how many it read.

It never writes "no personal data". It says what it did not see, and in how many rows. Switching it on or off is in the Evidence. The promise in the documents changes to: names only, unless you switch this on.

A matching check digit is not proof. In a simulation, 10.1% of Indian mobile numbers written with 91 passed the check for Aadhaar numbers. Phone numbers are tested first, and most of a column has to match.

---

## 🔀 Alternatives considered

### Names only

- **Summary** — Keep the promise as it is.
- **Rejected because** — Missed fields are the main reason a deletion leaves something behind.

### A language model or Presidio

- **Summary** — Also finds names in free text.
- **Rejected because** — It needs another large part, is tied to languages and has many false hits. It could also send data elsewhere.

---

## ⚖️ Consequences

**Positive**

- Unclear columns are found, and a map can be checked against reality.

**Negative / trade-offs**

- Values pass through Vowtro's memory. A customer has to be comfortable with that.
- Rare values in a large table are missed.
- It works for SQL databases and MongoDB first.

**Follow-ups**

- [ ] Measure false hits on a real customer's database

---

## 🗒️ Changelog

| Date         | Author | Change |
| ------------ | ------ | ------ |
| 2026-12-28 | Tejas Nikhar | Proposed |
| 2026-12-28 | Tejas Nikhar | Accepted |
