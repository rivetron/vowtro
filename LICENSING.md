# Licensing

Vowtro has two editions, made from this one repository.

| | Community edition | Commercial edition |
| - | ----------------- | ------------------ |
| Licence | [GNU AGPL, version 3](LICENSE), with [additional terms](app/ui/public/licences/additional-terms.txt) | [Commercial licence](app/ui/public/licences/commercial.txt). A draft until a lawyer has read it |
| Holds | Every file in `app` and `deploy` without `.ee.` in its name | Everything in `app` and `deploy` |
| Build it with | `docker build app` | `docker build --build-arg EDITION=ee app` |
| Costs | Nothing | Free to try on your own machine. Real use needs a [plan](https://vowtro.rivetron.dev/#plans) |

**In both:** the data map, every kind of system, requests, deletion with approval, rechecks, evidence, consent, the cookie banner for one website, the privacy
notice, the GDPR and SOC 2 modules, single sign-on, webhooks, the API, backups and the Helm chart.

**Only in the commercial one:** the server side of the panel, team tools, more than one website, licence keys, and leaving out "Protected by Vowtro" where a plan allows it.
Those files have `.ee.` or `.ee_test.` in their name and say so in their first line. A test checks that.

**The website is not part of either edition.** Its code, texts, pictures and film in `site`, and the machine in `docs/explainer`, are here so
that you can read them. Copyright (c) 2026 Rivetron, all rights reserved. The drawing kit `iso-kit` is by others, under the [MIT licence](docs/explainer/src/iso-kit.LICENSE).

## "Protected by Vowtro"

These words stand on the cookie banner, the consent pages, the request form and the privacy notice. They name the author and lead to the page `/about`, which has the copyright, the licence and the
way to the source.

- **You use Vowtro as it is:** you have nothing to do. The server decides, and a website that shows the banner or the questions cannot switch the words off.
- **You change Vowtro** and let others use it: keep the words, or write "Based on Vowtro", and keep the page behind them. Section 7(b) of the AGPL allows us to ask for this. You do not have to keep our logo.
- **You want them gone:** the Enterprise plan leaves them out.

## Questions

**Does my website fall under the AGPL when it loads `banner.js`, `consent.js` or `panel.js`?** No. The additional terms say so.

**Do I have to publish something when I run Vowtro for my own company?** Not if you did not change it. If you changed it, the people who use it over the network must be able to get your
source, and that includes visitors of the public pages. Set `VOWTRO_SOURCE_URL` to where it is, and the page `/about` links there.

**What about my data and my settings?** They are yours. A licence for software says nothing about them.

**What about software by others?** It keeps its own licences. `vowtro notices` and the page `/notices.txt` print them.

**May I call my own version Vowtro?** No. See [TRADEMARKS.md](TRADEMARKS.md).

## What we promise

- No feature that is in the community edition moves to the commercial one.
- Security fixes are free, in both editions.
- A version that was published under the AGPL stays under it.
