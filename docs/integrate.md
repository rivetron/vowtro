# Connect your systems

Add each place that holds personal data under **Data map**. Pick the first option that fits.

| Option | Use it for | You need |
| ------ | ---------- | -------- |
| Database, cache, queue or search engine | [104 kinds](#databases-queues-and-other-stores), from Postgres to Kafka | A user limited to what is involved |
| Web API | A tool with an API, such as a help desk or CRM | Its API token and the find, stop and delete calls |
| Webhook | Anything else you can write code for | One address that answers signed calls |
| By hand | Paper, spreadsheets, an accountant | A person who confirms each step |

**Add to the map** also has two shortcuts. **Databases on a server** lists every database there, so you can add many
at once. **Tools you use** is a list to pick from. Some tools come with the calls filled in; those were written from
the vendors' documentation and not yet tried on live accounts, so test them on an account of your own first.

### Start with a login that only reads

For a new system, **your team deletes**. Vowtro looks up where someone's data is and what your rules say about each field. After a
person approves, it tells your team by email what to do. Someone deletes it and presses **Check and confirm**. Vowtro
looks for itself, and refuses if it still finds records. After 1, 7 and 30 days it looks again. A login that can only read is enough.

When you trust it, open the system on the data map, choose **Vowtro** under "Who deletes here, once a person approved it?", and give the
login the right to change data. Do this for one system at a time. A person still approves every deletion, and it waits
[an hour](self-hosting.md#settings), in which an approver can cancel it.

## Databases, queues and other stores

Pick the product by name. Its form shows what the address looks like and what is special about it.

| Group | Tried on a running copy | Not tried yet |
| ----- | ---------------------- | ------------- |
| Databases | PostgreSQL, MySQL, MariaDB, SQL Server, Oracle Database, CockroachDB, YugabyteDB, TiDB, Turso and libSQL, rqlite, Google Cloud Spanner, openGauss, Firebird, InterSystems IRIS, Apache Ignite, H2, SQLite files, Microsoft Access files | OceanBase, GoldenDB, Cloudflare D1, GaussDB, KingbaseES, HighGo, Vastbase, UXDB, GBase 8c, KWDB, IBM Db2, IBM Informix, SAP HANA, OceanBase, Oracle mode, Dameng DM8, YashanDB, XuguDB, Oscar (ShenTong), SUNDB, GBase 8s |
| Warehouses and analytics | ClickHouse, Google BigQuery, Trino, Apache Doris, StarRocks, Databend, DuckDB files | Snowflake, Databricks SQL, Amazon Redshift, Presto, GBase 8a, Teradata, Vertica, Exasol, Apache Hive, Apache Spark SQL, Apache Kyuubi, Apache Impala, Transwarp Inceptor and ArgoDB, Apache Kylin |
| Time series | QuestDB, InfluxDB 2, InfluxDB 3, VictoriaMetrics, Prometheus, TDengine, CnosDB, Apache IoTDB | None |
| Documents, search and vectors | MongoDB, Elasticsearch, OpenSearch, Amazon DynamoDB, Apache Cassandra, ScyllaDB, Apache CouchDB, Neo4j, Apache HBase, Apache Solr, Meilisearch, Qdrant, Weaviate, Chroma, Milvus | Easysearch |
| Caches and settings | Redis, Valkey, Dragonfly, Memcached, etcd, Consul, Apache ZooKeeper, Nacos | None |
| Queues and streams | Apache Kafka, RabbitMQ, Apache Pulsar, Apache RocketMQ, NATS JetStream, MQTT, Redis Streams, Amazon SQS | Amazon SNS, Amazon Kinesis, Amazon EventBridge, Google Cloud Pub/Sub, Azure Service Bus |
| Anything else | [Any database with a JDBC driver](#the-bridge) | |

**Not tried yet** means built from the maker's documentation and never run against the real product. The list in Vowtro
marks each one. Spanner, BigQuery, DynamoDB and SQS were tried with emulators, not with an account at Google or Amazon. Test either sort on a copy first, and tell us what happened. Two products are missing on purpose: Manticore Search
and NebulaGraph. Use a webhook for those.

Four things differ between them:

| What it is | What you tell Vowtro | What it does |
| ---------- | -------------------- | ------------ |
| Tables, documents and vectors | The table, the match and key columns, and what happens to each field | Everything below under [tables](#tables) |
| Keys, such as in Redis | Patterns with a stand-in: `session:{id}:*`, `cart:{email}` | Finds, copies and deletes those keys. It has no way to stop a use |
| Time series | The series, and the label that says who it is about | Finds, copies and deletes the series |
| Queues and streams | The topic, and a secret for the signature | [Sends a message](#queues-and-streams) and waits for an answer |

Each system knows people by one thing: email, phone or your own ID. An email address inside a key has to be in small letters.

### The bridge

Some databases only have a Java driver, such as Db2, SAP HANA or Teradata. `./setup.sh bridge` starts a small program
beside Vowtro that speaks to them. [How to set it up](self-hosting.md#reach-databases-that-need-a-java-driver).

### Queues and streams

A message cannot be taken back or checked, so Vowtro tells the readers of a topic what to do and waits. The message goes to
one topic of yours, with the signature in the header `Vowtro-Signature`:

```json
{"id":"0b6…","action":"delete","subject":{"email":"asha@example.com"},"purposes":["marketing"],"at":"2026-12-28T10:00:00Z"}
```

1. Check the signature as for a [webhook](#webhook), but compare its time with `at` and not with your clock: a message may
   have waited for hours.
2. Do what `action` says: `stop`, `start` or `delete`. The same message can arrive twice.
3. Confirm it with a key that has `steps:confirm`: `POST /api/v1/tasks/<id>/confirm` with `{"note": "Deleted from the ranking"}`.
   The note goes into the evidence, so leave the person out of it. If a `delete` found nothing to remove, add
   `"nothing": true`. When no system held anything, Vowtro tells the person so.

Without a confirmation the step stays open until someone on your team confirms it by hand.

- MQTT, Kinesis and EventBridge have no headers. There the message is `{"signature": "…", "event": "…"}`, and `event` is the
  signed text.
- In a compacted Kafka topic, Vowtro can remove a person by itself: name the topic and what its key looks like.
- Old messages stay until the topic's own retention ends. Vowtro does not read or delete them.

## Tables

This is how a Postgres user is made. Other databases need the same rights under their own names.

```sql
create role vowtro login password '…';
grant select on customers, orders to vowtro;
-- Only if Vowtro should delete, and not your team:
grant update, delete on customers, orders to vowtro;
```

**Large tables need an index** on the match column. Vowtro tests every connection once a day, and when a search would read a whole
large Postgres table it writes the missing index on the system's card, ready to copy. It never makes one by itself. When the match
column is the email address, the index has to be on `lower(email)`, because people do not write their address the same way every time.

If one identifier matches more than 10 different keys, Vowtro deletes nothing and says so. In a table where one person has
many rows, such as page views, use the match column as the key column too.

**You decide what a deletion does to each field.** The answers are on the system's card in the data map.

| Answer | What happens |
| ------ | ------------ |
| Delete | The whole row goes |
| Empty | The row stays and the field becomes blank. Not possible for a column that must have a value |
| Mask | The row stays and the text becomes `masked-` and random characters. The old value cannot be worked out from it |
| Keep | Nothing. You give a reason, which is shown before each deletion and in the evidence |

**Before a deletion, you see what goes.** The approver gets the number of rows in each table. When the deletion runs, Vowtro counts again,
in the same transaction where there is one. If it finds another person, a table nobody saw, or more than ten rows or a tenth more, it changes nothing and
asks again. An approver can also pause all deletions with one button on the requests page.

**Tables that belong to a person through others.** Orders have a customer, and items have an order. Add such tables with any number of steps between them.
Vowtro suggests them from the foreign keys and deletes from the far end first, all or nothing. Some, such as MongoDB, Turso and BigQuery, have no
transaction over several tables here. There Vowtro tries again until all of it is done. All tables have to be in one database.

**What the database does by itself** is on the system's card for PostgreSQL, MySQL and MariaDB: tables it would delete from along with yours, and
triggers that would run.

**New columns and tables are noticed.** Once a day Vowtro reads the names of tables and columns, and
asks about names that look personal. It reads no rows unless you switch that on. It also sees tables the `vowtro` user cannot open; grant access before you choose
delete, empty or mask. Until you answer, everyone who approves a deletion sees that the field is not covered.

It goes by name, so it misses unclear ones such as `notes` or `col_7`. Add those to **Personal data it holds** yourself, or tick **Look at
rows to find personal data** on that system. Vowtro then reads up to 200 rows of each table once a day and recognises email addresses, phone numbers, Aadhaar
numbers, PANs, GST numbers, cards, bank accounts, IP and UPI addresses. It keeps none of the values and only suggests the column. It is off until an admin ticks it, and both
switching it on and off are in the evidence. It cannot recognise names of people.
Web APIs and webhooks are not read this way: there, your own delete call decides what is removed.

**The system's own backups** still hold a deleted person for a while. Write down after how many days they are gone. The report then names that day, and up to 100 days Vowtro looks once more on it.

**Passwords** can stay in your own secret store: write `$(name)` in the address. [How to set it up](self-hosting.md#keep-passwords-out-of-vowtro).

**Many databases.** Give each one a service name, and the map groups them. Vowtro suggests what a deletion does to each
field and leaves deletion off until you have checked it. Once a day it lists the databases on your connected servers and
asks about new ones. The user can list a database without being able to open it; grant `connect` and `select` first.

**Your own IDs.** Many services only know a customer number. In the database that holds both the email and the number,
fill in **Column with your own ID**. When a request arrives with an email, Vowtro looks the number up there. If two
people match, it stops and asks a person.

## Webhook

Vowtro sends a `POST` with JSON. Answer within 30 seconds.

| `action` | Do this | Answer |
| -------- | ------- | ------ |
| `test` | Nothing | `{"status":"done"}` |
| `find` | Count the person's records | `{"status":"done","count":2}` |
| `stop` | Stop using the data for `purposes` | `{"status":"done"}` |
| `in_use` | Count the records still used for `purposes` | `{"status":"done","count":0}` |
| `delete` | Delete the person | `{"status":"done","count":2}` |
| `read` | Return what you hold, for someone who asked to see it | `{"status":"done","records":[{"table":"subscribers","rows":[{"email":"…"}]}]}` |
| `start` | They agreed to `purposes`. Use the data for those again | `{"status":"done"}` |
| `match` | Compare hashes after a restore | `{"status":"done","matches":[{"email":"…"}]}` |

```json
{"id":"0b6…","action":"delete","subject":{"email":"asha@example.com"},"purposes":["marketing"]}
```

- Answer `{"status":"pending"}` for slow work. Vowtro asks again with the same `id` for up to 48 hours.
- Answer `{"status":"unsupported"}` if you cannot do it. A person is asked instead.
- For `read`, an empty `records` list means that you hold nothing. Leave passwords and tokens out.
- For `in_use`, count what is really in use. If you cannot tell, answer `unsupported`, never `0`: Vowtro then sends
  `stop` again.
- The same `id` can arrive twice, and for different actions. Doing the work twice must be harmless.

**Check the signature** on every call, before reading the body:

```js
import { createHmac, timingSafeEqual } from "node:crypto";

// header: "t=1766500000,v1=<hex>", from Vowtro-Signature. body: the raw bytes, as text.
export function fromVowtro(header, body, secret) {
  const [, t, sent] = /^t=(\d+),v1=([0-9a-f]{64})$/.exec(header ?? "") ?? [];
  if (!t || Math.abs(Date.now() / 1000 - Number(t)) > 300) return false;
  const expected = createHmac("sha256", secret).update(`${t}.${body}`).digest();
  return timingSafeEqual(expected, Buffer.from(sent, "hex"));
}
```

**For `match`**, compute `HMAC-SHA256(match key, identifier)` in hex for each person you hold, and return those whose
hash is in `hashes`. Lowercase and trim emails. Keep only digits and `+` in phone numbers. The match key is on
the system's card in the data map.

## When someone asks to see their data

For an **access** or **portability** request, Vowtro copies what each system holds into one file. Nothing goes out by itself:

1. **Vowtro gathers.** Columns that look like passwords, tokens or codes are never stored, only named.
2. **You check.** Untick a system, a table or a column that is about someone else or is a business secret. The file says
   what is missing.
3. **You make sure a second time who is asking,** and write down how. Someone who only got into their inbox must not get this.
4. **They open it.** Vowtro emails a link, and you tell them the code on the phone. Or download the file and hand it over your own way,
   as a page or as JSON.

| Option | Where the copy comes from |
| ------ | ------------------------- |
| Tables, keys and time series | Vowtro reads the person's rows, up to 5,000 in one table |
| Web API | The **Read** call, or without one, what the **Find** call returned |
| Webhook | Your answer to `read` |
| Queues, and systems done by hand | Someone pastes what it holds into the step |

The copy is deleted when the request ends. The file that was sent is deleted after 14 days.

## After use is stopped

A **Withdrawal** is not over when use stops: an old list gets imported, or a sync turns a setting back on. Vowtro
checks each system again after 1, 7 and 30 days. If use has started again, it stops it, records it and alerts your team.

| Option | How Vowtro can tell |
| ------ | ------------------- |
| Tables | The stop column no longer holds the stop value. Use a fixed value, such as `false` |
| Web API | The field you name no longer holds its stopped value. Without a field, Vowtro sends the stop call again each time |
| Webhook | Your answer to `in_use` |
| Queues | Your service or your team confirms again |
| By hand | It cannot. The report says so |

**Tell Vowtro when someone agrees again**, with the consent call below. It then leaves their use on. If they only sign
up again in the tool itself, Vowtro cannot know and stops it again.

## Ask people for consent

Under **Consent, Consent page**, choose what to ask for and open the page. You need a published privacy notice, a
description of each purpose in the data map, and a mail server. Then pick any of these:

| Way | What you do | When a yes counts |
| --- | ----------- | ----------------- |
| Link or QR code | Share `/agree`, or print the code for a counter or a bill | After they press the button in an email to them |
| Your own form | Add two lines to your sign-up page, below | When your server sends it |
| Email | Enter addresses under **Ask people** | After they answer behind their private link |
| WhatsApp | Connect your number, below | When they press Yes in the chat |
| Older list | **Records, Import a list** takes a CSV file | At once. Without a day, a notice and how they agreed, it is marked **No proof** |

- Nothing is ticked beforehand. Only people who say they are 18 or older can say yes.
- An email is followed by one reminder after a week, and then nothing for a year. Whoever said no is not asked again.
- **Only write to people you may already write to.** In some countries, an email that asks for marketing consent is
  marketing itself. Vowtro asks for your reason and keeps it, but does not check it.
- Every message links to **My choices**, where people see and change what they agreed to. Taking something back there
  opens a withdrawal without an identity check.
- **Proof** next to each consent shows the exact words that person read.
- People can read and answer in every [language](#languages) you switch on.

### Inside your own form

```html
<script src="https://privacy.example.com/consent.js" defer></script>
<form method="post" action="/sign-up">
  <input name="email" type="email">
  <div data-vowtro-consent></div>   <!-- data-lang="hi" picks a language -->
  <button>Sign up</button>
</form>
```

The questions take the look of your page. The form then has a field called `vowtro_consent`. On your server, add who the
person is and pass it on:

```js
await fetch(`${VOWTRO}/api/v1/consents`, {
  method: "POST",
  headers: { Authorization: `Bearer ${KEY}` },
  body: JSON.stringify({ ...JSON.parse(form.vowtro_consent), subject: { email: form.email } }),
});
```

Your sign-up still works when Vowtro cannot be reached: the questions are then missing, so treat an empty field as no
answer. With a content security policy, allow your Vowtro address in `script-src` and `connect-src`.

### WhatsApp

You use your own WhatsApp Business account, and pay Meta if it charges anything. This was built with Meta's documentation
and a simulator, and has not been tried on a real number yet.

1. In Meta's developer pages, create an app with WhatsApp and add your number.
2. Copy the phone number ID, a permanent access token and the app secret to **Consent, WhatsApp**.
3. Copy the callback address and verify token from there to Meta's webhook settings. Subscribe to `messages`.

People write first, from the link or the QR code. Vowtro then asks about one use at a time, with buttons. `STOP` takes
everything back. Vowtro keeps the answers, not the messages, and does not answer other questions.

### Tell your systems about a yes

| Option | What Vowtro does |
| ------ | ---------------- |
| Tables | Writes the **start value** into the stop column. Without one, the evidence says it is left to you |
| Web API | Sends the **Allow use** call. Without one, the same |
| Webhook | Sends `start` |
| Queues | Sends a message with `start` |
| By hand | The evidence says it is left to you |

A database or web API has one switch for all its purposes, so it stays off while the person says no to one of them.
Consents your own server sends with an API key are not passed on, because your systems know already.

## Send things to Vowtro

Create a key under **Settings, API keys**. Keep it on your server, never in a web page. Your installation describes every
call at `/api/v1/openapi.json`, which Postman and client generators can read.

```sh
# Someone ticked a consent box
curl "$VOWTRO/api/v1/consents" -H "Authorization: Bearer $KEY" -d '{
  "subject": {"email": "asha@example.com"}, "purposes": ["marketing"], "notice_version": "2026-12"}'

# A signed-in person withdrew it
curl "$VOWTRO/api/v1/requests" -H "Authorization: Bearer $KEY" -d '{
  "kind": "withdrawal", "subject": {"email": "asha@example.com"}, "purposes": ["marketing"],
  "verified_note": "Signed in to their account"}'

# A backup was restored
curl -X POST "$VOWTRO/api/v1/systems/$SYSTEM_ID/restored" -H "Authorization: Bearer $KEY"

# Which features are on for this user?
curl "$VOWTRO/api/v1/flags/evaluate" -H "Authorization: Bearer $KEY" -d '{
  "user_id": "42", "attributes": {"country": "IN"}}'
```

| Permission | Allows |
| ---------- | ------ |
| `consent:write` | Record, look up and ask for consent |
| `requests:write` | Open requests. `kind` is `withdrawal`, `erasure`, `access`, `correction` or `grievance`. With the DPDP module also `nomination`. With the GDPR module also `objection`, `restriction` or `portability` |
| `requests:read` | `GET /api/v1/requests` and `/requests/{id}`, without the person's details. The id can be the reference, such as `VTO-00012` |
| `restores:write` | Report a restore |
| `steps:confirm` | Confirm a step that Vowtro sent through a [queue](#queues-and-streams), or a deletion that your team does and Vowtro then checks. Nothing else |
| `flags:read` | Evaluate feature flags |
| `ai:read` | The assistant endpoint |
| `panel:open` | Open the [panel](#show-vowtro-inside-your-own-platform) for someone on your team, to look |

Only send `verified_note` if you really checked who the person is. Without it, the request waits for your team. No
key can approve a deletion.

## Hear from Vowtro

Add an address under **Settings, Webhooks**. Messages are signed the same way and carry only references:

```json
{"id":"evt_…","event":"request.completed","at":"2026-12-23T10:00:00Z",
 "data":{"request_id":"…","ref":"VTO-00012","kind":"erasure","status":"completed"}}
```

Answer with any 2xx status within 30 seconds. Otherwise Vowtro tries four more times, after about 10, 20, 40 and 80
seconds, and then gives up. The list of webhooks shows how the last one went. The same event can arrive twice, with the same `id`.
**Send a test** next to an address sends an event called `test` at once and shows what came back.

| Event | When |
| ----- | ---- |
| `request.received` | A request came in and waits for the identity check |
| `request.needs_review`, `request.needs_approval` | Your team has to answer it, or decide what is deleted |
| `request.due_soon` | Seven days are left |
| `request.completed`, `request.closed` | It is finished, or ended without being carried out |
| `task.failed`, `task.needs_person` | A step in one system failed, or has to be done by hand. `system` in the data is its name |
| `data.returned`, `use.resumed` | Deleted data came back, or stopped use started again |
| `consent.granted`, `consent.withdrawn` | Someone agreed to a use, or took it back |
| `incident.opened`, `incident.due_soon` | A data incident was opened, or a report about one is due within a day |
| `control.failed` | A SOC 2 control stopped working |
| `system.failing`, `system.working` | A connected system stopped answering, or answers again |
| `backup.failed` | A backup of Vowtro's own database did not work |
| `evidence.stamped` | An outside service signed the newest entry of the evidence. The signed answer is in the data |
| `evidence.added` | Every entry of the evidence, to keep a copy elsewhere. Webhooks only, and there can be many |

## Post to Slack, Teams and other tools

For people instead of programs: **Settings, Team tools**. It comes with Growth and Enterprise, or as an add-on to Starter.

| Tool | What it asks for | What an event becomes |
| ---- | ---------------- | --------------------- |
| Slack, Microsoft Teams, Google Chat, Mattermost, Discord, Zoho Cliq | The address of an incoming webhook for one channel | A message with a link to Vowtro |
| PagerDuty | The integration key of a service, and its region | An alert. It closes when the system works again, or the request ends, if you also choose those events |
| Jira, Linear, Asana | A token, and the project or team | An issue or a task. Finishing it there changes nothing in Vowtro |

- **What a message says:** what happened, the reference and the kind of request. Never a name, an address or what someone wrote.
- **Nothing is decided in the chat.** The link opens Vowtro, where people sign in and approve as always.
- **Teams:** Microsoft [switched off](https://learn.microsoft.com/en-us/microsoftteams/platform/webhooks-and-connectors/how-to/add-incoming-webhook) the old Incoming Webhook connector in May 2026. Make the address with Workflows in the channel. Vowtro refuses the old kind.
- **Jira:** only `yourcompany.atlassian.net` addresses. Use an account that may create issues in that one project and nothing else.
- **Keys** are stored encrypted and never shown again. To change one, disconnect the tool and connect it again.
- **If a message fails,** Vowtro tries again as it does for webhooks, so one can arrive twice. The list shows how the last one went.
- **When the plan ends,** the tools pause after the 14 days to renew. Emails and webhooks go on.

These follow each vendor's documentation as read on 2026-12-28. None has been tried on a live account yet, so press **Send a test**
after connecting. Zapier, Make and n8n can start from a [webhook](#hear-from-vowtro).

## Show Vowtro inside your own platform

The panel comes with the Growth and Enterprise plans. Webhooks and the API are on every plan. Three ways to bring Vowtro into your CRM or internal tool:

| Way | You build | Good for |
| --- | --------- | -------- |
| [Webhooks](#hear-from-vowtro) and the [API](#send-things-to-vowtro) | The screens yourself | A status or a number in your own design. Approving stays in Vowtro |
| **The panel** | About 20 lines | Your team doing the daily work in your tool |
| A link to Vowtro | Nothing | A small team that does not mind a second tab |

The panel is a section with requests, consent, the data map, vendors, incidents, evidence, GDPR records and SOC 2 readiness. It
takes the look of the page around it.

1. **Settings, Your platform:** switch it on and enter the address of your tool.
2. **Settings, API keys:** create a key that may open the panel. Name it after your tool; the evidence then says
   "Meera Iyer in Harbour CRM".
3. **Settings, Team:** add everyone who uses it, with the address they have in your tool.
4. On your server:

```js
app.post("/vowtro-token", signedIn, async (req, res) => {
  const answer = await fetch(`${VOWTRO}/api/v1/panel/sessions`, {
    method: "POST",
    headers: { Authorization: `Bearer ${KEY}` },
    body: JSON.stringify({ email: req.user.email }), // from your session, never from the page
  });
  res.status(answer.status).json(await answer.json());
});
```

5. On your page:

```html
<script src="https://privacy.example.com/panel.js" defer></script>
<vowtro-panel token-url="/vowtro-token"></vowtro-panel>
```

### One customer's card

On the page of a contact in your CRM, show what that person agreed to and their open requests. Name the person on your
server when it opens the session, by email, phone or your own ID:

```js
body: JSON.stringify({ email: req.user.email, person: { external_id: contact.id } }),
```

```html
<vowtro-panel token-url="/vowtro-token?contact=42"></vowtro-panel>
```

**Check on your server that this employee may see that contact.** Vowtro cannot know. The token then opens this one card and
nothing else, and the card only shows. It is as tall as its content.

### Who may do what

| Role in Vowtro | In the panel, at once | After a code from their own authenticator app |
| -------------- | --------------------- | --------------------------------------------- |
| Viewer | Look | The same |
| Approver | Look | Approve and change, for an hour |
| Admin | Look | The same as an approver. Settings stay in Vowtro |

Your tool only says who is there. A role that changes in Vowtro counts at once, and so does a person you disable or a key you
revoke. Someone who only loses access to
your tool can keep an open panel for up to two hours, so disable approvers in Vowtro as well.

### Its look

| What | Where it comes from |
| ---- | ------------------- |
| Text colour, background, font, text size | The page around it. It follows your dark mode |
| Buttons and links | `accent-color` on `vowtro-panel` in your style sheet. Without it, the brand colour from Vowtro |
| Corners, height | `border-radius` and `height` on `vowtro-panel` |
| A web font | `font-file="/fonts/yours.woff2"`, one file on your own site. Fonts installed on the device work without it |
| Icons | `<svg data-icon="requests">…</svg>` inside the element. Names: `overview`, `requests`, `incidents`, `map`, `consent`, `vendors`, `evidence`, `records`, `controls`. Each must be complete in itself and is shown in one colour |
| Pages | `pages="requests consent"`. With one page the tabs go away, so your own menu can change it |

Vowtro changes a text colour that would be hard to read on your background.

If your page signs its calls in its own way, set `getToken` on the element to a function that returns the token. With a
content security policy, allow your Vowtro address in `script-src` and `frame-src`. If your tool is public and Vowtro is on a
private network, Chrome asks people for permission first.

## Show the request form on your site

Link to `/request`, or embed it after adding your site to `VOWTRO_FRAME_ANCESTORS`:

```html
<iframe src="https://privacy.example.com/request" title="Privacy request" width="100%" height="1100"></iframe>
```

With a [mail server](self-hosting.md#put-it-on-the-internet), Vowtro writes to people who use the form, in their language:

1. **When it arrives:** the reference, the date they will have an answer by, and a button to confirm that it was them. If they only gave
   an email address, that is the identity check and the work starts. If they gave more, your team checks the rest.
2. **When it is finished:** what you wrote for them. If something has to be kept, Vowtro asks you to say what and why.

Requests your own systems send with a key, and those your team adds, get no emails. Answer those yourself.

## Cookie banner

List your websites under **Cookie banner**, then put this first inside `<head>` on every page:

```html
<script src="https://privacy.example.com/banner.js"></script>
```

Without `async` or `defer`, because it has to run before the scripts it holds back. Then mark those:

```html
<script type="text/plain" data-vowtro="analytics" src="https://…"></script>
<iframe data-vowtro="marketing" data-src="https://…"></iframe>
```

- Under **Where it appears** you pick one of nine places: four corners, a bar at the top or bottom, a panel on either side,
  or the middle. The "Cookie settings" button stays at the bottom left or right.
- The categories are `preferences`, `analytics` and `marketing`. Nothing in them runs before a yes.
- Google Consent Mode is told the answer: denied at first, then what the visitor chose.
- When someone takes permission back, the cookies you listed are removed and the page loads again. A script on your page
  can only remove cookies of your own domain, not those of others.
- If Vowtro cannot be reached, earlier answers still count and nothing new is allowed.
- `Vowtro.open()` opens the choices from your own link. `Vowtro.allowed("analytics")` tells your code the answer, and the
  `vowtro:consent` event fires when it changes.
- With a content security policy, allow your Vowtro address in `script-src` and `connect-src`.

Vowtro does not search your site for scripts. One you have not marked runs as before.

### Browsers that ask not to share data

Some browsers send [Global Privacy Control](https://globalprivacycontrol.org), which several US states make binding. The
banner then keeps marketing off, also after "Accept all", and says so. A yes to marketing from before the signal is taken
back. The visitor can still switch marketing on under "Choose". Each answer records whether the signal was there.

This covers one browser. If the visitor signs in to your product, passing the choice on to their account is up to you:
listen for the `vowtro:consent` event.

## Languages

Under **Languages** you switch on what people can read. The consent page, its emails, WhatsApp, `consent.js`, the
request form, the cookie banner and the privacy notice all use the same list. The admin tool stays in English.

| Ready to use | |
| --- | --- |
| Indian languages | Hindi, Bengali, Marathi, Telugu, Tamil, Gujarati, Kannada, Malayalam, Punjabi, Odia, Assamese, Urdu |
| Others | English, Spanish, French, German, Italian, Portuguese, Dutch, Arabic |

- **These translations were written by an AI and no native speaker has read them yet.** Have someone read a language
  before you switch it on. Every word can be changed.
- Any other language works once you type in its words. That includes the other ten of the 22 languages the DPDP Act
  names: Bodo, Dogri, Kashmiri, Konkani, Maithili, Manipuri, Nepali, Sanskrit, Santali and Sindhi.
- Your own texts need your own translation: the name and description of each purpose, a changed banner text, and the
  notice. The page lists what is missing. If you change the request form's introduction, other languages keep ours until
  you translate yours.
- A page is offered in a language only when nothing is missing there. The request form is less strict: a purpose without a
  translation shows its original name. If you change the banner's text later, its translations are left out until you
  redo them, and the screen says so.
- Consent records and banner choices keep the language the person read.

People see the language they picked before. Without one, a page of Vowtro follows the browser, and the banner follows your
website's `<html lang>`. To choose it yourself:

| Where | How |
| ----- | --- |
| Consent page, request form, notice | Add `?lang=hi` to the address |
| Cookie banner | `<script src="https://privacy.example.com/banner.js" data-lang="hi"></script>` |
| Your own form | `<div data-vowtro-consent data-lang="hi"></div>` |

## Privacy notice

**Privacy notice** drafts one from the data map, the vendor list and the banner. Edit it, have a lawyer read it, and
publish it at `/notice`. When the map changes, Vowtro says so and shows which parts differ. If you already have a notice
elsewhere, put its address under **Settings, Appearance** and that one is linked instead.

The draft can be filled in for each ready language. What your team typed on other screens, such as retention notes, stays
in the team's language there, so read each version before you publish.

## GDPR records

Turn on the **Europe and the UK (GDPR)** module. Say the legal basis of each purpose, and the country and safeguard of
each vendor. **GDPR records** then shows the record of processing and what is still missing. Print it or download it.

An **objection** or a **restriction** stops the chosen uses in every connected system as soon as the person is checked,
the same way a withdrawal does, and is rechecked while it lasts.

## SOC 2 readiness

Turn on the **SOC 2 readiness** module and choose what the audit covers. Vowtro checks 13 controls every day. For the
others, look, write down what you saw and link to the proof. Give your auditor the export for the period, or a
**Viewer** account. Only an independent CPA firm can issue the report.

## AI assistants

Claude and other assistants connect through MCP. **Settings, AI assistant** switches the module on, creates the key and shows
the command to copy. For Claude Code it is:

```sh
claude mcp add --transport http vowtro https://privacy.example.com/mcp --header "Authorization: Bearer $KEY"
```

| Tool | What it reads |
| ---- | ------------- |
| `overview` | What needs attention now |
| `data_map` | Each system, the kinds of data in it, why, and where it goes |
| `list_requests` | The latest 100 requests, with status and due date |
| `request_steps` | The steps of one request, system by system |

It cannot see who a request is about, and it cannot change anything. What it reads goes to the company that runs the
assistant. For any other client, the address is `/mcp` over Streamable HTTP, with a key that has `ai:read`. Assistants that
only sign in with OAuth cannot connect yet. The demo has a page to try it: http://localhost:8091/assistant.
