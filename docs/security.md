# Security

What protects Vowtro, what was checked, and what is still open. Last full check: 2026-12-29.
No system is impossible to break into. The aim is that a break-in is hard, stays small and shows up.

## Between customers

| Layer | What it does |
| ----- | ------------ |
| Own installation | Each customer has their own app, database and secret key ([ADR-0002](adr/0002-one-instance-per-customer.md)). There is no shared table to leak from |
| Own network | A customer's database answers only their own app. It cannot reach the internet |
| Own key | Connections, open requests and two-step secrets are encrypted. They stay locked in a copied backup. Staff names and email addresses do not |
| Small login | The app signs in to its database with a login that can read and write rows. It cannot change tables, make new ones, or alter evidence. Only the short update step has the owner's password |
| Private addresses | An installation with `VOWTRO_ALLOW_PRIVATE_NETWORKS=false`, for whoever hosts it for others, cannot call machines on our network, or the addresses where clouds hand out credentials |

## Between plans

A licence key is signed with Rivetron's private key and names the company, the plan, the end date and one installation
code. Every page that depends on the plan checks it again. Editing the key, making one, or using another company's key
gives the free plan, even when it is written straight into the database. The server checks the panel in the same way: on Free and
Starter it refuses every call, whatever a page shows.

The community edition does not hold the paid parts at all, so there is nothing in it to unlock.

**"Protected by Vowtro".** The server decides whether a page shows it. On a customer's own website, the cookie banner and the words under the consent questions sit where styles and scripts of the page cannot reach them,
and they put themselves back when someone hides or removes them. A browser test tries this. Someone can leave out the whole banner, but then nothing that waits for consent starts.

Someone who runs Vowtro on their own server, or writes the website that shows it, controls that machine or page. They could change the program, set its clock back, or
load their own code before ours. No software can stop that, so the [licence](../LICENSING.md) forbids it. On servers we run, they cannot.

## Between people

| | Viewer | Approver | Admin |
| - | ------ | -------- | ----- |
| See requests, the map and evidence | Yes | Yes | Yes |
| See who a request is about | No | While it is open | While it is open |
| Approve deletions | No | Yes | Yes |
| Change the map, team, keys, plan | No | No | Yes |

API keys get only the permissions chosen for them, and none can approve a deletion. `TestEveryRouteChecksWhoIsCalling`
calls every route as a stranger, an API key, a viewer, an approver and from inside the panel, and fails when a new route has no check.

## Signing in with the company's account

People can sign in through Google, Microsoft or another OpenID Connect provider.
[ADR-0004](adr/0004-single-sign-on.md) has the reasons.

| Risk | What stops it |
| ---- | ------------- |
| The provider lets in someone who is not on the team | They need an entry under Team with the same address first. Their role comes from there, never from the provider |
| Someone makes an account with another person's address | The provider must say that the address is confirmed. Microsoft never says so, so there only one company's own directory is accepted, never the address open to every Microsoft account. After the first sign-in, Vowtro goes by the account's own number and not by its address |
| A sign-in answer is stolen, copied or swapped | Each trip has its own state, nonce and PKCE secret in a sealed cookie, and ends after 10 minutes |
| A stolen password skips the second step | Someone who can approve still enters a code from their app, unless an admin has said that the provider asks everyone for one |
| Someone leaves the company | Their account stops working at the next sign-in. That is within 12 hours, or at once when they are disabled under Team |
| The provider is down, or its settings break | Passwords keep working unless an admin has switched them off. `reset-password` on the server switches them on again |

Whoever runs the provider can sign in as anyone who has linked an account there. That is what single sign-on means, so protect those admins well.

## Inside another platform

