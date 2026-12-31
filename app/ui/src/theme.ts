import type { PanelLook } from "./panel/messages.ts";

export type Theme = {
	name: string;
	logo: string;
	accent: string;
	ink: string;
	paper: string;
	radius: number;
	font: "brand" | "system" | "serif";
	privacy_url: string;
	contact: string;
	form_intro: string;
};

type RGB = [number, number, number];

const parse = (hex: string): RGB =>
	[1, 3, 5].map((i) => Number.parseInt(hex.slice(i, i + 2), 16)) as RGB;
const format = (c: RGB) => `#${c.map((v) => Math.round(v).toString(16).padStart(2, "0")).join("")}`;
const mix = (a: RGB, b: RGB, t: number): RGB =>
	a.map((v, i) => v + ((b[i] as number) - v) * t) as RGB;

function luminance(c: RGB) {
	const [r, g, b] = c.map((v) => {
		const s = v / 255;
		return s <= 0.03928 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4;
	}) as RGB;
	return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}

export function contrast(a: string, b: string) {
	const [x, y] = [luminance(parse(a)), luminance(parse(b))];
	return (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05);
}

/** Moves a colour towards the text colour until it is readable on every given background. */
function readable(color: string, ink: string, on: string[]) {
	for (let t = 0; t < 1; t += 0.05) {
		const c = format(mix(parse(color), parse(ink), t));
		if (on.every((b) => contrast(c, b) >= 4.6)) return c;
	}
	return ink;
}

const FONTS: Record<Theme["font"], [string, string]> = {
	brand: ['"DM Sans Variable", system-ui, sans-serif', '"Manrope Variable", system-ui, sans-serif'],
	system: ["system-ui, sans-serif", "system-ui, sans-serif"],
	serif: ["system-ui, sans-serif", 'Charter, "Iowan Old Style", Georgia, serif'],
};

const WHITE: RGB = [255, 255, 255];
const isLight = (paper: string) => luminance(parse(paper)) > 0.4;
/** Mixes white into a colour until it stands out from a dark background. */
function lift(color: string, paper: string, ratio: number) {
	for (let t = 0; t < 1; t += 0.05) {
		const c = format(mix(parse(color), WHITE, t));
		if (contrast(c, paper) >= ratio) return c;
	}
	return "#ffffff";
}

/** Turns a company's few choices into the full palette, keeping text readable whatever they pick. */
export function themeVars(t: Theme): Record<string, string> {
	const light = isLight(t.paper);
	const card = format(mix(parse(t.paper), WHITE, light ? 0.6 : 0.07));
	const tint = format(mix(parse(card), parse(t.accent), 0.14));
	const surfaces = [t.paper, card, tint];
	// The chosen text colour might not suit the background, so fall back to near-black or white.
	const ink = contrast(t.ink, t.paper) >= 7 ? t.ink : light ? "#16121c" : "#ffffff";
	const [font, display] = FONTS[t.font];
	return {
		"--vt-ink": ink,
		"--vt-paper": t.paper,
		"--vt-card": card,
		"--vt-shade": light ? ink : "#000000",
		"--vt-accent": t.accent,
		"--vt-on-accent":
			contrast(t.accent, "#ffffff") >= 4.5
				? "#ffffff"
				: contrast(t.accent, "#16121c") >= 4.5
					? "#16121c"
					: "#000000",
		"--vt-link": readable(t.accent, ink, surfaces),
		"--vt-quiet": readable(format(mix(parse(ink), parse(t.paper), 0.42)), ink, surfaces),
		"--vt-bad": readable(light ? "#b3261e" : "#ff8a80", ink, surfaces),
		"--vt-warn": readable(light ? "#8a5300" : "#ffc266", ink, surfaces),
		"--vt-good": readable(light ? "#1b6b45" : "#7fd6a8", ink, surfaces),
		"--vt-radius": `${t.radius}px`,
		"--vt-button": `min(${t.radius}px, 0.75rem)`,
		"--vt-font": font,
		"--vt-display": display,
	};
}

