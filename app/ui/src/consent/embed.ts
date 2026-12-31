// Vowtro's consent questions for a form on a customer's own website (VTO-02.1):
//   <script src="https://privacy.example.com/consent.js" defer></script>
//   <form …> … <div data-vowtro-consent></div> <button>Sign up</button></form>
// The answers travel in a hidden field called vowtro_consent. The website's server adds who the person is and
// sends it to POST /api/v1/consents with its API key.
import { markFor } from "../mark.ts";
import { direction, languageName, type Questions } from "./questions.ts";

const server = new URL((document.currentScript as HTMLScriptElement).src).origin;

type Child = Node | string;
type Made =
	| "a"
	| "br"
	| "fieldset"
	| "input"
	| "label"
	| "legend"
	| "option"
	| "p"
	| "select"
	| "span"
	| "strong";
function make<K extends Made>(tag: K, props: object, ...children: Child[]) {
	const el = document.createElement(tag);
	Object.assign(el, props);
	el.append(...children);
	return el;
}

function box(name: Child, text = "") {
	const input = make("input", { type: "checkbox" });
	const label = make("label", {}, input, make("span", {}, name, text && make("br", {}), text));
	Object.assign(label.style, {
		display: "flex",
		gap: "0.6em",
		alignItems: "start",
		margin: "0.8em 0",
	});
	Object.assign(input.style, {
		flex: "none",
		width: "1.2em",
		height: "1.2em",
		margin: "0.1em 0 0",
	});
	return { input, label };
}

function render(host: HTMLElement, q: Questions) {
	const uses = q.uses.map((u) => ({
		key: u.key,
		...box(make("strong", {}, u.name), u.description),
	}));
	const adult = box(q.words.adult ?? "");
	const answer = make("input", { type: "hidden", name: "vowtro_consent" });
	const update = () => {
		const yes = uses.filter((u) => u.input.checked).map((u) => u.key);
		const no = uses.filter((u) => !u.input.checked).map((u) => u.key);
		adult.label.style.display = yes.length ? "flex" : "none";
		// Holds the form back until the person says that they are old enough, or takes the ticks away.
		adult.input.setCustomValidity(
			yes.length && !adult.input.checked ? (q.words.adult_needed ?? "") : ""
		);
		answer.value = JSON.stringify({ wording: q.wording, purposes: yes, declined: no });
	};
	const last = make("p", {}, `${q.words.free} `);
	if (q.notice_url)
		last.append(
			make(
				"a",
				{ href: q.notice_url, target: "_blank", rel: "noopener" },
				q.words.notice ?? q.notice_url
			)
		);
	const group = make(
		"fieldset",
		{ lang: q.language, dir: direction(q.language) },
		make("legend", {}, make("strong", {}, q.words.page_title ?? "")),
		make("p", {}, q.words.page_intro ?? ""),
		...uses.map((u) => u.label),
		adult.label,
		last,
		answer
	);
	if (q.languages.length > 1) {
		const pick = make(
			"select",
			{ ariaLabel: q.words.language },
			...q.languages.map((c) => make("option", { value: c, lang: c }, languageName(c)))
		);
		pick.value = q.language;
		pick.addEventListener("change", (e) => {
			// The customer's own form has no use for this answer.
			e.stopPropagation();
			// Another language is another text to agree to, so the ticks start over.
			load(host, pick.value).then(() => host.querySelector("select")?.focus(), unreachable);
		});
		group.prepend(pick);
	}
	Object.assign(group.style, { border: "0", padding: "0", margin: "0", minWidth: "0" });
	// Shown unless the server says that the plan goes without.
	if (q.mark !== false) markFor(group, server);
	group.addEventListener("change", update);
	update();
	host.replaceChildren(group);
}

async function load(host: HTMLElement, lang: string) {
	const res = await fetch(`${server}/api/v1/public/consent?lang=${encodeURIComponent(lang)}`);
	if (res.ok) return render(host, await res.json());
	const { error } = await res.json().catch(() => ({ error: `status ${res.status}` }));
	console.warn(`Vowtro consent form: ${error}`);
}
const unreachable = () => console.warn("Vowtro consent form: the server could not be reached");

const run = () => {
	for (const host of document.querySelectorAll<HTMLElement>("[data-vowtro-consent]"))
		load(host, host.dataset.lang ?? document.documentElement.lang).catch(unreachable);
};
if (document.readyState === "loading") document.addEventListener("DOMContentLoaded", run);
else run();
