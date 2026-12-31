// Shows Vowtro inside a customer's own platform (VTO-02.14):
//   <script src="https://privacy.example.com/panel.js" defer></script>
//   <vowtro-panel token-url="/vowtro-token"></vowtro-panel>
// Their server answers token-url with { token } for whoever is signed in there. The panel wears the page's colours
// and font, which their style sheet sets on vowtro-panel like on any other element.
import type { FromPanel, PanelLook, ToPanel } from "./messages.ts";

const server = new URL((document.currentScript as HTMLScriptElement).src).origin;

const sheet = new CSSStyleSheet();
sheet.replaceSync(`
	:host { display: block; height: min(52rem, 100dvh); }
	:host([hidden]) { display: none; }
	iframe { display: block; width: 100%; height: 100%; border: 0; border-radius: inherit; }
	p { margin: 0; padding: 1rem; }
	[hidden] { display: none; }
`);

const dot = document.createElement("canvas").getContext("2d", { willReadFrequently: true });

/** Any CSS colour as red, green, blue and alpha. */
function rgba(color: string) {
	if (!dot) return [0, 0, 0, 0];
	dot.clearRect(0, 0, 1, 1);
	dot.fillStyle = "#0000";
	dot.fillStyle = color;
	dot.fillRect(0, 0, 1, 1);
	return [...dot.getImageData(0, 0, 1, 1).data];
}
const hex = (color: string) =>
	`#${rgba(color)
		.slice(0, 3)
		.map((v) => v.toString(16).padStart(2, "0"))
		.join("")}`;

/** An element and everything around it, also out of shadow trees. */
function* outwards(from: Element) {
	for (let el: Element | null = from; el; ) {
		yield el;
		const root: Node = el.getRootNode();
		el = el.parentElement ?? (root instanceof ShadowRoot ? root.host : null);
	}
}

class VowtroPanel extends HTMLElement {
	static observedAttributes = ["pages"];

	/** Instead of token-url, for a page that signs its calls in its own way. */
	getToken?: () => Promise<string>;

	#frame = document.createElement("iframe");
	#problem = document.createElement("p");
	#ready = false;
	#sent = "";
	#stop = new AbortController();
	#watch = new MutationObserver(() => this.#lookSoon());

	constructor() {
		super();
		const root = this.attachShadow({ mode: "open" });
		root.adoptedStyleSheets = [sheet];
		this.#frame.title = "Vowtro";
		this.#frame.allow = "clipboard-write";
		this.#problem.hidden = true;
		this.#problem.role = "alert";
		root.append(this.#problem, this.#frame);
	}

	connectedCallback() {
		this.#stop = new AbortController();
		const { signal } = this.#stop;
		window.addEventListener("message", (e) => this.#hear(e), { signal });
		window.addEventListener("load", () => this.#lookSoon(), { signal });
		window
			.matchMedia("(prefers-color-scheme: dark)")
			.addEventListener("change", () => this.#lookSoon(), { signal });
		// A page that turns dark does so by changing something on the way up from here.
		for (const el of outwards(this)) this.#watch.observe(el, { attributes: true });
		this.#watch.observe(this, { attributes: true, childList: true });
		this.#ready = false;
		// A page that may not show the panel gets a "load" too, but never a word from inside.
		this.#frame.onload = () =>
			setTimeout(() => {
				if (this.#ready || signal.aborted) return;
				this.#fail("Vowtro does not show itself here. Is this site on its list?");
			}, 5000);
		this.#frame.src = `${server}/panel`;
	}

	disconnectedCallback() {
		this.#stop.abort();
		this.#watch.disconnect();
	}

	attributeChangedCallback() {
		this.#lookSoon();
	}

	#fail(text: string) {
		this.#problem.textContent = text;
		this.#problem.hidden = false;
		this.#frame.hidden = true;
		console.warn(`Vowtro panel: ${text}`);
	}

	#send(message: ToPanel, move: Transferable[] = []) {
		this.#frame.contentWindow?.postMessage(message, server, move);
	}

	#hear(e: MessageEvent<FromPanel>) {
		if (e.source !== this.#frame.contentWindow || e.origin !== server) return;
		if (e.data?.vowtro === "height") {
			this.style.height = `${Math.min(Math.ceil(Number(e.data.height) || 0), 3000)}px`;
			return;
		}
		if (e.data?.vowtro === "ready") {
			this.#ready = true;
			this.#sent = "";
			this.#problem.hidden = true;
			this.#frame.hidden = false;
			this.#look();
			this.#font();
		}
		this.#token().then(
			(token) => this.#send({ vowtro: "token", token }),
			(err) => this.#send({ vowtro: "failed", error: err instanceof Error ? err.message : "" })
		);
	}

	async #token() {
		if (this.getToken) return this.getToken();
		const res = await fetch(this.getAttribute("token-url") ?? "/vowtro-token", {
			method: "POST",
			headers: { Accept: "application/json" },
		});
		const { token, error } = await res.json();
		if (!res.ok || typeof token !== "string")
			throw new Error(typeof error === "string" ? error : "");
		return token;
	}

	#lookSoon() {
		requestAnimationFrame(() => this.#look());
		// Once more when a fade between two themes has ended.
		setTimeout(() => this.#look(), 600);
	}

	#look() {
		if (!this.#ready || !this.isConnected) return;
		const own = getComputedStyle(this);
		let paper = "#ffffff";
		for (const el of outwards(this)) {
			const { backgroundColor } = getComputedStyle(el);
			if ((rgba(backgroundColor)[3] ?? 0) < 230) continue;
			paper = hex(backgroundColor);
			break;
		}
		const icons: Record<string, string> = {};
		for (const svg of this.querySelectorAll<SVGElement>("svg[data-icon]"))
			icons[svg.dataset.icon as string] = new XMLSerializer().serializeToString(svg);
		const look: PanelLook = {
			ink: hex(own.color),
			paper,
			accent: own.accentColor === "auto" ? "" : hex(own.accentColor),
			radius: Number.parseFloat(own.borderTopLeftRadius) || 0,
			font: own.fontFamily,
			size: Number.parseFloat(own.fontSize) || 16,
			icons,
			pages: (this.getAttribute("pages") ?? "").split(/[\s,]+/).filter(Boolean),
		};
		const now = JSON.stringify(look);
		if (now === this.#sent) return;
		this.#sent = now;
		this.#send({ vowtro: "look", look });
	}

	/** The panel cannot load a font from the customer's site, so the page passes the file on. */
	async #font() {
		const file = this.getAttribute("font-file");
		if (!file) return;
		try {
			const res = await fetch(file);
			if (!res.ok) throw new Error(`status ${res.status}`);
			const name = getComputedStyle(this).fontFamily.split(",")[0]?.replace(/["']/g, "").trim();
			const data = await res.arrayBuffer();
			if (name) this.#send({ vowtro: "font", name, data }, [data]);
		} catch (err) {
			console.warn("Vowtro panel: the font file could not be loaded", err);
		}
	}
}

if (!customElements.get("vowtro-panel")) customElements.define("vowtro-panel", VowtroPanel);
