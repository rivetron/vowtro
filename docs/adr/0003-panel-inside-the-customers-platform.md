# 🪟 ADR-0003: A panel inside the customer's platform

> _We give customers a ready section for their own CRM or internal tool. Their platform says who is there. Vowtro decides what that person may do._

| Field           | Value |
| --------------- | ----- |
| **Status**      | `Proposed` |
| **Date**        | 2026-12-27 |
| **Deciders**    | Tejas Nikhar |
| **Consulted**   | — |
| **Supersedes**  | — |
| **Related**     | [ADR-0002](0002-one-instance-per-customer.md) · [Integration guide](../integrate.md#show-vowtro-inside-your-own-platform) · [Security](../security.md#inside-another-platform) |

---

## 🔍 Context

- Teams work in their CRM or internal tool, and do not want one more place to sign in.
- The section has to look like the tool around it: colours, font, corners, icons, light and dark.
- Roles, two-step sign-in and evidence exist in Vowtro. Building them again in each customer's tool would be weeks of work and easy to get wrong.
- No API key can approve a deletion. That has to stay true.
- Browsers hold back cookies inside another site, so our sign-in cookie does not work there.

---

## ✅ Decision

We will ship `panel.js`, an element that shows Vowtro in a frame. The customer's server asks for a one-hour token with an API key and the email address of whoever is signed in there. The token only lets people look. An approver enters a code from their own authenticator app to act, and that gives the frame a new token which the page around it never sees.

Roles stay in Vowtro. The panel never gives more than an approver's rights, so setting Vowtro up stays in Vowtro.

---

## 🔀 Alternatives considered

### Webhooks and an API only

- **Summary** — The customer builds the whole screen.
- **Rejected because** — They would build the request list, approval, roles and evidence again. It stays possible for reading and for opening requests, and suits a customer who only wants a badge or a number.

### The customer's platform sends the role

- **Summary** — Their server says "this is an approver" and Vowtro believes it.
- **Rejected because** — A leaked key or a hacked CRM could then approve deletions. The evidence would name someone Vowtro never checked.

### Components that run in the customer's page, without a frame

- **Summary** — A React package or web components that draw straight into their page.
- **Rejected because** — Any script on that page could read personal data and press buttons. It would also tie us to their framework and their styles.

### Single sign-on first

- **Summary** — SAML or OpenID Connect, and a link instead of a section.
- **Rejected because** — It answers another need. It removes a password but not the second place to work. Both can exist.

---

## ⚖️ Consequences

**Positive**

- About 20 lines for the customer, and updates reach them with the next image.
- One set of roles, one team list and one evidence chain, which says "Meera Iyer in Harbour CRM".
- Every route is tested for the panel too, so a new one cannot open up by accident.

**Negative / trade-offs**

- People need an entry under Team with the same email address.
- Approvers enter a code once an hour.
- A customer whose platform is hacked shows its attacker what a viewer sees. If the attacker also tricks an approver into typing a code into a false box, they could approve.

**Follow-ups**

- [x] Decide which plans include it: Growth and Enterprise, on 2026-12-27
- [ ] Passkeys instead of codes, which cannot be typed into a false box
- [ ] A card for one customer's record, with their consents and open requests

---

## 🗒️ Changelog

| Date         | Author       | Change   |
| ------------ | ------------ | -------- |
| 2026-12-27   | Tejas Nikhar | Proposed |
