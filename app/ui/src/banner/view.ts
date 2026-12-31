// The cookie banner itself, without a framework: it runs on customers' websites, so it has to be small and
// must not touch their page. The app uses the same code for its preview.
import { direction, languageName, type Spoken } from "../consent/questions.ts";
import { closed, hold, markLink } from "../mark.ts";
import { type Theme, themeVars } from "../theme.ts";

export type Category = { key: string; name: string; description: string; cookies: string[] };
export type Position =
	| "top-left"
	| "top"
	| "top-right"
	| "left"
	| "center"
	| "right"
	| "bottom-left"
	| "bottom"
	| "corner"; // bottom right
export type BannerConfig = Spoken & {
	title: string;
	text: string;
	position: Position;
	/** Where the "Cookie settings" button stays after an answer. */
	button_side: "left" | "right";
	categories: Category[];
	ask_again_days: number;
	version: number;
	theme: Theme;
	notice_url: string;
	mark: boolean;
};
export type Action = "accept" | "reject" | "choose" | "signal";

const CSS = `
:host { all: initial; }
* { box-sizing: border-box; margin: 0; font-family: inherit; }
.box, .again {
	position: fixed; z-index: 2147483000; font: 16px/1.5 var(--vt-font); color: var(--vt-ink);
	background: var(--vt-card); border: 1px solid color-mix(in oklab, var(--vt-ink) 18%, var(--vt-paper));
	box-shadow: 0 12px 40px -12px rgb(0 0 0 / .35);
}
.box { display: grid; grid-template-rows: auto minmax(0, 1fr) auto; gap: 14px; max-height: calc(100% - 32px); padding: 20px; border-radius: var(--vt-radius); outline: none; }
.corner, .bottom-left, .top-right, .top-left { width: min(400px, calc(100% - 32px)); }
.corner { right: 16px; bottom: 16px; }
.bottom-left { left: 16px; bottom: 16px; }
.top-right { right: 16px; top: 16px; }
.top-left { left: 16px; top: 16px; }
.bottom { inset: auto 16px 16px; }
.top { inset: 16px 16px auto; }
.center { inset: 0; margin: auto; width: min(480px, calc(100% - 32px)); height: fit-content; }
.left, .right { top: 16px; bottom: 16px; width: 380px; }
.left { left: 16px; }
.right { right: 16px; }
/* A bar on a wide page puts the buttons beside the text, so it stays low. */
.wide .top, .wide .bottom { grid-template: "title foot" auto "body foot" minmax(0, 1fr) / minmax(0, 1fr) 340px; column-gap: 32px; }
.wide .top .head, .wide .bottom .head { grid-area: title; }
.wide .top .body, .wide .bottom .body { grid-area: body; }
.wide .top .foot, .wide .bottom .foot { grid-area: foot; align-content: center; }
.wide p { max-width: 80ch; }
.shade { position: fixed; inset: 0; z-index: 2147482999; background: rgb(0 0 0 / .45); }
.head { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 8px 12px; }
h2 { font: 800 20px/1.3 var(--vt-display); }
h2:lang(en, de, es, fr, it, nl, pt) { letter-spacing: -.02em; }
select { max-width: 100%; min-height: 36px; padding: 4px 8px; border: 1px solid color-mix(in oklab, var(--vt-ink) 45%, var(--vt-card)); border-radius: min(var(--vt-radius), 10px); font-size: 14px; color: var(--vt-ink); background: var(--vt-card); cursor: pointer; }
p { color: var(--vt-quiet); }
a { color: var(--vt-link); text-underline-offset: 3px; }
.body, .foot { display: grid; gap: 10px; align-content: start; }
.body { --thumb: color-mix(in oklab, var(--vt-ink) 42%, var(--vt-paper)); overflow-y: auto; overscroll-behavior: contain; scrollbar-gutter: stable; scrollbar-width: thin; scrollbar-color: var(--thumb) transparent; margin-inline: -4px -16px; padding-block-end: 4px; padding-inline: 4px calc(16px - var(--bar, 0px)); }
@supports selector(::-webkit-scrollbar) {
	@media (hover: hover) and (pointer: fine) and (forced-colors: none) {
		.body { scrollbar-width: auto; scrollbar-color: auto; }
		.body::-webkit-scrollbar { width: 12px; }
		.body::-webkit-scrollbar-track { background: transparent; }
		.body::-webkit-scrollbar-thumb { min-height: 40px; border: 3px solid transparent; border-radius: 99px; background: var(--thumb) content-box; }
		.body::-webkit-scrollbar-thumb:hover { background-color: var(--vt-quiet); }
	}
}
.row { display: flex; flex-wrap: wrap; gap: 8px; }
.row button { flex: 1 1 130px; }
button { min-height: 44px; padding: 8px 16px; border: 1px solid var(--vt-accent); border-radius: min(var(--vt-radius), 12px); font: 600 16px/1.2 var(--vt-font); cursor: pointer; background: var(--vt-accent); color: var(--vt-on-accent); }
button.plain { background: none; color: var(--vt-ink); border-color: color-mix(in oklab, var(--vt-ink) 45%, var(--vt-card)); }
button:hover { filter: brightness(1.06); }
button.plain:hover { background: color-mix(in oklab, var(--vt-ink) 6%, transparent); }
:focus-visible { outline: 2px solid var(--vt-link); outline-offset: 2px; }
label { display: grid; grid-template-columns: 22px 1fr; gap: 2px 12px; padding: 12px; border: 1px solid color-mix(in oklab, var(--vt-ink) 16%, var(--vt-paper)); border-radius: min(var(--vt-radius), 12px); cursor: pointer; }
label span { grid-column: 2; color: var(--vt-quiet); font-size: 14px; }
label code { font: 13px/1.5 ui-monospace, monospace; overflow-wrap: anywhere; }
input { width: 20px; height: 20px; margin: 2px 0 0; accent-color: var(--vt-link); }
@media (forced-colors: none) {
	input { appearance: none; display: grid; place-content: center; border: 1.5px solid color-mix(in oklab, var(--vt-ink) 55%, var(--vt-card)); border-radius: 6px; background: var(--vt-card); cursor: inherit; }
	input::before { content: ""; width: 14px; height: 14px; background: var(--vt-card); clip-path: polygon(9.1% 45.5%, 27.3% 45.5%, 27.3% 54.5%, 36.4% 54.5%, 36.4% 63.6%, 45.5% 63.6%, 45.5% 54.5%, 54.5% 54.5%, 54.5% 45.5%, 63.6% 45.5%, 63.6% 36.4%, 72.7% 36.4%, 72.7% 27.3%, 90.9% 27.3%, 90.9% 45.5%, 81.8% 45.5%, 81.8% 54.5%, 72.7% 54.5%, 72.7% 63.6%, 63.6% 63.6%, 63.6% 72.7%, 54.5% 72.7%, 54.5% 81.8%, 36.4% 81.8%, 36.4% 72.7%, 27.3% 72.7%, 27.3% 63.6%, 18.2% 63.6%, 18.2% 54.5%, 9.1% 54.5%); scale: 0; transition: scale .18s cubic-bezier(.22, 1, .36, 1); }
	input:checked { border-color: var(--vt-link); background: var(--vt-link); }
	input:checked::before { scale: 1; }
	input:disabled { opacity: .55; }
}
.again { bottom: 16px; min-height: 40px; padding: 6px 14px; font-size: 14px; border-radius: 99px; color: var(--vt-ink); background: var(--vt-card); }
.again.on-left { left: 16px; }
.again.on-right { right: 16px; }
.signal { border-inline-start: 3px solid var(--vt-link); padding-inline-start: 10px; }
.mark { font-size: 13px; }
.mark a { color: inherit; text-decoration: none; }
.mark a:hover { text-decoration: underline; }
.mark strong { color: var(--vt-ink); font-weight: 600; }
@media (prefers-reduced-motion: no-preference) {
	.box { animation: in .35s cubic-bezier(.2, 0, 0, 1); }
	.top, .top-left, .top-right { --from: 0 -14px; }
	.left { --from: -14px 0; }
	.right { --from: 14px 0; }
	@keyframes in { from { opacity: 0; translate: var(--from, 0 14px); } }
}`;

