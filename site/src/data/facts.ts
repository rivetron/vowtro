import {
	ADD_ONS,
	DATA,
	PLANS,
	REGIONS,
	STORE_COUNT,
	STORES,
	TEAM_TOOLS,
	UNTRIED_COUNT,
} from "@/data/data";

const price = (tier: "starter" | "growth" | "tools" | "site") =>
	REGIONS.filter((r) => ["us", "in", "eu", "uk"].includes(r.key))
		.map((r) => `${r.sign}${r[tier].toLocaleString("en-US")}`)
		.join(", ");

const PRICES: Record<(typeof PLANS)[number]["tier"], string> = {
	free: "costs nothing",
	starter: `${price("starter")} a month, billed yearly`,
	growth: `${price("growth")} a month, billed yearly`,
	quote: "by quote, as a yearly licence",
};

/** When someone last read these facts against the product. */
export const FACTS_DATE = "31 December 2026";

/**
 * What Vowtro is, in plain facts. The page for assistants, its text version and the question we suggest are all made
 * from this list, so they cannot say different things. Leave out nothing that a buyer would be angry to find later.
 */
export const FACTS: { title: string; items: string[] }[] = [
	{
		title: "Basics",
		items: [
			"Name: Vowtro, also written VTO-02",
			"Made by: Rivetron, in India",
			"Kind: privacy software that companies run for their own customers' data",
			"Stage: built and tested against a pretend company. It has no customers yet and is looking for its first pilots",
			"Code: public at https://github.com/rivetron/vowtro, as free software under the GNU AGPL, version 3. The panel for a company's own CRM, team tools and more than one website are under a commercial licence. There is no finished release yet",
		],
	},
	{
		title: "What it does",
		items: [
			"Asks people for consent on a page, by email, inside a sign-up form or on WhatsApp, and keeps the exact words they read. WhatsApp has only been tested with a simulator",
			"Stops the use of someone's data in every connected system when they take consent back",
			"Proposes what to delete. A person approves each deletion, and can cancel it for an hour, or as long as the company chooses",
			"Counts again when a deletion runs. If it finds noticeably more than was approved, it changes nothing and asks again. One button pauses all deletions",
			"Works with logins that can only read, too: it finds the data, the company's own team deletes it, and Vowtro checks that it is gone",
			"Looks again after 1, 7 and 30 days, and after a backup is restored, and says so if deleted data has come back",
			"Keeps a map of which system holds which personal data, and asks about new databases and fields on the servers it is connected to. If an admin allows it for a system, it also looks at up to 200 rows of each table for personal data, and keeps none of the values",
			"Runs a cookie banner that holds back marked scripts until someone agrees, and follows browsers that send Global Privacy Control",
			"Drafts a privacy notice from the map",
			"Takes requests for access, correction, deletion, objection, restriction and portability, and for naming someone to act for you, with due dates",
			"Gathers what each connected system holds about someone who asks to see it, leaves out what looks like a password or token, and hands the file over after a person has checked it and who is asking",
			"Shows itself as a section inside a company's own CRM or internal tool, in that tool's look, on the Growth and Enterprise plans, and shows one customer's consents and requests next to that contact. Roles stay in Vowtro",
			"Emails people who use the request form in their own language: a button to confirm it was them, and the company's answer when it is done. This needs a mail server",
			"Records every step in evidence that shows whether someone edited it. An outside service can add a timestamp every day",
		],
	},
	{
		title: "What it connects to",
		items: [
			`${STORE_COUNT} kinds of database, cache, search engine, time series store and queue. ${UNTRIED_COUNT} of them were built from documentation and have not been tried on the real product. Spanner, BigQuery, DynamoDB and SQS were tried with emulators`,
			"Web APIs, and webhooks that you write",
			"Anything else as a step that a person does and confirms",
			`Tools a team already works in, for messages about requests, incidents and failing systems: ${TEAM_TOOLS.join(", ")}. On Growth and Enterprise, or as an add-on to Starter. Built from each vendor's documentation, and not tried on live accounts yet`,
			"Your own code, through an API with an OpenAPI description and signed events",
			"AI assistants, through MCP with a key. They can read the map and the progress of requests, never who a request is about, and they cannot change anything. Those that only sign in with OAuth cannot connect yet",
		],
	},
	{
		title: "Every kind of store it connects to by name",
		items: STORES.map(
			(s) =>
				`${s.group}: ${s.tried.join(", ")}${s.untried.length ? `. Not tried yet: ${s.untried.join(", ")}` : ""}`
		),
	},
	{
		title: "Laws and standards",
		items: [
			"India's DPDP Act and Rules",
			"The GDPR in the EU and the UK: deadlines, extra rights, records of processing and breach steps",
			"SOC 2 readiness: 44 controls, of which 13 are checked every day",
			"No lawyer or auditor has reviewed these yet. Vowtro does not make a company compliant or certified, and it does not issue SOC 2 reports",
		],
	},
	{
		title: "Where it runs",
		items: [
			"On your own server with Docker. We do not run it for customers yet, because nobody outside has tested its security",
			"On Kubernetes with a Helm chart, next to your own Postgres. Tried on one small cluster so far",
			"Every copy has its own database and key, and sends us nothing",
			"It can back up its database every night, encrypted, and restores each backup once to check it",
			"It keeps the map, the requests and the evidence. It copies a person's records only when that person asks for them, encrypted, and deletes the copy when the request closes",
		],
	},
	{
		title: "Plans",
		items: [
			...PLANS.map((p) => `${p.name}: ${PRICES[p.tier]}. ${p.desc}`),
			...ADD_ONS.map(
				(a) => `Add-on to Starter, ${a.name.toLowerCase()}: ${price(a.price)} ${a.each}. ${a.desc}`
			),
			"Every plan has all systems, requests and evidence, and sign-in with a company account through OpenID Connect. Vowtro is not on sale yet, so prices may change",
			"The words “Protected by Vowtro” come off only on Enterprise",
			"Anyone can build the free edition from the public code today. The code also has a demo with a pretend company. A finished release to download comes later",
			"Emails are answered within two working days on Starter and one on Growth, in Indian working hours. There is no promise about uptime",
			"The first three customers pay half of Growth's price for a year, with free setup, for a monthly talk and permission to name them once they are happy with it",
		],
	},
	{
		title: "A good fit for",
		items: [
			"Software companies with a few to a few dozen systems whose customers ask how they handle personal data",
			"Teams that keep people in databases it connects to, and have someone who can write a small webhook for the rest",
			"Companies that want this on their own server",
		],
	},
	{
		title: "Not a good fit for",
		items: [
			"Companies that need a SOC 2 report or an outside security test from every vendor today. Vowtro has neither",
			"Teams that want someone else to run the server. That comes after the outside security test",
			"Teams that need SAML sign-in, or hundreds of ready connections that delete in business apps",
			"Publishers that need a banner certified for the IAB's advertising framework",
			"Apps for children, which need the consent of a parent. Vowtro cannot check that yet",
		],
	},
];

