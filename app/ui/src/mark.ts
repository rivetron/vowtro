// "Protected by Vowtro" on customers' own websites. It is the author attribution of Vowtro and leads to its legal
// notices. Additional terms under section 7 of the AGPL are about it: see LICENSING.md.

/** Nothing in the page around it can restyle an element that carries this. */
const FIXED = "all: initial !important;";

/**
 * Keeps an element as Vowtro made it. A page can still leave Vowtro out as a whole, but not one part of it.
 * `back` puts the element where it belongs.
 */
export function hold(el: HTMLElement, style = "", back?: () => void) {
	const own = FIXED + style;
	el.style.cssText = own;
	// The browser writes it its own way, so that is what later looks are compared with.
	const written = el.style.cssText;
	let waiting = false;
	const look = () => {
		waiting = false;
		if (el.style.cssText !== written) el.style.cssText = own;
		if (back && !el.isConnected) back();
	};
	const watch = new MutationObserver(() => {
		// Not at once: a page that keeps changing it back would otherwise freeze for its visitors.
		if (!waiting) setTimeout(look, 200);
		waiting = true;
	});
	watch.observe(el, { attributes: true });
	return watch;
}

/** Closed, so that scripts and styles of the page do not reach inside. */
export function closed(el: HTMLElement, css: string) {
	const root = el.attachShadow({ mode: "closed" });
	// Works under a strict content security policy, where a style element would be blocked.
	const sheet = new CSSStyleSheet();
	sheet.replaceSync(css);
	root.adoptedStyleSheets = [sheet];
	return root;
}

export function markLink(server: string) {
	const a = document.createElement("a");
	a.lang = "en";
	a.dir = "ltr";
	a.href = `${server}/about`;
	a.target = "_blank";
	a.rel = "noopener";
	const name = document.createElement("strong");
	name.textContent = "Vowtro";
	a.append("Protected by ", name);
	return a;
}

/** The mark for a form on someone else's page. It brings its own colours, because it cannot know the page's. */
export function markFor(home: HTMLElement, server: string) {
	const el = document.createElement("div");
	const put = () => home.append(el);
	closed(
		el,
		`a { display: inline-block; padding: 4px 10px; border: 1px solid #8a8494; border-radius: 99px; font: 13px/1.5 system-ui, sans-serif; color: #16121c; background: #fff; text-decoration: none; }
a:hover, a:focus-visible { text-decoration: underline; text-underline-offset: 3px; }
a:focus-visible { outline: 2px solid #5b3df5; outline-offset: 2px; }
strong { font-weight: 600; }`
	).append(markLink(server));
	hold(el, "display: block !important; margin: 12px 0 0 !important;", put).observe(home, {
		childList: true,
	});
	put();
}
