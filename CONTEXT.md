# CONTEXT.md

## Overview

Vowtro is privacy that runs itself, with proof. It does the day-to-day data protection work for software
companies, first those selling to banks and enterprises, in India and abroad, while people approve every deletion. Each
law is a module: India's Digital Personal Data Protection (DPDP) Act, 2023 with the DPDP Rules, 2025, and Europe's and the
UK's GDPR. A third module gets a company ready for a SOC 2 audit.

---

## Language

**Customer** — the company that uses Vowtro. In DPDP terms, usually the Data Fiduciary.
_Avoid:_ client, tenant (except in code that isolates customers)

**Data Principal** — the person the data is about. This is the Act's own term.
_Avoid:_ data subject (except when quoting GDPR), end user

**System** — a place where a Customer keeps personal data, such as a database or a SaaS tool.
_Avoid:_ source, integration

**Connector** — the code that lets Vowtro act on one System.
_Avoid:_ plugin, adapter

**Data Map** — the list of Systems, what personal data each holds, why, and for how long.
_Avoid:_ inventory, catalogue

**Field Rule** — what a deletion does to one field on the Data Map: delete, empty, mask or keep.
A field without one is **not covered**.
_Avoid:_ policy, transformation

**Area** — the service, team or kind of tool a System belongs to. The Data Map groups by it.
_Avoid:_ group, tag

**Team deletion** — the Customer's own team deletes what Vowtro found, and Vowtro checks that it is gone. New Systems start
this way, with a login that only reads.
_Avoid:_ manual mode, read-only mode

**Waiting time** — how long an approved deletion can still be cancelled. An hour, unless the Customer changes it.
_Avoid:_ grace period, cooling-off

**Consent Record** — what a Data Principal agreed to, for which purpose, under which notice, and when.
_Avoid:_ opt-in, permission

**Consent page** — the public page that asks a Data Principal about each purpose. The same questions can sit in a
Customer's own form or a WhatsApp chat.
_Avoid:_ preference centre, landing page

**Ask** — one message that invites one person to answer. It gets one reminder. It is not a Request.
_Avoid:_ campaign, broadcast

**My choices** — the private page where a Data Principal sees and changes what they agreed to.

**Language** — one that Data Principals can read the public pages in. A page is offered in it only when no word is
missing. The **own language** is the one the Customer's team writes in.
_Avoid:_ locale, translation (that is the text, not the Language)

**Banner Choice** — what a visitor to a Customer's website answered in the cookie banner. It has a random visitor
ID and no person, so it is not a Consent Record.
_Avoid:_ cookie consent record

**Withdrawal** — a Data Principal taking back a consent. It stops use and may lead to a proposed deletion.
_Avoid:_ opt-out, unsubscribe

**Recheck** — looking again, for deleted data that has returned or for stopped use that has started again.
_Avoid:_ scan, audit

**Request** — a Data Principal asking for access, correction, erasure, or raising a grievance. Under DPDP also
a nomination. Under GDPR also an objection, a restriction or portability.
_Avoid:_ ticket, DSR, DSAR

**Answer** — what an approver writes for the Data Principal. Vowtro emails it when the Request is finished.
_Avoid:_ reply, resolution

**Copy** — what the Systems hold about a Data Principal who asked for it. An approver checks it. It is gone when the Request ends.
_Avoid:_ export, dump

**File** — the checked Copy that the Data Principal opens with a **code** or gets by hand.
_Avoid:_ report, package

