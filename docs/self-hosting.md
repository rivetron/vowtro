# Run Vowtro

You need Docker with Compose. Vowtro is one image plus Postgres.

## Try it with a pretend company

```sh
cd deploy
docker compose -f demo.yaml up -d --build --wait
```

| Address | What it is |
| ------- | ---------- |
| http://localhost:8090 | Vowtro. Sign in as `admin@demo.example`, `approver@demo.example` or `viewer@demo.example` with `vowtro-demo-password` |
| http://localhost:8090/request | The form people use |
| http://localhost:8091 | The pretend company. Bring deleted data or stopped use back, restore an old backup, break a system, or answer the cookie banner |
| http://localhost:8091/open | Opens Vowtro already signed in as the admin. Add `?as=approver` or `?as=viewer` for the others |
| http://localhost:8090/agree | The page that asks for consent |
| http://localhost:8091/#sign-up | A sign-up form with the same questions |
| http://localhost:8091/phone/919800000000 | A pretend phone, to try the WhatsApp chat |
| http://localhost:8091/crm | Vowtro inside the pretend company's own CRM. Add `?as=meera` for an approver, `?as=vani` for a viewer or `?as=karan` for someone who is not on the team |
| http://localhost:8091/idp | Harbour ID, the pretend company's sign-in. Press **Continue with Harbour ID** in Vowtro and pick someone. There is no password |
| http://localhost:8091/assistant | Questions an AI assistant could ask, answered by the real `/mcp`, and a command to connect Claude Code |
| http://localhost:8092 | Emails Vowtro sent |

The demo makes backups and gets a timestamp for its evidence from a pretend service every day. See **Settings, Backups** and **Evidence**.

The pretend company also keeps people in seven other kinds of store. Look inside them with any database tool. The user or
password is `demo-store`, except for Postgres:

| Port | Store | Sign in |
| ---- | ----- | ------- |
| 8101 | Shop, PostgreSQL | `vowtro`, `demo` |
| 8102 | Loyalty points, MariaDB | `root`, `demo-store` |
| 8103 | App profiles, MongoDB | `demo`, `demo-store` |
| 8104 | Page views, ClickHouse | `demo`, `demo-store` |
| 8105 | Sessions and carts, Redis | `demo-store` |
| 8106 | Event stream, Kafka | none |
| 8107 | Support search, Qdrant | API key `demo-store` |
| 8108 | App metrics, VictoriaMetrics | `demo`, `demo-store` |

