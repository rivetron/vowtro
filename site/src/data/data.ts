import STORES from "./stores.json";

export const DATA = {
	name: "Vowtro",
	/** RVT-01 is Rivetron itself. Vowtro is the second in the series. */
	subtitle: "VTO-02",
	description:
		"Vowtro acts on withdrawn consent, checks that deleted data stays deleted, and keeps the evidence. For software companies that sell to banks and enterprises.",
	parent: "https://rivetron.dev",
	/** Rivetron's inbox, the same as on rivetron.dev. Without one, contact links are hidden. */
	email: "team@rivetron.dev",
	url: "https://vowtro.rivetron.dev",
} as const;

/** The parts of the page that the header links to, in the order they appear. */
export const NAV = [
	{ id: "how", label: "How it works" },
	{ id: "inside", label: "Inside" },
	{ id: "map", label: "Data map" },
	{ id: "check", label: "Readiness check" },
	{ id: "plans", label: "Plans" },
	{ id: "questions", label: "Questions" },
];

/** What the machine shows (containers/Machine.tsx). `clip` is the stretch it plays, in seconds of the machine's own clock. */
export const STEPS = [
	{
		key: "all",
		name: "All of it",
		text: "Vowtro in the middle, your website and requests on the left, your systems on the right.",
		clip: [399.7, 405.7],
		speed: 1,
	},
	{
		key: "find",
		name: "Find",
		text: "A new database turns up on a server you connected. Vowtro flags it and asks if it belongs on the map.",
		clip: [40.4, 55.6],
		speed: 2,
	},
	{
		key: "ask",
		name: "Ask",
		text: "Your cookie banner sits where you want it. Analytics only starts after a yes.",
		clip: [73, 87.6],
		speed: 1.7,
	},
	{
		key: "verify",
		name: "Verify",
		text: "A request waits at the gate until the person confirms it from their own inbox, or your team has checked them.",
		clip: [98.2, 106.6],
		speed: 1.4,
	},
	{
		key: "stop",
		name: "Stop",
		text: "Every connected system that used their data for marketing is told to stop.",
		clip: [108.6, 112],
		speed: 0.8,
	},
	{
		key: "approve",
		name: "Approve",
		text: "Nothing is deleted until a person turns the key.",
		clip: [131.2, 135.4],
		speed: 0.9,
	},
	{
		key: "recheck",
		name: "Recheck",
		text: "It looks again after 1, 7 and 30 days. Here an old list brings the data back, and Vowtro notices.",
		clip: [143.6, 161],
		speed: 2.2,
	},
	{
		key: "prove",
		name: "Prove",
		text: "Every step is printed on one tape. Each entry carries the hash of the one before.",
		clip: [164.2, 171],
		speed: 1.2,
	},
] as const;

/** Pictures of the product, made from the demo by scripts/shots.mjs. */
export const SCREENS = [
	{
		key: "today",
		name: "Today",
		text: "What waits for a person comes first, with its due date. The rest runs by itself.",
		alt: "The Vowtro overview: a list of requests that need an answer, their deadlines, and the systems it watches.",
	},
	{
		key: "request",
		name: "A request",
		text: "Vowtro has stopped the use and found the data. You decide what is deleted, and why something stays.",
		alt: "A consent withdrawal in Vowtro: which systems to delete from, why others keep the data, and the evidence so far.",
	},
	{
		key: "map",
		name: "The map",
		text: "Why you hold data, where it lives and where it goes. New databases show up by themselves.",
		alt: "The Vowtro data map: purposes on the left, databases in the middle, and tools that receive data on the right.",
	},
	{
		key: "controls",
		name: "Readiness",
		text: "What an auditor will look for, and what you can show today. Vowtro checks some of it every day.",
		alt: "SOC 2 readiness in Vowtro: how many controls are in place, and a list of each one with its state and next review.",
	},
	{
		key: "theme",
		name: "Your look",
		text: "Pick a theme or give it your brand colour. Your request form, banner and notice follow.",
		alt: "The appearance settings in Vowtro: ready themes, a brand colour, and a preview of the request form.",
	},
];

/** The kinds of store that Vowtro connects to by name. A test in app/internal/connector keeps the list true. */
export { STORES };
export const STORE_COUNT = STORES.flatMap((s) => [...s.tried, ...s.untried]).length;
export const UNTRIED_COUNT = STORES.flatMap((s) => s.untried).length;

