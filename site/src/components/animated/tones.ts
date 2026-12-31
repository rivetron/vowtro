// The pixel edges between sections: their colours.

type Rgb = [number, number, number];

export const clamp = (value: number, low = 0, high = 1) => Math.min(high, Math.max(low, value));
export const mix = (a: Rgb, b: Rgb, t: number) => a.map((v, i) => v + (b[i] - v) * t) as Rgb;

// Tokens are written as "262 62% 52%". Converted by hand rather than read back from a canvas:
// Firefox's fingerprinting protection returns altered pixels there.
function hslToRgb(token: string): Rgb {
	const [hue, saturation, lightness] = token.trim().split(/\s+/).map(Number.parseFloat);
	const l = lightness / 100;
	const chroma = (saturation / 100) * Math.min(l, 1 - l);
	const channel = (offset: number) => {
		const k = (offset + hue / 30) % 12;
		return Math.round(255 * (l - chroma * Math.max(-1, Math.min(k - 3, 9 - k, 1))));
	};
	return [channel(0), channel(8), channel(4)];
}

/** The theme's paper and its ink */
export function readGrounds(el: HTMLElement): [Rgb, Rgb] {
	const styles = getComputedStyle(el);
	const read = (token: string) => hslToRgb(styles.getPropertyValue(token));
	return [read("--background"), read("--foreground")];
}
