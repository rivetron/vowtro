<p align="center">
  <img src="logo.svg" alt="Vowtro Logo">
</p>

# Vowtro

![Go Version](https://img.shields.io/badge/Go-1.27-00ADD8?logo=go&logoColor=white)
![Postgres](https://img.shields.io/badge/Postgres-18-4169E1?logo=postgresql&logoColor=white)
![React](https://img.shields.io/badge/React-19-61DAFB?logo=react&logoColor=white)
![Next.js](https://img.shields.io/badge/Next.js-16-000000?logo=nextdotjs&logoColor=white)
![Commitlint](https://img.shields.io/badge/Commitlint-enforced-000000?logo=commitlint&logoColor=white)
![License](https://img.shields.io/badge/License-AGPL--3.0-1F1230)

> Privacy that runs itself, with proof.

![A lens on rails reads records one by one and has marked the three about Ravi. Next to it: "Privacy that runs itself. With proof."](docs/images/opening.webp)

Vowtro is a modular compliance product by [Rivetron](https://github.com/rivetron) for software
companies in any country, with India's law first. Consent takes effect everywhere, deleted data stays deleted, and the data map
keeps itself current. The product runs in Docker and is tested against a pretend
company. No real customer uses it yet.

```sh
cd deploy && docker compose -f demo.yaml up -d --build --wait   # then open http://localhost:8090
```

The demo sign-in is in [docs/self-hosting.md](docs/self-hosting.md).

| Folder | Holds |
| ------ | ----- |
| [app](app) | The product: Go server and worker, with the React app in `app/ui` |
| [deploy](deploy) | Compose files, Helm chart, setup, backup, alerts, and hosting for several customers |
| [docs](docs) | Guides and technical decisions |
| [site](site) | The website, [vowtro.rivetron.dev](https://vowtro.rivetron.dev). A film of under four minutes there shows how it works |

## Modules

| Module | Status |
| ------ | ------ |
| Core and DPDP: asking for consent, cookie banner and privacy notice in 20 languages, data map, requests, approved deletion, rechecks, evidence. Also a panel for a company's own CRM, and read-only answers for AI assistants | Built, not yet piloted |
| GDPR: deadlines, extra rights, records of processing, transfers, breach steps | Built, not yet read by a lawyer |
| SOC 2 readiness: 44 controls, daily checks, export for an auditor | Built, not yet read by an auditor |

## Docs

- [Install, back up and upgrade](docs/self-hosting.md)
- [Connect systems, ask for consent, API, webhooks and AI assistants](docs/integrate.md)
- [Security](docs/security.md): what protects it, what was checked and what is still open
- [Technical decisions](docs/adr), and [ideas we turned down](.out-of-scope)
- [The words we use](CONTEXT.md)

## Licence

Vowtro is free software under the GNU AGPL, version 3, with a few paid parts under a commercial licence: [LICENSING.md](LICENSING.md). The names are covered by [TRADEMARKS.md](TRADEMARKS.md).

How to change something: [CONTRIBUTING.md](CONTRIBUTING.md). Found a weakness: [SECURITY.md](SECURITY.md).