export const PROMISES = [
	{
		title: "Consent that takes effect",
		today: "Someone withdraws consent, then your team updates each tool by hand.",
		vowtro:
			"Vowtro stops the use in every connected tool, then proposes what to delete. A person approves it.",
	},
	{
		title: "Deletion that stays deleted",
		today: "Data gets deleted once, then a backup or a sync quietly brings it back.",
		vowtro:
			"Vowtro checks again after 1, 7 and 30 days and after a restore. If the data is back, you know.",
	},
	{
		title: "A map that updates itself",
		today: "A spreadsheet lists your systems. It was right on the day someone made it.",
		vowtro: "Vowtro notices new databases and data fields and suggests the change. You confirm it.",
	},
	{
		title: "A copy for whoever asks",
		today: "Someone asks what you hold about them, and a developer has to look in every system.",
		vowtro:
			"Vowtro gathers it into one file and leaves passwords out. You check it, and it opens with a code.",
	},
];

export const BASICS = [
	"Cookie banner that follows browser opt-out signals",
	"Privacy notice drafted from your map",
	"Asking for consent, by link, email or your own form",
	"Proof of what people agreed to",
	"20 languages, 12 of them Indian",
	"Access, correction and deletion requests",
	"Due dates and reminders",
	"An email to people when their request arrives and when it is done",
	"Vendor list",
	"Breach steps and deadlines",
	"Sign-in with Google or Microsoft",
	"A place inside your own CRM",
	"Messages in Slack, Teams, Jira and more",
	"A card with each customer's choices, next to the contact",
	"Read-only answers for AI assistants",
];

/** The product's plans are in app/internal/core/plan.go. */
export const PLANS = [
	{
		name: "Free",
		mark: true,
		tier: "free",
		desc: "The whole product on your own server, for one website. Your public pages say “Protected by Vowtro”. For now you build it yourself from our public code.",
		seen: "On Free, your cookie banner, consent pages, request form and privacy notice carry our name.",
	},
	{
		name: "Starter",
		mark: true,
		tier: "starter",
		desc: "Our name stays on the cookie banner and consent pages only. Up to 3 websites. We answer emails within two working days.",
		seen: "On Starter, your cookie banner and consent pages carry our name. Your request form and privacy notice do not.",
	},
	{
		name: "Growth",
		mark: true,
		tier: "growth",
		desc: "As many websites as you have, Vowtro inside your own CRM, and messages in Slack, Teams and more. Our name stays where it is on Starter. We help connect your databases and tools, and answer emails within one working day.",
		seen: "On Growth, your cookie banner and consent pages carry our name. Your request form and privacy notice do not.",
	},
	{
		name: "Enterprise",
		mark: false,
		tier: "quote",
		desc: "Everything in Growth, without our name. A yearly licence for your own servers, with setup and support agreed in writing.",
		seen: "On Enterprise, our name is gone. Your visitors only see yours.",
	},
] as const;

/** Where Vowtro can post what happens. The product has the same list, in app/internal/core/teamtools.ee.go. */
export const TEAM_TOOLS = [
	"Slack",
	"Microsoft Teams",
	"Google Chat",
	"Mattermost",
	"Discord",
	"Zoho Cliq",
	"PagerDuty",
	"Jira",
	"Linear",
	"Asana",
];

/** What a company on Starter can add. Growth and Enterprise have both already. `price` is a key of REGIONS. */
export const ADD_ONS = [
	{
		name: "Team tools",
		price: "tools",
		each: "a month",
		desc: `Your team hears about requests and incidents in ${new Intl.ListFormat("en-GB").format(TEAM_TOOLS)}. Each message has a link to Vowtro and never a person’s name.`,
	},
	{
		name: "One more website",
		price: "site",
		each: "a month each",
		desc: "Your cookie banner on a website beyond the 3 that Starter covers.",
	},
] as const;

const inZones = (places: Record<string, string>) =>
	Object.entries(places).flatMap(([area, names]) => names.split(" ").map((n) => `${area}/${n}`));

/**
 * What a month costs, by the country a company is billed in. The film shows
 * these prices too. `zones` are the starts of browser time zones that pick
 * the visitor's region for them, taken from the time zone database's table of countries. They can change it.
 */
