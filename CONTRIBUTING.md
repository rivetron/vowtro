# Change something in Vowtro

**Questions, problems and ideas are welcome** as an issue. **Before you write code,** open an issue and wait for a yes: a small team can only take on what it can look after.

## Licence of what you send

[LICENSING.md](LICENSING.md) says which part of Vowtro is under what. Whatever you send comes under [Apache-2.0](https://www.apache.org/licenses/LICENSE-2.0), so that it can go into both
editions. You keep your copyright. Add `Signed-off-by: Your Name <you@example.com>` to each commit (`git commit -s`). With it you state the [Developer Certificate of Origin](https://developercertificate.org):
you wrote it, or may pass it on.

## Start

You need Docker, Go, Node and Chrome.

```sh
pre-commit install                                              # checks commit messages
cd deploy && docker compose -f demo.yaml up -d --build --wait   # http://localhost:8090
cd ../app && make check                                         # every test
```

`make services` starts throwaway databases for the tests, and `make services-down` removes them. The browser tests run on a copy of the demo with its own ports.

## Where things are

| Folder | Holds |
| ------ | ----- |
| `app/internal/core` | The rules: requests, deletions, consent, evidence |
| `app/internal/connector` | How Vowtro talks to each kind of system |
| `app/internal/api` | The web API, and the tests that go through it |
| `app/internal/store/migrations` | Changes to the tables. Never edit one that was released |
| `app/ui` | The admin tool and the public pages |
| `app/internal/demo` | The pretend company |
| Files with `.ee.` in their name | The [commercial edition](LICENSING.md). Build and test them with `-tags ee` |

## Rules

- **Words:** use those in [CONTEXT.md](CONTEXT.md). Short sentences, no jargon.
- **Never** write that data is "fully deleted", or that a company "is compliant" or "is certified".
- **Deleting:** every change to a deletion needs a test that shows another person's data staying.
- **Evidence:** lock the request first, then write the entry. A person's name, address or message never goes into it.
- **A new route** goes into `TestEveryRouteChecksWhoIsCalling`, with who may call it.
- **A new word on a public page** goes into all 20 files in `app/internal/core/words`.
- **The two editions:** a file of the commercial one has `.ee.` in its name, the first line that a test asks for, and a counterpart ending in `_community.go`.
- **A new library** needs a reason. The program has to stay small enough to read.
- **Large decisions** get a page in [docs/adr](docs/adr). Ideas we turned down are in [.out-of-scope](.out-of-scope).

## Commits and branches

[Conventional Commits](https://www.conventionalcommits.org), one change in each. Branches are called `feature/…`, `bugfix/…` or `improvement/…`.