The [panel](integrate.md#show-vowtro-inside-your-own-platform) shows Vowtro in a customer's CRM.
[ADR-0003](adr/0003-panel-inside-the-customers-platform.md) has the reasons.

| Risk | What stops it |
| ---- | ------------- |
| The API key leaks | It opens the panel only to look, and only as someone on the team. Names of people in requests stay hidden |
| The platform claims someone is an admin | It cannot send a role. The panel never gives admin rights |
| The platform is hacked and wants to approve a deletion | Approving needs a code from the approver's own app. The token after it exists only inside the frame |
| A stranger's site shows the panel to trick people into pressing buttons | Browsers refuse every site that is not on the list. `https://` only, unless Vowtro itself runs without it |
| A panel's token is used to sign in to Vowtro | Refused. It also cannot touch passwords or two-step sign-in |
| A card about one customer is used to see others | The person is set by the platform's server and sealed in the session. That token opens one card. Whether the employee may see that customer is up to the platform |
| Someone leaves | Disabling them, revoking the key or switching the module off counts at once. Otherwise the token ends after an hour, or an hour after the code |
| An icon or a font carries a script | Icons are drawn as a mask and fonts are read as fonts. Neither can run anything |

## When an AI assistant looks

| Risk | What stops it |
| ---- | ------------- |
| It reads who a request is about | It is never told. Names, addresses and messages are left out of every answer |
| Someone talks it into approving or changing something | It has four tools, and all of them only read |
| Its key leaks | The key opens nothing else, and an admin can end it. It shows the names of your systems and the progress of requests |
| The company behind the assistant keeps what it reads | We cannot stop that. The module is off until an admin switches it on, and the page says so |

## When Vowtro asks for consent

| Risk | What stops it |
| ---- | ------------- |
| Someone agrees with another person's address | Nothing counts until that person presses a button in their own inbox |
| Someone uses the page to flood an inbox | Three emails a day to one address, and 60 an hour from one network |
| Someone tests whether an address is known | The answer is always the same |
| A private link leaks | It is encrypted, shows only a masked address, and ends: a confirmation after 3 days, a question after 45, My choices after a year. Its secret part never reaches a server log. Whoever holds it can change that person's choices |
| A mail scanner opens the link | Opening is not an answer. Pressing the button is |
| Someone pretends to be Meta | Each WhatsApp call is checked with the app secret and handled once |

## When Vowtro answers someone's request

| Risk | What stops it |
| ---- | ------------- |
| Someone sends a request with another person's address | It waits until that person presses the button in their own inbox. Even then, a person approves each deletion |
| Someone has the inbox but is not the person | The button proves the inbox and nothing else. If they also gave a phone number, your team checks it. An inbox that somebody else took over passes, so the approver should look twice at anything unusual |
| Someone uses the form to flood an inbox | Three emails a day to one address, shared with the emails about consent. After that the request still counts, without an email |
| Someone tests whether an address is known | The form's answer and the email are the same for everyone |
| The private link leaks | It shows the reference, the kind of request, how far it is and the due date, never a name or address. It ends after 90 days |
| The answer to a person is read in the database | It is encrypted, and wiped with their details when the request closes |

## When someone asks to see their data

For most requests Vowtro only counts records. For access and portability it has to copy them, so for a while the copy is the
most sensitive thing it holds.

| Risk | What stops it |
| ---- | ------------- |
| Someone took over the person's inbox | The link does not open the file. It needs a code, which is never emailed. The approver has to write down how they checked a second time |
| Someone guesses the code | Eight random letters and digits. Ten wrong tries lock it until an approver makes a new one |
| The copy holds passwords or tokens | Columns and keys that look like secrets are never stored, only named. It goes by name, so an unclear one gets through to the person who checks |
| The copy names someone else | A person looks at it first and can leave out a system, a table or a column |
| Someone on the team looks around | Only approvers can open it, only while the request is open, and each look is in the evidence. Inside another platform it takes the approver's own code first. No API key or assistant can |
| The copy is read in the database | It is encrypted. It is deleted when the request ends, and the file that was sent after 14 days |
| Someone else's file is opened by mistake | The code belongs to one request |

## When Vowtro posts to Slack, Teams and other tools

These tools belong to other companies, so everything sent there has left the customer's server.

| Risk | What stops it |
| ---- | ------------- |
| A message says who a request is about | It carries the reference, the kind of request, and names of purposes, systems or controls that the team chose. Names, addresses and what people wrote are never in it |
| Someone in the channel approves a deletion | There is nothing to press but a link. Vowtro asks for the sign-in, the role and the second step as always |
| Someone reads the address or token in Vowtro | They are encrypted in the database, and no screen or API gives them back. Only an admin can connect a tool |
| An address points at something inside our network | It goes through the same check as every connection. All but Teams, whose addresses Microsoft does not list, and Mattermost, which customers host, must be the vendor's own host. What the other side answers is never shown, only the status |
| A system's name calls the whole channel, or carries a link | The characters that do that are replaced before sending |

## When Vowtro reaches many kinds of store

| Risk | What stops it |
| ---- | ------------- |
| An address points at something inside our network | Every connection, whatever the product, goes through the same check. When we host, private addresses and unencrypted connections are refused |
| An odd name or value changes a query | Values travel apart from the query, or are escaped by the rules of that product. Each kind was tried with quotes and other tricks, except those marked "Not tried yet" |
| A Java driver has a weakness | It runs in the bridge, not in Vowtro: a container of its own, without rights to change itself, and without the secret key. It does see the password of the databases it opens |
| Someone sends a false message to a queue | Messages are signed. Your reader has to check that |
| A key meant for a queue reader leaks | It can only confirm steps that wait for a queue, and deletions that your team does. Before one of those counts, Vowtro looks in the system for itself. If it cannot reach the system, it refuses the key |

## When Vowtro looks at rows

Off for every system until an admin ticks it ([ADR-0007](adr/0007-looking-at-content.md)).

| Risk | What stops it |
| ---- | ------------- |
| Values end up in Vowtro | They are read, compared with patterns and forgotten. The database, the log and error messages get the column's name and the kind of data. A test searches for the values |
| It slows a large database down | 200 rows of each table at most, once a day |
| Someone switches it on unseen | It is in the evidence, with the name of the admin |

## When Vowtro is backed up

| Risk | What stops it |
| ---- | ------------- |
| A backup is stolen | It is encrypted before it reaches the disk. The journal is too, and has hashes in place of names |
| A backup does not work on the day it is needed | Each one is restored and checked in the night it is made |
| After a restore, Vowtro forgets who was deleted or said no since | The journal brings both back, and lists the requests that are missing |
| A stolen server deletes the copies in the bucket too | Its key needs only the right to add. Switch on versions, so that nothing can be written over |
| The container with the owner's password is reached | Nothing listens in it. The web app does not get that password |

## When something goes wrong with a deletion

| Risk | What stops it |
| ---- | ------------- |
| Vowtro deletes something it should not | It does not have to delete at all. With a login that only reads, your team deletes and Vowtro checks |
| The rules or the data changed since the approval | It counts again, in the same transaction where the database has one. If there is noticeably more than was approved, nothing is changed and a person is asked again |
| Something is wrong and nobody knows what yet | One button pauses all deletions |
| Someone approves the wrong request | The deletion waits an hour, and an approver can cancel it. The cancellation is in the evidence |
| Someone says it is deleted, and it is not | Vowtro looks before it accepts that, and refuses with the number of records it still finds |
| The background work stops and nobody notices | `/workz` fails after ten minutes, and the overview says since when work has been waiting |
| A system stops answering | Checked every day, side by side, so a slow one does not hold up the others. Admins get an email when it breaks and when it works again |
| The secret key leaks | `./setup.sh new-key` locks everything again with a new one and signs everyone out |

## Found and fixed on 2026-12-29

| Found | Fixed by |
| ----- | -------- |
| After single sign-on, wrong codes from the authenticator app only counted once they were checked. Someone who already had a colleague's company account could send many guesses at the same moment from many addresses: all 200 of 200 were checked, instead of 10 | The limit that guards passwords counts before it checks, and now guards these codes too. At most 50 get through at once now, and 10 one after another. A test sends 200 |
| The backup image held a helper program with 62 known weaknesses that we never use | Left out |
| The website had no protective headers | It sends a content policy, forbids being shown in a frame, and asks browsers to use HTTPS only |

**What was run:** every Go test in both editions with the race detector, every browser test, `govulncheck`, `gosec`, `npm audit`, a scan of all three images with Trivy, and a
search for secrets in every file that would be committed. No known weakness in our own code or packages, no real secret. We read the code for sign-in, roles, keys, the panel, licences, personal files, outgoing connections and
all install scripts again.

**A rehearsal of a real installation:** a release signed with a throwaway key was checked, installed, licensed, backed up, restored, and its secret key changed. A release with one changed or one added file was refused. This ran on a Mac with
an ARM processor, not yet on a Linux server.

## Found and fixed on 2026-12-28

| Found | Fixed by |
| ----- | -------- |
| A deletion never compared what it removed with what was approved | It counts again, and stops if there is noticeably more |
| Someone with the database and its key could remove the newest evidence unseen | An outside timestamp every day, once an admin chooses a service |
| Restoring a backup forgot later deletions and withdrawals | A journal that the restore applies |
| Passwords of connected systems had to be stored in Vowtro | They can be read from files of a secret store |
| Two copies of the web app allowed twice as many sign-in tries | They count together in the database |
| The secret key could never be changed, so one leak lasted for good | One command. A wrong key now stops the start, before it can write anything that cannot be read later |
| Nothing said that the worker had stopped | `/workz` and a warning on the overview |
| One slow system kept the daily check of all others waiting | They are checked side by side, each with a time limit |
| Looking for a person read whole tables, which could slow down a customer's own database | Searches can use an index, and the system's card names a missing one |
| The licences of the open source parts were not passed on | In the program, on a page, and in every release |
| Sending an email and confirming a step at the same moment could block each other, and the email went out twice | Both take the request first, in the same order |
| A secret kept under a key, such as `reset_token:5` in Redis, would have been copied for the person | The key's name counts too |
| A table with many rows for one person, such as page views, could not be copied or deleted | The form explains the setting, and suggestions choose it |

## Found and fixed on 2026-12-27

| Found | Fixed by |
| ----- | -------- |
| A stolen password was enough to sign in | Two-step sign-in with single-use codes and recovery codes, required for everyone who can approve deletions |
| One paid licence key worked for any company | Keys are made for one installation |
| After a plan ended, websites could be exchanged without limit | Extra websites stay, but cannot be exchanged |
| Several cloud credential addresses were reachable through a connection | Blocked everywhere |
| An ID typed into the request form, such as `..`, could change which address a delete call went to | Refused before anything is sent |
| A visitor with one IPv6 network got a fresh sign-in limit for every address | The whole network counts as one |
| Hosted installations could connect without encryption | Refused |
| The demo build, whose passwords and licence key are public, could be put online | It stops unless the address is localhost |
| A vendor's website could be saved as a `javascript:` link | Refused when saved |
| Password changes and sign-ins left no trace | Password and two-step changes are in the evidence, sign-ins in the server log |
| New customers' `.env` could be read by others on the server for a moment | Private from the start |
| Databases could reach the internet, and one customer could use up a server's memory | Separate networks, and limits on memory |
| The cookie banner ignored browsers that ask not to share data | It follows Global Privacy Control, says so to the visitor, and keeps proof |
| Backups were plain files | `backup.sh` encrypts them with the installation's key. `restore.sh` still reads old ones |
| The auditor's file named criteria without their edition | It says which edition, because the proposed one reuses numbers |
| The open consent page accepted the same use many times, so a stranger could send someone a very long email | Each use counts once, and only those the page asks about |
| The app signed in to its database as the superuser, so a break-in through the app would have reached everything there | A login of its own, with rights to rows only. Tests run the whole product on it |
| `restore.sh` could not restore a backup from an older version | It restores into an empty database in one transaction. If anything fails, the current data stays |
| Nobody could tell whether an image came from us | [Signed releases](self-hosting.md#check-a-release) with a list of parts, and base images fixed by fingerprint |

Also checked: no known vulnerabilities in Go or npm packages, no secrets in the repository, SQL uses parameters or
escaped names, sign-in cookies cannot be read by scripts, and calls from other sites are refused.

## Still open

1. **No outside test yet.** Everything here was checked by the same hands that built it.
2. Viewers may skip two-step sign-in. They can read requests and the map, but not who a request is about.
3. Single sign-on has no SAML, and does not make or remove accounts by itself. It was tested with a provider of our own, not yet
   with a real Google or Microsoft account.
4. Whoever has the server and its secret key can open everything on it. We host nobody yet. When we do, that includes us.
5. Without an [outside timestamp](self-hosting.md#check-the-evidence-from-outside), the evidence does not show when someone with the server and its key removes the newest entries. It is off until
   an admin chooses a service. Even then, entries since the last timestamp could go.
6. The small database login still reads and writes every row the app needs. A break-in through the app would reach those.
7. The release key does not exist yet. Until it is made, no customer can check a release. Postgres comes from Docker Hub and is not signed by us.
8. The evidence cannot be shortened. A person's identifier in it is a keyed hash, which still counts as personal data
   under GDPR. It needs a retention period, once a lawyer says how long.
9. A My choices link cannot be cancelled before its year is over.
10. WhatsApp was only tested with a simulator, and 40 of the 104 kinds of store were only built from documentation. Spanner, BigQuery, DynamoDB and SQS ran against emulators.
11. A hacked platform sees what a viewer sees. It could also show a false box that asks an approver for their code, or
    lay something over the panel while they are confirmed. Passkeys would close the first.
12. Backups are encrypted but not signed. Someone who can write over a file in your storage can damage it without the file saying so. Versions in the
    storage keep the original.
13. Base images made by others have weaknesses that wait for their makers: `busybox` in the Postgres image (CVE-2026-124747, in a download tool that we do not use) and `login` in the Java image of
    the bridge (CVE-2026-150246, nobody signs in there). Both images were the newest on 2026-12-29. Look again before each release.

## Compared with what the laws and auditors ask

As we read them on 2026-12-27. No lawyer or auditor has confirmed our reading.

| Asked for | Where | State |
| --------- | ----- | ----- |
| Encryption or masking, access control, logs, backups | DPDP rule 6, GDPR 32 | Done. Keep the server log for a year, which your host has to be set up for |
| Prove what someone agreed to, with the words they saw | DPDP 6(10), GDPR 7(1) | Done |
| Taking consent back as easily as giving it | DPDP 6(4), GDPR 7(3) | Done |
| Name someone to act after death or incapacity | DPDP 14 | Done, as a request. The company keeps the name in its own record |
| Tell the Board at once and in full within 72 hours, CERT-In within 6 hours | DPDP rule 7, CERT-In directions of 2022 | Steps and alerts. A person sends the reports |
| Keep data and logs for a year | DPDP rule 8(3), from 13 May 2027 | **Open.** A deletion does not wait for that year |
| Consent of a parent | DPDP 9, GDPR 8 | **Not built.** Vowtro asks people to confirm that they are adults |
| Separate log-in system (SSO) | What larger buyers ask | Done with OpenID Connect. No SAML and no automatic accounts |
| Signed releases and a parts list (SBOM) | What larger buyers ask, and the EU's Cyber Resilience Act from 11 December 2027 | Built and tried out. The real key has to be made |
| Smaller database role | General practice | Done |

SOC 2 does not cover software that a customer hosts. It would cover our licence keys, our own laptops and, once it exists, a hosted version.

## If someone finds or uses a weakness

The EU's Cyber Resilience Act has applied to this since 11 September 2026, for anyone who supplies commercial software
there, whatever their size. It counts from the first customer in the EU.

| When | What |
| ---- | ---- |
| Within 24 hours of knowing | First warning through ENISA's reporting platform, if someone is using the weakness or the incident is severe |
| Within 72 hours | What it is, who is affected and what to do meanwhile |
| At once | Tell every customer who runs an affected version, with the fix or a way around it |
| 14 days after a fix, or a month after the 72-hour report for an incident | Final report |

The rest of that Act applies from 11 December 2027: a parts list, which each release has, five years of fixes and a conformity file.

## Before each release

1. Run `make check`, `govulncheck ./...`, `gosec ./...` and `npm audit` in `app/ui` and `site`.
2. Update the pinned images in `app/Dockerfile`, and Syft in `deploy/release.sh`. A pin that nobody updates keeps old weaknesses.
3. Commit, then run `deploy/release.sh`. It explains itself at the top of the file.
