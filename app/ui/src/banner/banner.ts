// Vowtro's cookie banner (VTO-02.9). Put it first in <head>, without async or defer:
//   <script src="https://privacy.example.com/banner.js"></script>
// It speaks the language of the page (<html lang>) if it can. data-lang on the script overrides that.
// Then mark what has to wait for permission:
//   <script type="text/plain" data-vowtro="analytics" src="https://…"></script>
//   <iframe data-vowtro="marketing" data-src="https://…"></iframe>
import { type Action, type BannerConfig, mountBanner } from "./view.ts";

type Saved = {
	visitor: string;
	allowed: string[];
	version: number;
	at: number;
	/** Only if the visitor picked one. */
	language?: string;
	/** The browser already asked not to share data when the visitor chose. */
	signal?: boolean;
};
type Api = {
	/** Opens the choices again, such as from a link in the footer. */
	open: () => void;
	allowed: (category: string) => boolean;
};
type Site = Window & { dataLayer?: unknown[]; Vowtro?: Api };

const KEY = "vowtro-consent";
const site = window as Site;
const script = document.currentScript as HTMLScriptElement;
const server = new URL(script.src).origin;

// What each category means to Google Consent Mode.
const GOOGLE: Record<string, string[]> = {
	analytics: ["analytics_storage"],
	marketing: ["ad_storage", "ad_user_data", "ad_personalization"],
	preferences: ["functionality_storage", "personalization_storage"],
};

function read(): Saved | null {
	try {
		const s = JSON.parse(localStorage.getItem(KEY) ?? "null");
		return Array.isArray(s?.allowed) && typeof s.visitor === "string" ? s : null;
	} catch {
		// Storage is blocked or broken, so nothing was allowed.
		return null;
	}
}

// Global Privacy Control: a browser setting that asks every website not to sell or share data. Some laws in the US
// make it binding. https://w3c.github.io/gpc/
const signal = (navigator as { globalPrivacyControl?: boolean }).globalPrivacyControl === true;

let saved = read();
// A yes to marketing from before the signal no longer counts. One given in spite of it does.
const overruled = signal && !!saved?.allowed.includes("marketing") && !saved.signal;
if (saved && overruled) saved.allowed = saved.allowed.filter((k) => k !== "marketing");
let picked = saved?.language;
const may = (category: string) => category === "necessary" || !!saved?.allowed.includes(category);

function google(command: "default" | "update") {
	site.dataLayer ??= [];
	const state = Object.fromEntries(
		Object.entries(GOOGLE).flatMap(([category, names]) =>
			names.map((n) => [n, may(category) ? "granted" : "denied"])
		)
	);
	// Google's tag only understands the arguments object itself, not an array.
	(function (..._: unknown[]) {
		// biome-ignore lint/complexity/noArguments: see above
		site.dataLayer?.push(arguments);
	})("consent", command, state);
}

/** Starts what was waiting, now that its category is allowed. */
function release() {
	for (const old of document.querySelectorAll<HTMLElement>("[data-vowtro]")) {
		if (!may(old.dataset.vowtro ?? "")) continue;
		if (old instanceof HTMLScriptElement) {
			const next = document.createElement("script");
			for (const a of old.attributes)
				if (a.name !== "type" && a.name !== "data-vowtro") next.setAttribute(a.name, a.value);
			if (old.dataset.type) next.type = old.dataset.type;
			// A script made here is async unless told otherwise, and order can matter.
			next.async = old.hasAttribute("async");
			next.text = old.text;
			old.replaceWith(next);
		} else if (old.dataset.src) {
			old.setAttribute("src", old.dataset.src);
			old.removeAttribute("data-src");
		}
	}
}

/** Removes the cookies of categories that are no longer allowed. Only cookies this site can see. */
function clear(config: BannerConfig) {
	const names = document.cookie.split(";").map((c) => (c.split("=")[0] ?? "").trim());
	const parts = location.hostname.split(".");
	const domains = ["", ...parts.map((_, i) => `; domain=${parts.slice(i).join(".")}`)];
	for (const c of config.categories) {
		if (may(c.key)) continue;
		for (const name of names) {
			const hit = c.cookies.some((p) =>
				p.endsWith("*") ? name.startsWith(p.slice(0, -1)) : name === p
			);
			// biome-ignore lint/suspicious/noDocumentCookie: the Cookie Store API needs https and is missing in some browsers
			if (hit) for (const d of domains) document.cookie = `${name}=; max-age=0; path=/${d}`;
		}
	}
}

/** crypto.randomUUID would be shorter, but it does not exist on pages without https. */
function newID() {
	const hex = [...crypto.getRandomValues(new Uint8Array(16))].map((b) =>
		b.toString(16).padStart(2, "0")
	);
	return hex.join("").replace(/^(.{8})(.{4})(.{4})(.{4})/, "$1-$2-$3-$4-");
}

function keep(next: Saved) {
	saved = next;
	try {
		localStorage.setItem(KEY, JSON.stringify(saved));
	} catch {
		// Without storage the choice holds for this page, and the visitor is asked again on the next.
	}
	google("update");
	window.dispatchEvent(new CustomEvent("vowtro:consent", { detail: { allowed: next.allowed } }));
}

/** Sends the choice as proof. */
const tell = ({ visitor, allowed, version }: Saved, action: Action, language: string) =>
	fetch(`${server}/api/v1/public/banner/choices`, {
		method: "POST",
		body: JSON.stringify({ visitor, action, allowed, version, language, signal }),
		keepalive: true,
	}).catch(() => {});

function choose(config: BannerConfig, action: Action, allowed: string[], language: string) {
	const before = saved?.allowed ?? [];
	const next: Saved = {
		visitor: saved?.visitor ?? newID(),
		allowed,
		version: config.version,
		at: Date.now(),
		language: picked,
		signal,
	};
	keep(next);
	const sent = tell(next, action, language);
	if (before.some((k) => !allowed.includes(k))) {
		// A script that already runs cannot be stopped, so the page starts again without it.
		clear(config);
		sent.finally(() => location.reload());
	} else release();
}

async function load(language: string): Promise<BannerConfig | null> {
	const res = await fetch(`${server}/api/v1/public/banner?lang=${encodeURIComponent(language)}`);
	if (res.ok) return res.json();
	const { error } = await res.json().catch(() => ({ error: `status ${res.status}` }));
	console.warn(`Vowtro cookie banner: ${error}`);
	return null;
}

async function start() {
	const config = await load(picked ?? script.dataset.lang ?? document.documentElement.lang);
	if (!config) return;
	const host = document.createElement("div");
	document.body.append(host);
	const banner = mountBanner(host, config, {
		server,
		onChoice: (action, allowed, language) => choose(config, action, allowed, language),
		onLanguage: async (language) => {
			const next = await load(language);
			if (next) picked = language;
			return next;
		},
		current: () => saved?.allowed ?? [],
		signal,
	});
	site.Vowtro = { open: banner.open, allowed: may };
	if (saved && overruled) {
		// The rest of the old choice stays as it was, with its own date.
		clear(config);
		keep({ ...saved, signal });
		tell(saved, "signal", config.language);
	}
	const old = saved && Date.now() - saved.at > config.ask_again_days * 86_400_000;
	if (!saved || old || saved.version < config.version) banner.ask();
	else banner.showAgain();
}

google("default");
site.Vowtro = { open: () => {}, allowed: may };
const ready = () => {
	release();
	start().catch(() => console.warn("Vowtro cookie banner: the server could not be reached"));
};
if (document.readyState === "loading") document.addEventListener("DOMContentLoaded", ready);
else ready();