/** How much width is kept free for a scrollbar: 0 where it floats over the content. */
export function measureScrollbar() {
	const box = document.createElement("div");
	box.style.cssText =
		"position:absolute;visibility:hidden;width:99px;height:99px;overflow:scroll;scrollbar-gutter:stable";
	document.body.append(box);
	document.documentElement.style.setProperty("--bar", `${box.offsetWidth - box.clientWidth}px`);
	box.remove();
}

type Colors = Pick<Theme, "accent" | "ink" | "paper">;

/** Builds a background and a text colour that go with one brand colour. */
export function colorsFrom(brand: string, dark: boolean): Colors {
	const from = (base: string, t: number) => format(mix(parse(base), parse(brand), t));
	if (!dark) return { accent: brand, ink: from("#0d0c10", 0.16), paper: from("#ffffff", 0.06) };
	const paper = from("#0d0c10", 0.08);
	return { accent: lift(brand, paper, 3), ink: from("#ffffff", 0.06), paper };
}

type Preset = Colors & Pick<Theme, "radius" | "font">;
export const PRESETS: Record<string, Preset> = {
	Vowtro: { accent: "#6f32d2", ink: "#1f1230", paper: "#f2eee7", radius: 14, font: "brand" },
	Night: { accent: "#a884f3", ink: "#f2eee7", paper: "#120d1c", radius: 14, font: "brand" },
	Clear: { accent: "#1f5eff", ink: "#0f172a", paper: "#ffffff", radius: 10, font: "system" },
	Forest: { accent: "#1f6b4a", ink: "#10241b", paper: "#f1f4ec", radius: 18, font: "brand" },
	Clay: { accent: "#b0432a", ink: "#2a1712", paper: "#f8efe6", radius: 22, font: "serif" },
	Harbour: { accent: "#5ad1c0", ink: "#eaf2f3", paper: "#101719", radius: 6, font: "system" },
};

/** Stands in until the saved theme has loaded. */
export const DEFAULT: Theme = {
	...(PRESETS.Vowtro as Preset),
	name: "Vowtro",
	logo: "",
	privacy_url: "",
	contact: "",
	form_intro: "",
};

/** What each person picks for the staff pages. */
export type Look = "light" | "dark" | "device";
const LOOK = "vowtro-look";
export const savedLook = (): Look => {
	const look = localStorage.getItem(LOOK);
	return look === "light" || look === "dark" ? look : "device";
};
export const saveLook = (look: Look) => localStorage.setItem(LOOK, look);

/** The staff pages keep Vowtro's own paper and type. Only the logo, name and accent are the company's. */
export function staffTheme(t: Theme, dark: boolean): Theme {
	const { ink, paper, radius, font } = (dark ? PRESETS.Night : PRESETS.Vowtro) as Preset;
	return { ...t, ink, paper, radius, font, accent: dark ? lift(t.accent, paper, 5.5) : t.accent };
}

export function applyTheme(t: Theme, staff: boolean) {
	const root = document.documentElement;
	for (const [k, v] of Object.entries(themeVars(t))) root.style.setProperty(k, v);
	if (staff) root.style.setProperty("--vt-button", "99px");
	root.style.colorScheme = isLight(t.paper) ? "light" : "dark";
	root.classList.toggle("staff", staff);
}

const HEX = /^#[0-9a-f]{6}$/;
const within = (v: number, low: number, high: number) => Math.min(high, Math.max(low, v || low));

/** Vowtro inside a customer's own platform wears that platform's look, not Vowtro's. */
export function applyPanelLook(look: PanelLook, accent: string) {
	const root = document.documentElement;
	const color = (c: string, or: string) => (HEX.test(c) ? c : or);
	const paper = color(look.paper, "#ffffff");
	const ink = color(look.ink, "#16121c");
	const radius = within(look.radius, 0, 24);
	const t = { ...DEFAULT, paper, ink, accent: color(accent, DEFAULT.accent), radius };
	applyTheme(t, false);
	root.style.setProperty("--vt-font", look.font);
	root.style.setProperty("--vt-display", look.font);
	root.style.fontSize = `${within(look.size, 13, 18)}px`;
	root.classList.add("panel");
}