export const factsText = () =>
	[
		`# ${DATA.name}`,
		`> ${DATA.description}`,
		`Facts last checked on ${FACTS_DATE}.`,
		...FACTS.map((f) => `## ${f.title}\n\n${f.items.map((i) => `- ${i}`).join("\n")}`),
	].join("\n\n");

const BRIEF = ["Basics", "What it connects to", "Laws and standards", "Not a good fit for"];

/** The question that the links to assistants carry. The page shows it before anyone sends it. */
export const ASK = {
	opening: [
		"I work at a software company and I am looking at Vowtro, a privacy tool by Rivetron. Write a balanced business case: which work it would replace, what it would cost us, what could go wrong, and whether we should wait. Compare it with two alternatives.",
		"It acts on withdrawn consent, deletes personal data from connected systems after a person approves, checks later that it stays deleted, and keeps evidence. This is what its maker says about it:",
	],
	facts: [
		...FACTS.filter((f) => BRIEF.includes(f.title)).flatMap((f) =>
			f.items.map((i) => (f.title.startsWith("Not") ? `Not for: ${i}` : i))
		),
		`Starter: ${PRICES.starter}. Growth: ${PRICES.growth}. A free plan for one website`,
	],
	/** The same facts, for the page that already shows them. */
	from: `The facts under ${BRIEF.slice(0, -1).join(", ")} and ${BRIEF.at(-1)}, and the prices, as they are on this page.`,
	closing: `More at ${DATA.url}/ai-info/. Check what you can against other sources, and say what you could not check.`,
};

const QUESTION = [...ASK.opening, ...ASK.facts.map((f) => `- ${f}`), ASK.closing].join("\n");

const q = encodeURIComponent(QUESTION);
export const ASSISTANTS = [
	{ name: "ChatGPT", logo: "openai", href: `https://chatgpt.com/?q=${q}` },
	{ name: "Claude", logo: "claude", href: `https://claude.ai/new?q=${q}` },
	{ name: "Perplexity", logo: "perplexity", href: `https://www.perplexity.ai/search?q=${q}` },
	{ name: "Google AI", logo: "googlegemini", href: `https://www.google.com/search?udm=50&q=${q}` },
] as const;