export const REGIONS = [
	{
		key: "us",
		name: "United States and everywhere else",
		sign: "$",
		starter: 29,
		growth: 59,
		tools: 9,
		site: 6,
		zones: [],
	},
	{
		key: "in",
		name: "India",
		sign: "₹",
		starter: 2499,
		growth: 4999,
		tools: 799,
		site: 499,
		zones: ["Asia/Kolkata", "Asia/Calcutta"],
	},
	{
		key: "eu",
		name: "European Union",
		sign: "€",
		starter: 29,
		growth: 59,
		tools: 9,
		site: 6,
		zones: inZones({
			Africa: "Ceuta",
			Asia: "Famagusta Nicosia",
			Atlantic: "Azores Canary Madeira",
			Europe:
				"Amsterdam Athens Berlin Bratislava Brussels Bucharest Budapest Busingen Copenhagen Dublin Helsinki Lisbon Ljubljana Luxembourg Madrid Malta Paris Prague Riga Rome Sofia Stockholm Tallinn Vienna Vilnius Warsaw Zagreb",
		}),
	},
	{
		key: "uk",
		name: "United Kingdom",
		sign: "£",
		starter: 25,
		growth: 49,
		tools: 8,
		site: 5,
		zones: ["Europe/London", "Europe/Belfast"],
	},
	{
		key: "au",
		name: "Australia",
		sign: "A$",
		starter: 45,
		growth: 89,
		tools: 13,
		site: 9,
		zones: ["Australia/"],
	},
	{
		key: "ca",
		name: "Canada",
		sign: "C$",
		starter: 39,
		growth: 79,
		tools: 12,
		site: 8,
		zones: inZones({
			America:
				"Atikokan Blanc-Sablon Cambridge_Bay Creston Dawson Dawson_Creek Edmonton Fort_Nelson Glace_Bay Goose_Bay Halifax Inuvik Iqaluit Moncton Montreal Nipigon Pangnirtung Rainy_River Rankin_Inlet Regina Resolute St_Johns Swift_Current Thunder_Bay Toronto Vancouver Whitehorse Winnipeg Yellowknife",
		}),
	},
	{
		key: "sg",
		name: "Singapore",
		sign: "S$",
		starter: 39,
		growth: 79,
		tools: 12,
		site: 8,
		zones: ["Asia/Singapore"],
	},
	{
		key: "ae",
		name: "United Arab Emirates",
		sign: "AED ",
		starter: 109,
		growth: 219,
		tools: 33,
		site: 22,
		zones: ["Asia/Dubai"],
	},
	{
		key: "low",
		name: "Lower-income countries, such as Kenya and Nigeria",
		sign: "$",
		starter: 25,
		growth: 49,
		tools: 8,
		site: 5,
		// Low and lower-middle income in the World Bank's list for its 2027 fiscal year, India aside.
		zones: inZones({
			Africa:
				"Abidjan Accra Addis_Ababa Asmara Asmera Bamako Bangui Banjul Bissau Blantyre Brazzaville Bujumbura Cairo Casablanca Conakry Dakar Dar_es_Salaam Djibouti Douala Freetown Harare Juba Kampala Khartoum Kigali Kinshasa Lagos Lome Luanda Lubumbashi Lusaka Maputo Maseru Mbabane Mogadishu Monrovia Nairobi Ndjamena Niamey Nouakchott Ouagadougou Porto-Novo Sao_Tome Timbuktu Tunis Windhoek",
			America: "Caracas La_Paz Managua Port-au-Prince Tegucigalpa",
			Asia: "Aden Beirut Bishkek Dacca Damascus Dhaka Dili Dushanbe Gaza Hebron Kabul Karachi Kathmandu Katmandu Phnom_Penh Pyongyang Rangoon Samarkand Tashkent Thimbu Thimphu Vientiane Yangon",
			Indian: "Antananarivo Comoro",
			Pacific: "Bougainville Efate Guadalcanal Kanton Kiritimati Port_Moresby Tarawa",
		}),
	},
];

export const MODULES = [
	{
		stage: "Ready to pilot",
		title: "DPDP",
		desc: "The full flow for India's data protection law. Ask people for consent in their own language, act when they take it back, and prove both.",
	},
	{
		stage: "Ready to pilot",
		title: "GDPR",
		desc: "The same flow for Europe and the UK: one-month deadlines, the rights to object, to limit use and to take data along, records of processing, and breach steps within 72 hours.",
	},
	{
		stage: "Ready to pilot",
		title: "SOC 2 readiness",
		desc: "44 controls to have in place before an audit. Vowtro checks 13 of them every day and reminds people about the rest. It gets you ready. Only an independent auditor can issue the report.",
	},
	{
		stage: "Planned",
		title: "ISO 27001 and security checks",
		desc: "Reuse the same evidence for a second standard, and find weak settings on systems you own.",
	},
];

