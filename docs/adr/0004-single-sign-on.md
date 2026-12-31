# 🔑 ADR-0004: Single sign-on with OpenID Connect

> _People sign in with the account they have at work. The provider says who they are. Vowtro decides what they may do._

| Field           | Value |
| --------------- | ----- |
| **Status**      | `Proposed` |
| **Date**        | 2026-12-27 |
| **Deciders**    | Tejas Nikhar |
| **Consulted**   | — |
| **Supersedes**  | — |
| **Related**     | [ADR-0002](0002-one-instance-per-customer.md) · [ADR-0003](0003-panel-inside-the-customers-platform.md) · [Setup](../self-hosting.md#sign-in-with-the-companys-account) · [Security](../security.md#signing-in-with-the-companys-account) |

---

## 🔍 Context

- Larger buyers ask for it. Closing someone's account at work should also close their way into Vowtro.
- Approvers must have a second step, and their roles decide who can delete data.
- Each customer has an installation of their own, so one provider for each is enough.
- Installations run on customers' servers. There is no Rivetron service in between that could do the sign-in.

---

## ✅ Decision

We will support one OpenID Connect provider for each installation, on every plan, with the authorization code flow, PKCE, state and nonce. We use `coreos/go-oidc` to check what the provider sends.

- Someone needs an entry under Team first. The first sign-in matches the confirmed email address, and every later one matches the provider's own number for the account.
- Roles stay in Vowtro. Nothing the provider sends can change one.
- Approvers and admins still enter a code from their app, unless an admin says that the provider asks everyone for a second step.
- An admin may switch passwords off, but only after signing in through the provider. A command on the server switches them on again.
- A sign-in this way lasts 12 hours at most.

---

## 🔀 Alternatives considered

### SAML

- **Summary** — The older standard, which some large companies still ask for.
- **Rejected because** — Google, Microsoft, Okta, Zoho and Keycloak all speak OpenID Connect. SAML signs XML, which has a long history of holes. Look at it again when a buyer cannot do without it.

### A login service beside Vowtro, such as Keycloak or Dex

- **Summary** — It would speak every protocol.
- **Rejected because** — Every customer would run, update and secure one more server.

### Make accounts by themselves at the first sign-in

- **Summary** — Anyone from the company's directory gets in as a viewer.
- **Rejected because** — Requests hold personal matters. Who may see them should be a choice.

### Only on Enterprise

- **Summary** — Many vendors charge extra for it.
- **Rejected because** — A safer way in should not cost more. The code is the same either way, so this is easy to change.

---

## ⚖️ Consequences

**Positive**

- One password less for each person, and leaving the company closes the door.
- The sign-in address is the only new thing that strangers can reach, and it is limited per network.

**Negative / trade-offs**

- Someone who leaves can stay signed in for up to 12 hours, unless they are disabled under Team too.
- The provider's admins can sign in as anyone who has linked an account there.
- Vowtro calls the provider's address, which an admin enters. It gets the same protection as connections.
- People still have to be added by hand.

**Follow-ups**

- [ ] Try it with a real Google Workspace and a real Microsoft directory. So far only our own test provider was used
- [ ] SCIM, so that accounts are added and removed by themselves, when a customer asks
- [ ] Tell Vowtro at once when someone signs out at the provider

---

## 🗒️ Changelog

| Date         | Author       | Change   |
| ------------ | ------------ | -------- |
| 2026-12-27   | Tejas Nikhar | Proposed |
