# 🧱 ADR-0002: One instance per customer

> _Every customer gets their own containers, database and key, whether we host it or they do._

| Field           | Value |
| --------------- | ----- |
| **Status**      | `Accepted` |
| **Date**        | 2026-12-23 |
| **Deciders**    | Tejas Nikhar |
| **Consulted**   | — |
| **Supersedes**  | — |
| **Related**     | [ADR-0001](0001-portable-stack.md) · [Self-hosting](../self-hosting.md) |

---

## 🔍 Context

- Customers either run the image themselves or ask us to run it.
- Vowtro holds credentials that can delete personal data, so mixing customers up would be the worst possible bug.
- One person runs it at first.

---

## ✅ Decision

We will run one instance per customer from the same image. There is no customer column in the database and no code that switches between customers.

---

## 🔀 Alternatives considered

### One shared installation for all customers

- **Summary** — One app and database, with every row marked by customer.
- **Rejected because** — One missing filter would expose or delete another customer's data. Self-hosted customers would carry code they never use.

---

## ⚖️ Consequences

**Positive**

- Containers and databases keep customers apart, not application code.
- A customer can move between our server and theirs with a backup and their key.
- Upgrades and mistakes affect one customer at a time.

**Negative / trade-offs**

- Each customer uses their own memory and Postgres.
- Upgrades must run once per customer. This needs automation somewhere past ten customers.

**Follow-ups**

- [ ] Measure memory per instance before pricing hosted plans

---

## 🗒️ Changelog

| Date         | Author       | Change   |
| ------------ | ------------ | -------- |
| 2026-12-23   | Tejas Nikhar | Accepted |