export const CHECKS = [
	{
		question: "Do you have a list of every system that holds personal data?",
		basis: "Needed for most duties below",
		action:
			"List your database, analytics, email, support and payment tools, and what each one holds.",
	},
	{
		question: "Do people see a clear notice when you ask for their data?",
		basis: "DPDP Act, section 5. GDPR, Article 13",
		action: "Write a plain notice covering what you collect, why, and how to complain.",
	},
	{
		question: "Is withdrawing consent as easy as giving it?",
		basis: "DPDP Act, section 6. GDPR, Article 7",
		action: "Add a withdrawal option in the same place people gave consent.",
	},
	{
		question: "Can someone ask to see, correct or erase their data?",
		basis: "DPDP Act, sections 11 and 12. GDPR, Articles 15 to 17",
		action: "Publish one form or address for requests, and name who answers them.",
	},
	{
		question: "Could you delete one person's data from every system today?",
		basis: "DPDP Act, sections 8 and 12. GDPR, Article 17",
		action: "Run a practice deletion on a test account and note each system you missed.",
	},
	{
		question: "Do you know how long you keep each type of data?",
		basis: "DPDP Act, section 8. GDPR, Article 5",
		action: "Set a retention period for each type, and note what other laws make you keep.",
	},
	{
		question: "Do you have a written plan for a data breach?",
		basis: "DPDP Rules, rule 7. GDPR, Article 33",
		action: "Write down who informs the regulator and the people affected, and by when.",
	},
	{
		question: "Do you have contracts with vendors who handle personal data for you?",
		basis: "DPDP Act, section 8. GDPR, Article 28",
		action: "List those vendors and check that each contract covers security and deletion.",
	},
];

/** The checks a security team does before anyone buys. `icon` is a drawing in components/icons/Pixel.tsx. */
export const TRUST = [
	{
		icon: "server",
		title: "On your own server",
		text: "Vowtro runs next to your systems, with its own database and key. Nothing in it is sent to us.",
	},
	{
		icon: "person",
		title: "A person approves every deletion",
		text: "An API key cannot, and neither can an AI assistant. For an hour after that, you can still cancel it.",
	},
	{
		icon: "phone",
		title: "A stolen password is not enough",
		text: "Everyone who can approve a deletion signs in with a second step, and each code works once.",
	},
	{
		icon: "chain",
		title: "Evidence that shows edits",
		text: "Each entry carries the hash of the one before. A timestamp from an outside service can prove the date, too.",
	},
	{
		icon: "lock",
		title: "Secrets stay locked",
		text: "Connections, open requests and two-step secrets are encrypted. So is each backup.",
	},
	{
		icon: "list",
		title: "What we do not have yet",
		text: "No outside security test, no SOC 2 report of our own, and no first customer yet. We list what is open.",
	},
] as const;