**Nomination** — a Data Principal naming someone who acts for them after their death, or when they cannot.
_Avoid:_ representative (that is the Customer's, under GDPR)

**Signal** — a browser asking every website not to sell or share data (Global Privacy Control).
_Avoid:_ Do Not Track (an older header that nobody has to follow)

**Objection** — a Data Principal saying a use has to stop, though it never needed their consent. Use stops at once.

**Restriction** — pausing the use of data that stays where it is.
_Avoid:_ freeze, block

**Legal basis** — the reason GDPR allows a purpose, one of six.
_Avoid:_ lawful ground

**Processing record** — what a Customer does with personal data, for GDPR Article 30. Written from the Data Map.
_Avoid:_ RoPA, register

**Safeguard** — what protects data that a vendor handles outside the EEA.

**Control** — one thing that should be in place for a SOC 2 audit, `VC-01` to `VC-44`.
_Avoid:_ test, requirement

**Review** — a person looking at a Control and writing down what they saw. It comes due again.
_Avoid:_ audit, attestation

**Task** — one action on one System, created by a Request, a Withdrawal or a Recheck.
_Avoid:_ job (reserve for queue internals)

**Notice** — the privacy notice a Customer publishes. Vowtro drafts it from the Data Map; a person publishes it.
_Avoid:_ privacy policy

**Mark** — the words "Protected by Vowtro" on public pages, which lead to the page `/about`. Free shows them on all of them, Starter
and Growth on the cookie banner and the consent pages. Only Enterprise goes without.
_Avoid:_ watermark, badge

**Panel** — the section of Vowtro that a Customer shows inside their own **platform**, such as a CRM. Someone in it
only looks until they **confirm** with a code of their own.
_Avoid:_ widget, embed, plugin

**Team tool** — a tool the Customer's team already works in, such as Slack or Jira, where Vowtro posts Events. Nothing is
decided there.
_Avoid:_ integration, connector (reserve for Systems), channel

**Add-on** — something a Customer on Starter buys on top of the plan: Team tools, or more websites.
_Avoid:_ extra, upgrade

**Card** — a Panel about one Data Principal: what they agreed to and their Requests. It only shows.
_Avoid:_ profile, widget

**Bridge** — the small program beside Vowtro that reaches databases with only a Java driver.
_Avoid:_ gateway, proxy, agent

**Not tried yet** — said of a kind of System that was built from documentation and never ran against the real product.
_Avoid:_ beta, supported

**Sign-in provider** — the service that holds the Customer's staff accounts, such as Google or Microsoft. It says who someone
is. Their role stays in Vowtro.
_Avoid:_ IdP, SSO (in the product), directory

**Release** — one version of Vowtro as Customers get it: a folder with the image, scripts and list of parts, signed by Rivetron.
_Avoid:_ build, bundle

**Assistant** — an AI tool that reads the Data Map and the progress of Requests through `/mcp`. It sees no Data Principal
and changes nothing.
_Avoid:_ agent, bot (the WhatsApp chat is one)

**Edition** — one of the two builds. The **community** edition is free software. The **commercial** edition also holds the paid parts.
_Avoid:_ open core, pro version

**Installation code** — the 16 characters that name one installation. A licence key is made for one of them.
_Avoid:_ instance ID (that one only labels usage counts)

**Evidence** — an append-only record of what was done, when, and by whom.
_Avoid:_ log, audit trail

**Timestamp** — a signed statement by an outside service that the newest Evidence existed at a time.
_Avoid:_ notarisation, seal, stamp (in the product)

**Pause** — one switch that holds every deletion back, for all Systems.
_Avoid:_ kill switch, freeze

**Looking at rows** — reading a few rows of a System to recognise personal data. Off unless an admin allows it.
_Avoid:_ scan, classification

**Journal** — what a restored backup of Vowtro has to be told: who was deleted or said no since. Hashes, no names.
_Avoid:_ log, replication

### Relationships

- A **Customer** has one **Data Map** and many **Requests**
- A **Data Map** lists many **Systems**; a **System** has at most one **Connector**
- A **Withdrawal** ends one **Consent Record** and creates **Tasks**
- Every deletion, and every stop of use after a **Withdrawal**, has several **Rechecks**
- A **Request** has many **Tasks**; every **Task** produces **Evidence**

### Flagged ambiguities

- **Consent Manager** — a role registered with the Data Protection Board, not a consent feature.
  Vowtro is not one.
- **Deleted** — means deleted from the Systems that were checked. Never say "fully deleted".
- **Compliant** — Vowtro never says a Customer "is compliant" or "is certified". It reports
  readiness and Evidence.

---

## Design

- Follow the "Paper + Pixel" system in `tn10/src/app/globals.css`, also used by `workbench/site`:
  warm paper ground, Manrope 800 display, DM Sans text, Geist Mono labels, and one Geist Pixel
  Square word per headline.
- Vowtro keeps Rivetron's paper, type and components with its own accent: violet. Values are in `site/src/app/globals.css`. Each has a dark shade for paper and a light one for
  ink, and both pass 4.5:1 as text.
- The admin tool uses the same system, smaller and denser: labels above headings, pill buttons, and pixel type only for
  large numbers and empty pages. A Customer's full theme is for their public pages. Staff pages take only the logo and
  brand colour. All colours come from `app/ui/src/theme.ts`.
- **Motion:** the chosen tab's fill glides to the next one and its content eases in. A button that starts work shows the ring of
  eight pixels until it is done, and keeps its width. All of it holds still for people who ask for less motion.
- **Logo:** two leaves that make a tick, the kept promise. Both are built from straight edges and quarter circles, like
  the leaves in Rivetron's R and Proofload's P. Rivetron is the autumn leaf, Vowtro is spring. `logo.svg` at the
  root follows Rivetron's template: a 200 by 200 tile, corners of 20, one colour, a pressed-in shadow. Base
  `#1F1230`, mark `#B28FF5`. Copies are `site/public/logo.svg`, `site/src/app/icon.svg`, `site/src/app/favicon.ico`
  and `app/ui/public/icon.svg`, and `LOGO` in `docs/explainer/src/machine.mjs` holds its path. It never means
  "compliant" or "certified".
- **Designation:** Vowtro is `VTO-02`. Rivetron is `RVT-01`. Requests are numbered `VTO-00001`, optional modules
  `VTO-02.1` onwards, SOC 2 controls `VC-01` onwards, and API keys start with `vto_`.
- **Jokes** may go in the console, the 404 page, database comments and hidden commands. Never in evidence, reports,
  emails, alerts or the request form: those belong to the customer.
- Rivetron colours, for its own sites: base `#341E13`, accent `#CA752B`.
- Rivetron's accent is about 3:1 on the paper ground, so do not use it for small text there. Use it for
  fills, marks and large type, or for text on the dark base.

---

## Stack

Proposed in [ADR-0001](docs/adr/0001-portable-stack.md): Go, Postgres and React in one container.