[DBX](https://github.com/t8y2/dbx) can open all of them at once: import `deploy/demo-dbx.json` there.

In the demo, rechecks run after 1, 2 and 3 minutes instead of 1, 7 and 30 days. Stop it with
`docker compose -f demo.yaml down -v`. Never put real data in it: its passwords are public.

## Install

```sh
docker build -t vowtro:latest app      # not needed with a release from us: follow its README.txt
cd deploy
./setup.sh                             # writes .env with new secrets
docker compose up -d --wait
docker compose logs app | grep setup_code
```

Open the address, enter the setup code and your company's name, and create the first admin.

**Save `VOWTRO_SECRET_KEY` in a password manager.** It encrypts connections and open requests, and it protects the
evidence. Nobody can recover it.

### Put it on the internet

1. Point a domain at the server and run a reverse proxy with HTTPS, such as [Caddy](https://caddyserver.com):
   `privacy.example.com { reverse_proxy 127.0.0.1:8080 }`
2. In `.env`, set `VOWTRO_BASE_URL=https://privacy.example.com` and `VOWTRO_TRUST_PROXY=true`.
3. Run `docker compose up -d --wait`.

People get emails about consent and about their requests from `VOWTRO_SMTP_FROM`. Set up SPF and DKIM for that domain with your
mail provider, or many of them land in spam. **Settings, Email** sends a test and shows what the mail server said.

Set `VOWTRO_TRUST_PROXY` only when a proxy is really there. Without a proxy, visitors could fake their address
and get around the sign-in limit. Behind a proxy without it, all visitors share one limit.

### Reach databases that need a Java driver

Db2, SAP HANA, Teradata, files of SQLite and [some others](integrate.md#databases-queues-and-other-stores) go through the bridge.

1. `docker build -t vowtro-bridge:latest app/bridge`. Not needed with a release from us.
2. `./setup.sh bridge`, which makes three folders and a password between Vowtro and the bridge.
3. Put the maker's driver, one or more `.jar` files, into `bridge/drivers`. We may not hand those out ourselves.
4. `docker compose up -d --wait`, and add the database under **Data map**.

| Folder | What goes in |
| ------ | ------------ |
| `bridge/drivers` | JDBC drivers. Only from the maker: a driver is a program that runs |
| `bridge/config` | `sources.properties`, for addresses with options of their own. Each line is a name and a JDBC address, `shop=jdbc:…`. In Vowtro use `jdbc://user:password@shop` |
| `bridge/data` | Files of SQLite, DuckDB and Access. On Linux they have to belong to user 10001: `sudo chown -R 10001 bridge/data` |

After a change in the first two, run `docker compose restart bridge`.

## Look after it

| Task | Command |
| ---- | ------- |
| Back up | [Every night by itself](#back-up-every-night), or `./backup.sh` for one now. Files are encrypted with your `VOWTRO_SECRET_KEY` |
| Restore | `./restore.sh <file>`. A damaged file leaves the current data alone |
| Upgrade | [Check the release](#check-a-release), then `./backup.sh`, load its image, copy its `compose.yaml`, scripts and `.env.example` over yours, `./setup.sh`, and `docker compose up -d --wait` |
| Someone is locked out | `docker compose exec app /vowtro reset-password person@example.com`. This switches off their two-step sign-in too, and lets everyone use passwords again |
| Check it is running | `/healthz` says the app is up, `/readyz` says the database is too, and `/workz` says that background work is being done. Watch all three: with a stopped worker the pages look fine while nothing is deleted or checked. The overview warns about it too. [Prometheus](#watch-it-with-prometheus) can read more |
| Someone may have seen the secret key | `./setup.sh new-key`. See below |

`./setup.sh` is safe to run again. In an existing `.env` it only adds what a newer version needs, such as the app's own
database password. Put your own changes to Compose in `compose.override.yaml`, which an update leaves alone.

Without the key a backup cannot be opened, so keep the key somewhere else and do not lose it.

### Back up every night

```sh
docker build --target backup -t vowtro-backup:latest app    # not needed with a release from us
cd deploy && ./setup.sh backup && docker compose up -d --wait
```

A container of its own then does four things:

1. It saves the database every night at `VOWTRO_BACKUP_AT`, encrypted before it touches the disk.
2. It restores the file into an empty database next to the real one, checks the evidence there, and throws that database away.
3. It sends a copy to any S3 storage, if you give it one. A backup on the same server is lost with the server.
4. Every few minutes it updates a **journal**: who was deleted and who took a consent back since then. It has keyed hashes
   and no names.

**Settings, Backups** shows how the last one went. A failure is on the overview and goes out as the event `backup.failed`.

- **Restore:** `./restore.sh backups/<file>` finds the journal by itself. Vowtro then knows the later deletions and withdrawals
  again, and lists the requests that are missing. Without a journal it forgets them, so go through your later requests by hand.
- **Coming from S3 storage:** fetch the newest `vowtro-daily-….dump.enc` and `vowtro.journal`, and put them into the same folder.
- **Old files:** Vowtro removes its own from the server after `VOWTRO_BACKUP_KEEP_DAYS`, and always keeps the last three. In the bucket it
  removes nothing, so that a stolen server cannot delete your backups. Let a rule of the bucket do it, and switch on versions there.
- **The key for the bucket** only needs the right to add files.
- `docker compose exec backup vowtro backup-now` makes one at once.

With a managed Postgres, use its own backups. They do not have the journal, so go through later requests by hand after a restore.

**Change the secret key** with `./setup.sh new-key`. It makes a backup, stops Vowtro for a moment, encrypts everything again and
starts it with the new key. Then:

- Everyone signs in again, and links in emails that were already sent stop working.
- The old key is kept in a file next to `.env`. Backups from before the change open only with that key, so put it in your password
  manager and delete the file.
- Whoever had the old key and a copy of the database could read the passwords of your systems. Change those too.
- Evidence written before the change is still checked, and new entries use the new key. The installation code and the licence stay.

### Check a release

A release from Rivetron is signed. `verify.sh` fails when a file was changed, added or left out, or when someone else made it.

- **The first time,** run `./verify.sh` in its folder, and compare the key it prints with the one we gave you another way, such as on a call.
- **For an update,** run the `verify.sh` you already have: `./verify.sh <folder of the new release>`. It uses the key you trusted before.

The folder `parts` lists every open source part and its version, in the SPDX format. `NOTICES.txt` has their licences. The same
text is under **Settings, Plan**.

### Check the evidence from outside

Each entry of the evidence is locked to the one before it, so a change shows. Someone with the server and its key could still
write the whole list again. An outside timestamp stops that: once a day a service signs that the newest entry existed at that time.

Switch it on under **Evidence, Set up**, with any service that follows RFC 3161. The two that the page suggests are free; read their terms first.
The service gets one hash and nothing else. **Check it yourself** has the commands to check a timestamp with OpenSSL, without Vowtro.

To keep a copy somewhere else as well, set `VOWTRO_EVIDENCE_LOG=true`. Each entry then becomes a line in the server log. Or send the
event `evidence.added` to an address of yours. Both work on every plan.

### Watch it with Prometheus

Set `VOWTRO_METRICS_ADDR=:9090`. The numbers are then on `/metrics` of that port, and only there. They hold no personal data, but they
do say how many people asked for something. So do not open the port to the internet. In `compose.override.yaml`:

```yaml
services:
  app:
    ports: ["127.0.0.1:9090:9090"]
```

`deploy/monitoring/alerts.yaml` has rules for what matters: Vowtro or its background work has stopped, a request is late, a step failed,
deleted data came back, a system cannot be reached, a backup failed, or deletions are still paused after a day.

### Keep passwords out of Vowtro

An address on the data map can name a secret in place of holding it: `postgres://vowtro:$(shop-password)@db:5432/shop`. Vowtro reads the
file `shop-password` each time it connects, so a changed password works at once. It never saves or shows the value.

```yaml
services:
  app:
    environment: { VOWTRO_SECRETS_DIR: /secrets }
    volumes: ["./secrets:/secrets:ro"]
```

The files must be readable for user 65532. Every admin can use every file in that folder, so nothing else belongs there. Vowtro does not start when its
own keys are in it.

### Keep it safe

1. Have an authenticator app ready. Admins and approvers set up two-step sign-in before they can do anything else.
   Viewers can switch it on under **Settings, Your account**.
2. Give Vowtro its own database user in each connected system, with rights to the tables on the map and nothing else. Start with one
   that [can only read](integrate.md#start-with-a-login-that-only-reads).
3. Keep backups made before 2026-12-27 in a safe place, or encrypt them. They are plain files with your team's names in them.
4. Update the image and Postgres every month. [What Vowtro protects, and what it cannot](security.md).

### Updates

- Every version can update from every older one. The tables change first, in one step, and the old data stays.
- There is no way back to an older version except the backup from before. So make one first.
- Changes that need your attention are in the notes of the release.
- **Not decided yet:** for how long older versions get fixes.

### Without internet

Vowtro runs on a server that cannot reach the internet. On another machine, fetch the release and Postgres:

```sh
docker pull postgres:18-alpine && docker save postgres:18-alpine -o postgres.tar
```

Carry both over, run `docker load -i` for each file, and go on as in `README.txt`. Everything the pages need is in the image.

### What goes out

A new installation calls nobody. It does not look for updates, and it does not report its use. Each of these starts only when you set it up:

| To | When | What it gets |
| -- | ---- | ------------ |
| Your systems on the data map | You connect them | What is needed to find, copy or delete one person |
| Your mail server | `VOWTRO_SMTP_ADDR` | Emails to your team, and to people about their consent and requests |
| Meta | You switch on WhatsApp | Answers in a chat that the person started |
| Slack, Teams and other tools | An admin connects one | References and kinds of request, no names |
| Your webhooks | An admin adds one | References, no names |
| Your sign-in provider | An admin connects it | A sign-in |
| A timestamp service | An admin chooses one | One hash a day |
| S3 storage | `VOWTRO_BACKUP_S3_URL` | Encrypted backups, and the encrypted journal |
| BigQuery or a webhook | `VOWTRO_ANALYTICS_SINK` | Counts without names |

## Kubernetes

The chart in `deploy/chart` runs Vowtro next to a Postgres that you already have, version 14 or newer. It brings no database, because whoever gets one that way owns a
database without backups. For one server, Compose is simpler.

```sh
kubectl create namespace vowtro
kubectl -n vowtro create secret generic vowtro \
  --from-literal=VOWTRO_SECRET_KEY="$(openssl rand -base64 32)" \
  --from-literal=VOWTRO_DATABASE_URL='postgres://vowtro_app:<new password>@<host>:5432/vowtro?sslmode=verify-full'
kubectl -n vowtro create secret generic vowtro-owner \
  --from-literal=VOWTRO_OWNER_DATABASE_URL='postgres://<owner>:<password>@<host>:5432/vowtro?sslmode=verify-full'
helm install vowtro deploy/chart -n vowtro --set secretName=vowtro,ownerSecretName=vowtro-owner \
  --set baseURL=https://privacy.example.com --set image.repository=<your registry>/vowtro --set image.tag=<version>
```

- **Images:** nothing is published yet. Push the images of a release to a registry of yours first.
- **Update:** `helm upgrade`. A job updates the tables before the new version starts. It makes the login in `VOWTRO_DATABASE_URL` by itself.
- **Save the secret key** in a password manager, as with Compose.
- **Two copies** of the web app run side by side. They share the limits on sign-ins and on the public form.
- **Options** such as the ingress, nightly backups, Prometheus and a network policy are in `values.yaml`, each with a sentence on what it does.
- The pods meet Kubernetes' "restricted" rules. The chart was tried on k3s 1.34, not yet on a cluster at a cloud provider.

## Sign in with the company's account

**Settings, Sign-in** connects one OpenID Connect provider. It is on every plan. The page shows the address the provider
has to send people back to: `<your address>/api/v1/sso/callback`.

| Provider | Where to make the app | What to copy |
| -------- | --------------------- | ------------ |
| Google Workspace | Google Cloud console, OAuth client of the type "Web application". Choose "Internal" for the audience | Client ID and secret |
| Microsoft Entra ID | App registrations, a web app for "this organizational directory only" | Directory (tenant) ID, client ID and a client secret |
| Okta, Zoho, Keycloak or another | A web app with the "authorization code" flow | The address of the provider (issuer), client ID and secret |

1. Save, sign out, and come back with the provider's button.
2. Add people under **Team** with the same email address. They do not need a password. Nobody gets an account by signing in.
3. Tick **The provider asks everyone for a second step** only if it really does. Then Vowtro stops asking approvers for its own code.
4. Tick **No more passwords** when it works for you. If the provider ever breaks, `reset-password` on the server switches passwords on again.

A sign-in this way lasts 12 hours at most. SAML is not supported, and people are not added or removed by themselves.

## Settings

Set these in `.env`. Every one also works as `NAME_FILE`, pointing to a file, for Docker and Kubernetes secrets.

| Name | Default | Use |
| ---- | ------- | --- |
| `VOWTRO_DATABASE_URL` | set by Compose | Postgres address, with the app's own small login. A managed Postgres works too |
| `VOWTRO_OWNER_DATABASE_URL` | set by Compose, for the update step only | The same database, signed in as its owner. See below |
| `VOWTRO_SECRET_KEY` | none | At least 32 random bytes in base64. Vowtro does not start with another key than the one its database was set up with |
| `VOWTRO_BASE_URL` | `http://localhost:8080` | The public address |
| `VOWTRO_ALLOW_PRIVATE_NETWORKS` | `true` | Set to `false` when you host for others. Connections must then be encrypted: `https://` for tools, and `sslmode=require` or `verify-full` for databases |
| `VOWTRO_FRAME_ANCESTORS` | `'self'` | Sites that may embed the request form and the consent page |
| `VOWTRO_DELETE_DELAY` | `1h` | How long an approved deletion waits, so that it can still be cancelled. `0s` starts at once, `168h` is the most |
| `VOWTRO_RECHECK_DELAYS` | `24h,168h,720h` | When to look again for deleted data, and for stopped use that has started again |
| `VOWTRO_DUE_DAYS` | `30` | Days until a request is due. Choose this with your lawyer |
| `VOWTRO_SMTP_ADDR`, `_USER`, `_PASSWORD`, `_FROM` | empty | Email alerts for approvers, and all emails to people about consent and their requests. Port 465 uses TLS from the start, others switch to it when the server offers it |
| `VOWTRO_SESSION_LENGTH` | `12h` | How long a sign-in lasts, `720h` at most. The demo uses the most |
| `VOWTRO_ASK_REMINDER_AFTER` | `168h` | How long a question about consent waits before its one reminder |
| `VOWTRO_WHATSAPP_URL` | `https://graph.facebook.com/v27.0` | Meta's address. Change the version when Meta retires it |
| `VOWTRO_WORKERS`, `VOWTRO_MAX_ATTEMPTS`, `VOWTRO_RETRY_BASE` | `4`, `5`, `10s` | Background work |
| `VOWTRO_MEMORY`, `VOWTRO_DB_MEMORY` | `512m`, `1g` | The most memory the app and its database may use |
| `VOWTRO_BRIDGE_URL`, `VOWTRO_BRIDGE_TOKEN`, `VOWTRO_BRIDGE_MEMORY` | empty, empty, `1g` | Written by `./setup.sh bridge` |
| `VOWTRO_AUTO_MIGRATE` | `true` | Set to `false` to run `/vowtro migrate` yourself |
| `VOWTRO_ANALYTICS_SINK` | `local` | `local`, `webhook` or `bigquery`. See below |
| `VOWTRO_SECRETS_DIR` | empty | A folder whose files can be named as `$(name)` in the address of a system |
| `VOWTRO_METRICS_ADDR` | empty | Where Prometheus reads, such as `:9090`. Another port than the web app's |
| `VOWTRO_SOURCE_URL` | `https://github.com/rivetron/vowtro` | Where people find the source of the version you run. Change it only if you [changed Vowtro](#if-you-change-vowtro) |
| `VOWTRO_EVIDENCE_LOG` | `false` | Writes each entry of the evidence to the server log too |

These belong to the `backup` container:

| Name | Default | Use |
| ---- | ------- | --- |
| `VOWTRO_BACKUP_AT` | `02:30` | When it starts, in UTC |
| `VOWTRO_BACKUP_KEEP_DAYS` | `30` | How long files stay on the server |
| `VOWTRO_BACKUP_TRY` | `true` | Restore each backup once to try it. It needs room for a second copy of the database |
| `VOWTRO_JOURNAL_EVERY` | `5m` | How often the journal is updated |
| `VOWTRO_BACKUP_S3_URL`, `_REGION`, `_KEY`, `_SECRET` | empty, `us-east-1`, empty, empty | A bucket for a second copy, such as `https://s3.ap-south-1.amazonaws.com/my-bucket/vowtro` |

**With a managed Postgres,** run `/vowtro migrate` with both addresses before each new version: it signs in as the owner, updates
the tables, and makes the login from `VOWTRO_DATABASE_URL` with just the rights it needs. Then start the app without
`VOWTRO_OWNER_DATABASE_URL`. The app also runs with a single login that owns everything, and then warns about it in its log.

The image runs the web app and the worker together. To split them, run it twice with the commands `serve` and
`worker`.

## Plans and licence keys

There are [two editions](../LICENSING.md). The community edition is always on the free plan and takes no key. The commercial edition is on the free plan until it gets one.
You can change between them at any time, on the same database.

On the free plan everything works, public pages say "Protected by Vowtro", and one website can use the cookie banner. Starter and Growth keep that line on the cookie banner and the consent pages only.
Enterprise goes without it. Growth and Enterprise add the [panel for your own platform](integrate.md#show-vowtro-inside-your-own-platform) and
[team tools](integrate.md#post-to-slack-teams-and-other-tools). Starter can have team tools and more websites as add-ons. They are part of the key. The key goes under **Settings, Plan**. It is checked on the server and nothing is
sent out. After it ends there are 14 days to renew, and only then does the free plan return. Websites added under a bigger
plan keep their banner, but cannot be exchanged for others.

A key works on one installation. The customer sends the **installation code** shown under Settings, Plan, and the key is
made for that code. The code comes from `VOWTRO_SECRET_KEY`, so it stays the same after a move or a restore.

For Rivetron, to issue keys:

```sh
cd app
go run -tags ee ./cmd/licence new-pair            # once. Keep the private key in a password manager
docker build --build-arg EDITION=ee --build-arg LICENCE_KEY=<public> -t vowtro:latest .
VOWTRO_LICENCE_PRIVATE_KEY=<private> go run -tags ee ./cmd/licence issue -company "Acme" -install <code> -plan starter -days 365
# With add-ons, for Starter only: -team-tools -extra-sites 2
```

An image built without `EDITION=ee` or without `LICENCE_KEY` accepts no keys. One built with the demo's key only runs on localhost. A key cannot
be cancelled before it ends, so sell the year up front, or issue shorter keys.

### If you change Vowtro

Under the AGPL, the people who use your version over the network must be able to get its source. Set `VOWTRO_SOURCE_URL` to where it is. The page `/about`, behind "Protected by Vowtro", links there.
Keep that line and that page, and say on it who changed Vowtro. [LICENSING.md](../LICENSING.md) has the details.

## Usage analytics

Off until an admin turns on the **Usage analytics** module. It counts actions such as `page_viewed` and
`request_completed`, with no names, emails or text. Tell a customer before you send their counts anywhere.

- `local` keeps them in Vowtro's database for 180 days and shows them under Settings.
- `webhook` posts signed batches to `VOWTRO_ANALYTICS_WEBHOOK_URL`, signed with `VOWTRO_ANALYTICS_WEBHOOK_SECRET`.
- `bigquery` loads them into `VOWTRO_BIGQUERY_PROJECT`, `VOWTRO_BIGQUERY_DATASET` and `VOWTRO_BIGQUERY_TABLE`. Create the
  dataset first. Give the app a service account with *BigQuery Data Editor* on the dataset and *BigQuery Job User*
  on the project, mount its key file, and set `GOOGLE_APPLICATION_CREDENTIALS` to its path. In BigQuery's
  free sandbox, tables disappear after 60 days.

## Host it for a customer

```sh
./new-customer.sh acme privacy.acme.com 8101
```

This makes a separate folder with its own containers, database and key, and prints the start command and proxy
line. Send the customer their address and setup code. They connect their systems themselves, or give you the
details over a private channel. See [Connect your systems](integrate.md).