type Props = Record<string, string | number | boolean | (() => void)>;
function el<K extends keyof HTMLElementTagNameMap>(
	tag: K,
	props: Props = {},
	children: (Node | string)[] = []
) {
	const e: HTMLElementTagNameMap[K] = Object.assign(document.createElement(tag), props);
	e.append(...children);
	return e;
}

/** The preview draws several banners into one element, and a closed root can only be asked for once. */
const roots = new WeakMap<HTMLElement, ShadowRoot>();

type Options = {
	/** Where Vowtro runs. The app leaves it out. */
	server?: string;
	/** How wide the stand-in page is that the app shows its preview on. */
	preview?: number;
	/** What the visitor allows now, so that opening the choices again shows it. */
	current?: () => string[];
	/** The browser asks not to sell or share data. Marketing then needs a yes of its own. */
	signal?: boolean;
	onChoice: (action: Action, allowed: string[], language: string) => void;
	/** Fetches the same banner in another language. */
	onLanguage: (code: string) => Promise<BannerConfig | null>;
};

export function mountBanner(
	host: HTMLElement,
	first: BannerConfig,
	{ server = "", preview, current = () => [], signal = false, onChoice, onLanguage }: Options
) {
	let config = first;
	const root = roots.get(host) ?? closed(host, CSS);
	if (!roots.has(host)) hold(host);
	roots.set(host, root);
	const wrap = el("div");
	const width = () => preview ?? innerWidth;
	const fit = () => wrap.classList.toggle("wide", width() >= 900);
	fit();
	if (!preview) addEventListener("resize", fit);
	for (const [k, v] of Object.entries(themeVars(config.theme))) wrap.style.setProperty(k, v);
	root.replaceChildren(wrap);
	const say = (key: string) => config.words[key] ?? "";
	const speak = () => {
		wrap.lang = config.language;
		wrap.dir = direction(config.language);
	};
	speak();

	const keys = config.categories.map((c) => c.key);
	const marketing = keys.includes("marketing");
	const all = signal ? keys.filter((k) => k !== "marketing") : keys;
	let last: Element | null = null;
	let asked = false;

	const close = (action: Action, allowed: string[]) => {
		showAgain();
		// Back to where the visitor was, which can be the button that was just drawn again.
		if (asked)
			(last === host ? root.querySelector("button") : (last as HTMLElement | null))?.focus();
		asked = false;
		onChoice(action, ["necessary", ...allowed.filter((k) => k !== "necessary")], config.language);
	};
	const button = (text: string, onclick: () => void, className = "") =>
		el("button", { type: "button", textContent: text, onclick, className });

	/** Taking permission back has to be as easy as giving it, so this stays on every page. */
	function showAgain() {
		const again = button(say("cookies_again"), open, `again on-${config.button_side}`);
		wrap.replaceChildren(again);
	}

	function ask(byVisitor = false) {
		// A side panel would leave a phone nothing of the page, so there it is a box at the bottom.
		const side = config.position === "left" || config.position === "right";
		const position = side && width() < 640 ? "bottom" : config.position;
		// A panel has room for the choices, so it shows them at once.
		draw(byVisitor || position === "left" || position === "right", byVisitor);
		function draw(details: boolean, focus: boolean, allowed = current()) {
			const boxes = new Map<string, HTMLInputElement>();
			const body = el("div", { className: "body", id: "text" }, [el("p", {}, [config.text])]);
			if (/^https?:/.test(config.notice_url))
				body.append(
					el("p", {}, [
						el("a", {
							href: config.notice_url,
							target: "_blank",
							rel: "noopener",
							textContent: say("notice"),
						}),
					])
				);
			if (signal && marketing)
				body.append(el("p", { className: "signal" }, [say("cookies_signal")]));
			if (details)
				for (const c of config.categories) {
					const fixed = c.key === "necessary";
					const input = el("input", {
						type: "checkbox",
						checked: fixed || allowed.includes(c.key),
						disabled: fixed,
					});
					boxes.set(c.key, input);
					const text = el("span", {}, [
						fixed ? `${c.description} ${say("cookies_always")}` : c.description,
					]);
					if (c.cookies.length)
						text.append(" ", el("code", { dir: "ltr", textContent: c.cookies.join(", ") }));
					body.append(el("label", {}, [input, el("strong", { textContent: c.name }), text]));
				}
			const foot = el("div", { className: "foot" }, [
				el("div", { className: "row" }, [
					// Same size and same look. Neither answer is easier than the other.
					button(say("cookies_reject"), () => close("reject", [])),
					button(say("cookies_accept"), () => close("accept", all)),
				]),
				el("div", { className: "row" }, [
					details
						? button(
								say("cookies_save"),
								() =>
									close(
										"choose",
										keys.filter((k) => boxes.get(k)?.checked)
									),
								"plain"
							)
						: button(say("cookies_choose"), () => draw(true, true), "plain"),
				]),
			]);
			// Shown unless the server says that the plan goes without.
			if (config.mark !== false) foot.append(el("p", { className: "mark" }, [markLink(server)]));
			const head = el("div", { className: "head" }, [
				el("h2", { id: "title", textContent: config.title }),
			]);
			if (config.languages.length > 1) {
				const pick = el(
					"select",
					{ ariaLabel: say("language") },
					config.languages.map((c) =>
						el("option", {
							value: c,
							lang: c,
							selected: c === config.language,
							textContent: languageName(c),
						})
					)
				);
				pick.onchange = async () => {
					const next = await onLanguage(pick.value).catch(() => null);
					// It stays in the old language if the server cannot be reached.
					if (next) config = next;
					speak();
					draw(details, false, details ? keys.filter((k) => boxes.get(k)?.checked) : allowed);
					root.querySelector("select")?.focus();
				};
				head.append(pick);
			}
			const box = el("section", { className: `box ${position}`, tabIndex: -1 }, [head, body, foot]);
			box.setAttribute("role", "dialog");
			box.setAttribute("aria-labelledby", "title");
			box.setAttribute("aria-describedby", "text");
			const shade = position === "center" ? [el("div", { className: "shade" })] : [];
			wrap.replaceChildren(...shade, box);
			// The scrollbar sits in the box's padding, so the text keeps the same margin on both sides.
			body.style.setProperty("--bar", `${body.offsetWidth - body.clientWidth}px`);
			// A first visit leaves the keyboard where it is, except when the page is covered.
			if (focus || (position === "center" && !preview)) box.focus();
		}
	}
	/** Opened by the visitor, who wants to see the choices rather than the question. */
	function open() {
		last = document.activeElement;
		asked = true;
		ask(true);
	}
	return { ask, open, showAgain };
}
