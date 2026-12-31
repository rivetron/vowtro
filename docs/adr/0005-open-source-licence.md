# 🧱 ADR-0005: AGPL for Vowtro, with a name that stays

> _Vowtro becomes free software under AGPL-3.0, keeps "Protected by Vowtro", and has a commercial edition with the paid parts._

| Field           | Value |
| --------------- | ----- |
| **Status**      | `Accepted` |
| **Date**        | 2026-12-28 |
| **Deciders**    | Tejas Nikhar |
| **Consulted**   | TBD: a lawyer |
| **Supersedes**  | — |
| **Related**     | [Licensing](../../LICENSING.md) |

---

## 🔍 Context

- Tejas wants Vowtro to be open source. Until now it was closed, and a licence key switched plans on.
- Tejas also wants "Protected by Vowtro" to stay on Free and Growth, and nobody to be able to take it off in the frontend.
- Only licences approved by the Open Source Initiative may honestly be called open source. All of them let people change the program.
- Section 7(b) of the AGPL lets an author ask that legal notices and author attributions are kept. The [Free Software Foundation said in April 2026](https://www.fsf.org/blogs/licensing/agpl-is-not-a-tool-for-taking-freedom-away) that a duty to keep a **logo** goes too far, and that anyone may remove such a term. No court has settled where the line is.
- The cookie banner, `consent.js` and `panel.js` run on customers' own websites.
- The EU's Cyber Resilience Act treats a free open source edition more lightly than a paid product.

---

## ✅ Decision

We will license everything that is not a paid part under **AGPL-3.0 with additional terms**: keep the words "Protected by Vowtro" and the page of legal notices they lead to, mark changed versions as changed, and take no rights to our names. The terms ask for words, never for the logo.

The scripts for customers' websites are under the same licence, with a **permission** that a website which loads them is not covered.

The paid parts are files with `.ee.` in their name under a **commercial licence**: the server side of the Panel, Team tools, more than one website, licence keys, and leaving out the Mark. We will make **two builds** from one repository. The community edition does not hold those files.

No feature that is free today becomes paid.

---

## 🔀 Alternatives considered

### MIT for the scripts on customers' websites

- **Summary** — The first draft of this ADR proposed it, so that no website has to think about the AGPL.
- **Rejected because** — Anyone could publish a banner without the Mark. The permission solves the same worry.

### MIT or Apache-2.0 for everything

- **Summary** — The widest use, also at companies that refuse AGPL.
- **Rejected because** — Anyone could host a closed copy. Vowtro has no other business to live from.

### Fair Core License or Elastic License 2.0

- **Summary** — The source is readable, and the licence itself forbids taking out notices and licence keys. This protects the Mark best.
- **Rejected because** — Neither is open source. It is the way to go if keeping the Mark ever matters more than those two words.

### A separate folder for the paid parts

- **Summary** — Easier to see at a glance.
- **Rejected because** — The paid parts use the inside of the same Go package. Moving them would open that inside to everything. Others mark files with `.ee.` too, and a test keeps the two apart.

---

## ⚖️ Consequences

**Positive**

- Buyers can read the code that deletes, and build it themselves.
- Whoever offers a changed Vowtro to others has to publish the changes.
- A website cannot hide or remove the Mark by accident or with a few lines of style or script.

**Negative / trade-offs**

- Someone who changes the source, or loads code before ours, can still take the Mark out. Then the licence is the protection, and for the AGPL part it is untested in court.
- Growth can no longer sell "without our name".
- Some companies refuse AGPL. They need the commercial edition.
- A published version stays available for good.

**Follow-ups**

- [x] Check every dependency's licence against AGPL and commercial use
- [x] Split off the paid parts and make two builds
- [ ] A lawyer reads the commercial licence and the additional terms, and Rivetron's ownership of all code is put in writing
- [ ] Start the public repository with a fresh history, after a scan for secrets

---

## 🗒️ Changelog

| Date         | Author | Change |
| ------------ | ------ | ------ |
| 2026-12-28 | Tejas Nikhar | Proposed |
| 2026-12-28 | Tejas Nikhar | Accepted, after changes: the scripts are not under MIT, and the paid parts are marked files instead of a folder |