export const QUESTIONS = [
	{
		q: "Will Vowtro make us compliant?",
		a: "No tool can promise that. Vowtro does the daily work and keeps the evidence. Whether that is enough is a question for your lawyer or your auditor.",
	},
	{
		q: "Where does our customers' data go?",
		a: "It stays where it is. Vowtro keeps a map of your systems, the requests and the evidence. It copies someone's records only when that person asks to see them. That copy is encrypted and deleted when the request closes, and the file they get is deleted after 14 days.",
	},
	{
		q: "What if it deletes the wrong thing?",
		a: "Vowtro counts what it would delete in each system, table by table where there are tables, and shows you first. Nothing goes until a person approves it, and an approved deletion waits an hour, so you can still cancel it. If it then finds noticeably more than you approved, it changes nothing and asks again. One button pauses all deletions. You can mark a system or a field as something you must keep, with the reason. A deletion that has run cannot be undone, so keep your own backups.",
	},
	{
		q: "Do we have to let it delete?",
		a: "No, and we suggest you start without. Give Vowtro a login that can only read. It finds the data and tells your team what to delete. When they say it is done, Vowtro looks for itself, and again after 1, 7 and 30 days. You can hand over the deleting later, one system at a time.",
	},
	{
		q: "What if you stop working on it?",
		a: "Your copy runs on your server and does not need ours to keep going. It can back itself up every night, and tries each backup once. You can export the evidence and your records at any time, and the database is plain Postgres.",
	},
	{
		q: "Can we read the code?",
		a: "Yes. The code is at github.com/rivetron/vowtro. Everything that finds, deletes, checks and records is free software under the GNU AGPL. The panel for your CRM, team tools and support for more websites are under a commercial licence. There is no finished release yet, and a lawyer still has to read the licences.",
	},
	{
		q: "Can we take your name off?",
		a: "On Enterprise. On the other plans, “Protected by Vowtro” stays on the cookie banner and the consent pages, and on Free also on the request form and the privacy notice. It is one small line, and it leads to a page that says who runs Vowtro for you and under which licence.",
	},
	{
		q: "Do we need it if we are not in India?",
		a: "Vowtro follows deadlines and rights from India's DPDP Act and from the GDPR in the EU and the UK. For other countries, withdrawal, approved deletion, rechecks and evidence work the same, but you set the deadlines yourself.",
	},
	{
		q: "Which tools does it connect to?",
		a: `${STORE_COUNT} kinds of database, cache, search engine and queue, and the list under Data map says which ones we have not tried yet. Also tools with a web API, and anything you can reach with a small webhook. For the rest it gives a person a step to do and to confirm. It has few ready connections to business apps, so for those you fill in the calls.`,
	},
	{
		q: "What do our developers have to do?",
		a: "Fill in the address of each database and pick what a deletion does to each field. A tool with a web API takes its token and the calls to make. Anything else takes a small webhook that answers signed calls. The API has a description that tools such as Postman can read, and a button sends your webhook a test.",
	},
	{
		q: "What does the person who asked get to see?",
		a: "If you connect a mail server, they get an email in their own language with a reference, the date they will hear by, and a button to confirm it was them. When it is done, they get your answer, including what you have to keep and why. If they asked for their data, they get one file. It opens with a code that you tell them, because an email address alone does not prove who they are.",
	},
	{
		q: "Can our team sign in with Google or Microsoft?",
		a: "Yes, on every plan. It works with Google Workspace, Microsoft Entra ID and others that speak OpenID Connect, but not with SAML. You choose who is on the team and what each person may do. So far we have tested it with a provider of our own.",
	},
	{
		q: "Can our team use it inside our own CRM?",
		a: "Yes, with Growth or Enterprise. A small script shows Vowtro as a section of your CRM or internal tool, in your colours, font and icons. Your tool says who is signed in, and Vowtro decides what they may do. To approve a deletion, a person also enters a code from their own authenticator app.",
	},
	{
		q: "Can it tell us things in Slack or Teams?",
		a: `Yes, with Growth or Enterprise, or as an add-on to Starter. It posts to ${new Intl.ListFormat("en-GB").format(TEAM_TOOLS)} when a request needs you, a step fails, deleted data comes back or a system cannot be reached. PagerDuty gets an alert, and Jira, Linear and Asana get a new task. Messages never name a person, and approving always happens in Vowtro. We built these from each tool’s documentation and have not tried them on live accounts yet. Zapier, Make and n8n work with webhooks, which every plan has.`,
	},
	{
		q: "Can we ask an AI assistant about it?",
		a: "Yes, with Claude Code or another assistant that connects through MCP with a key. It can look up the data map and the progress of requests. It is never told who a request is about, and it cannot approve or change anything. Assistants that only sign in with OAuth cannot connect yet.",
	},
	{
		q: "Do you have a SOC 2 report?",
		a: "No. A SOC 2 report covers a service that someone else runs for you. You run Vowtro on your own server, so it is part of your systems and your audit.",
	},
	{
		q: "Can you run it for us?",
		a: "Not yet. Someone outside has to test our security first. Until then it runs on your own server, and we help you set it up. A small server with Docker and 2 GB of free memory is enough.",
	},
	{
		q: "How fast do you answer?",
		a: "By email, within two working days on Starter and one on Growth, during working hours in India. We do not promise more than that yet. Vowtro keeps running on your server while you wait.",
	},
	{
		q: "Can we try it?",
		a: "Yes. The code at github.com/rivetron/vowtro comes with a demo for your own computer. It needs Docker, and its people are made up, so nothing of yours is touched. If you would rather be shown, write to us. The paid plans are not on sale yet, and we start with pilots. The first three customers get Growth at half price for a year, with free setup. In return we ask for a talk every month, and to name you once you are happy with it.",
	},
];
