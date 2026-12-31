// The parts the magnifier is built from. World units, z up: +x runs right and down, +y left and down.
// The geometry comes from Anatomy (MIT, (c) 2026 Ryan, public/licences/anatomy.txt).
import * as k from "../../../../docs/explainer/src/iso-kit.mjs";

export type Point3 = [number, number, number];
type Rgb = [number, number, number];
type Material = "paper" | "ink" | "violet" | "steel";
export type Tone = "hi" | "mid" | "lo" | "faint" | "dim" | "white" | "accent";
type Plan = { x: number; y: number; w: number; d: number; r: number };

export const CAMERA = { origin: [0, 0] as [number, number], scale: 2 / Math.sqrt(1.6) };
const SIDE = Math.SQRT1_2;
/** The way to the viewer */
const VIEW: Point3 = [Math.cos(Math.PI / 6) * SIDE, Math.cos(Math.PI / 6) * SIDE, 0.5];

const add = (a: Point3, b: Point3, by = 1): Point3 => [
	a[0] + b[0] * by,
	a[1] + b[1] * by,
	a[2] + b[2] * by,
];
const unit = (a: Point3): Point3 => add([0, 0, 0], a, 1 / Math.hypot(...a));
const clamp = (n: number) => Math.min(1, Math.max(0, n));
export const flat = (p: Point3) => k.iso(p, CAMERA);

// ─── Light, from the upper left ───

/** The colour of a face that looks up, one that looks down, and those in between, from right to left */
const LIGHT: Record<Material, { top: Rgb; low: Rgb; side: [number, Rgb][] }> = {
	paper: {
		top: [254, 252, 248],
		low: [168, 158, 158],
		side: [
			[0, [196, 187, 182]],
			[0.15, [208, 200, 193]],
			[0.5, [231, 225, 217]],
			[0.74, [250, 247, 242]],
			[0.88, [241, 236, 229]],
			[1, [226, 219, 211]],
		],
	},
	ink: {
		top: [106, 88, 134],
		low: [30, 20, 46],
		side: [
			[0, [44, 32, 62]],
			[0.15, [50, 37, 70]],
			[0.5, [70, 54, 94]],
			[0.74, [112, 95, 138]],
			[0.88, [84, 67, 108]],
			[1, [64, 49, 86]],
		],
	},
	violet: {
		top: [160, 116, 246],
		low: [58, 20, 126],
		side: [
			[0, [80, 34, 160]],
			[0.15, [90, 40, 176]],
			[0.5, [111, 50, 210]],
			[0.74, [152, 106, 244]],
			[1, [104, 46, 200]],
		],
	},
	steel: {
		top: [226, 222, 230],
		low: [96, 88, 108],
		side: [
			[0, [126, 117, 138]],
			[0.15, [142, 133, 153]],
			[0.4, [186, 179, 194]],
			[0.62, [244, 242, 247]],
			[0.78, [206, 200, 213]],
			[0.9, [168, 160, 178]],
			[1, [146, 137, 158]],
		],
	},
};

const mix = (a: Rgb, b: Rgb, n: number) => a.map((v, i) => v + (b[i] - v) * n) as Rgb;
const css = (c: Rgb) => `rgb(${c.map(Math.round)})`;

function toneOf(n: Point3, material: Material) {
	const { top, low, side } = LIGHT[material];
	const lit = clamp(((n[1] - n[0]) * SIDE + 1) / 2);
	const next = Math.max(
		1,
		side.findIndex(([stop]) => stop >= lit)
	);
	const [[from, a], [to, b]] = [side[next - 1], side[next]];
	const around = mix(a, b, (lit - from) / (to - from));
	return n[2] >= 0 ? mix(around, top, clamp(n[2]) ** 1.3) : mix(around, low, clamp(-n[2]) * 0.85);
}

/** A fill that runs from one place to another. Its name follows from what it is, so equal ones can share it. */
function gradient(a: number[], b: number[], stops: [number, Rgb][]) {
	const [x1, y1, x2, y2] = [...a, ...b].map((v) => v.toFixed(1));
	const body = stops
		.map(([at, c]) => `<stop offset="${at.toFixed(3)}" stop-color="${css(c)}"/>`)
		.join("");
	let hash = 7;
	for (const c of x1 + y1 + x2 + y2 + body) hash = (hash * 31 + c.charCodeAt(0)) >>> 0;
	const id = `mg-${hash.toString(36)}`;
	const def = `<linearGradient id="${id}" gradientUnits="userSpaceOnUse" x1="${x1}" y1="${y1}" x2="${x2}" y2="${y2}">${body}</linearGradient>`;
	return { def, fill: `url(#${id})` };
}

// ─── Lines and flat shapes ───

export const path = (d: string, name: string, extra = "") =>
	`<path class="${name}" d="${d}"${extra}/>`;
export const line = (d: string, tone: Tone = "lo") => path(d, `l l-${tone}`);
export const seg = (a: Point3, b: Point3, tone?: Tone) => line(k.segment(a, b, CAMERA), tone);
export const outline = (plan: Plan, z: number) => k.planOutline(plan, z, CAMERA);
export const circle = (x: number, y: number, r: number, z: number, steps = 64) =>
	k.ring(x, y, r, z, CAMERA, steps);
export const dotAt = (p: Point3, r: number, name = "dot", extra = "") => {
	const [x, y] = flat(p);
	return `<circle class="${name}" cx="${x.toFixed(1)}" cy="${y.toFixed(1)}" r="${r}"${extra}/>`;
};

// ─── Solids ───

type Look = { material?: Material; bevel?: number; crease?: boolean; inner?: string };

function solid(ring: [number, number][], z: number, h: number, look: Look) {
	const { material = "paper", bevel = Math.min(0.7, h / 4), crease = true, inner = "" } = look;
	const p = k.extrude(ring, z, h, CAMERA, { convex: true, bevel });
	const middle = [0, 1].map((i) => ring.reduce((sum, at) => sum + at[i], 0) / ring.length);
	const stops: [number, Rgb][] = [];
	ring.forEach((a, i) => {
		const b = ring[(i + 1) % ring.length];
		const length = Math.hypot(b[0] - a[0], b[1] - a[1]);
		if (length < 1e-6) return;
		let n: Point3 = [(b[1] - a[1]) / length, (a[0] - b[0]) / length, 0];
		if (n[0] * (a[0] - middle[0]) + n[1] * (a[1] - middle[1]) < 0) n = [-n[0], -n[1], 0];
		if (n[0] + n[1] <= 1e-6) return;
		const tone = toneOf(n, material);
		const [from, to] = [flat([...a, 0])[0], flat([...b, 0])[0]].sort((l, r) => l - r);
		// A short side is part of a round corner, where the tones run into each other
		if (ring.length > 4 && length < 5) stops.push([(from + to) / 2, tone]);
		else stops.push([from, tone], [to, tone]);
	});
	stops.sort((a, b) => a[0] - b[0]);
	const [left, right] = [stops[0][0], stops[stops.length - 1][0]];
	const { def, fill } = gradient(
		[left, 0],
		[right, 0],
		stops.map(([x, c]) => [(x - left) / (right - left), c])
	);
	return (
		`${def}<path d="${p.fill}" fill="${fill}"/>${path(p.top, `top-${material}`)}` +
		(crease ? path(p.crease + (p.bevel ?? ""), `l c-${material}`) : "") +
		inner +
		path(p.outline, `l e-${material}`)
	);
}
export const slab = (
	x: number,
	y: number,
	w: number,
	d: number,
	z: number,
	h: number,
	{ r = 2, steps = 5, ...look }: Look & { r?: number; steps?: number } = {}
) => solid(k.ringOf({ x, y, w, d, r }, steps), z, h, look);
export const can = (x: number, y: number, r: number, z: number, h: number, look: Look = {}) =>
	solid(k.circleRing(x, y, r, Math.max(28, Math.round(r * 2.4))), z, h, look);

/** A round part that lies along y, from its near end `y` to `y - length` */
export function drum([x, y, z]: Point3, r: number, length: number, material: Material) {
	const hoop = (at: number, radius: number) =>
		Array.from({ length: 48 }, (_, i) => {
			const a = (i / 48) * Math.PI * 2;
			return flat([x + radius * Math.cos(a), at, z + radius * Math.sin(a)]);
		});
	const across = unit([-VIEW[2], 0, VIEW[0]]);
	const front = unit([VIEW[0], 0, VIEW[2]]);
	const stops = Array.from({ length: 11 }, (_, i): [number, Rgb] => {
		const w = 1 - i / 5;
		const n = add(add([0, 0, 0], across, w), front, Math.sqrt(Math.max(0, 1 - w * w)));
		return [i / 10, toneOf(n, material)];
	});
	// The shading runs across the drum as it lies on the page
	const [ox, oy] = flat([0, 0, 0]);
	const [ax, ay] = flat([0, 1, 0]).map((v, i) => v - [ox, oy][i]);
	const [ux, uy] = flat(across).map((v, i) => v - [ox, oy][i]);
	const long = Math.hypot(ax, ay);
	const normal = [-ay / long, ax / long];
	const reach = (ux * normal[0] + uy * normal[1]) * r;
	const [cx, cy] = flat([x, y - length / 2, z]);
	const { def, fill } = gradient(
		[cx + normal[0] * reach, cy + normal[1] * reach],
		[cx - normal[0] * reach, cy - normal[1] * reach],
		stops
	);
	const body = k.pathOf(k.convexHull([...hoop(y, r), ...hoop(y - length, r)]), true);
	const face = k.pathOf(hoop(y, r), true);
	return (
		`${def}${path(body, `l e-${material}`, ` style="fill:${fill}"`)}` +
		path(face, `l c-${material}`, ` style="fill:${css(toneOf([0, 1, 0], material))}"`)
	);
}

// ─── Small things ───

export const screw = (x: number, y: number, z: number, turn = 0.6, r = 1.5) => {
	const [c, s] = [r * 0.62 * Math.cos(turn), r * 0.62 * Math.sin(turn)];
	return path(circle(x, y, r, z, 20), "screw") + seg([x - c, y - s, z], [x + c, y + s, z], "mid");
};
export const screws = (plan: Omit<Plan, "r">, inset: number, z: number, r?: number) =>
	k
		.corners(plan, inset)
		.map(([x, y], i) => screw(x, y, z, 0.5 + i * 0.8, r))
		.join("");
export const contact = (x: number, y: number, w: number, d: number, r = 4) =>
	path(outline({ x, y, w, d, r }, 0), "contact");
export const ruler = (from: number, to: number, y: number, z: number) => {
	const ticks = k.topTicks(from, to, 4, 5, y, z, [2, 4], CAMERA);
	return line(ticks.minor) + line(ticks.major, "mid");
};
export const seam = (plan: Plan, z: number, tone: Tone = "faint", steps = 5) =>
	line(k.sideSeam(plan, z, CAMERA, steps), tone);
export const knurled = (r: number, z0: number, z1: number, count: number) =>
	line(k.knurl(0, 0, r, z0, z1, count, CAMERA, 0));
/** A plate with a word on it, on a side that faces the viewer */
export const label = (at: Point3, face: "left" | "right", words: string, size: number) =>
	`<text class="t" transform="${k.sideMatrix([at[0], at[1]], at[2], CAMERA, face)}" font-size="${size}" text-anchor="middle">${words}</text>`;
/** An opening with round corners in the face at `x` that looks right */
export const patch = (x: number, y: number, z: number, w: number, h: number, name: string) => {
	const ring = k.ringOf({ x: y, y: z, w, d: h, r: 1 }, 4);
	return path(
		k.pathOf(
			ring.map(([u, v]) => flat([x, u, v])),
			true
		),
		name
	);
};
/** A cable hangs smoothly through its points */
export function hang(points: Point3[]) {
	const out: [number, number][] = [];
	for (let i = 0; i < points.length - 1; i++) {
		const [a, b, c, d] = [
			points[i - 1] ?? points[i],
			points[i],
			points[i + 1],
			points[i + 2] ?? points[i + 1],
		];
		for (let n = 0; n < 1; n += 0.1) {
			out.push(
				flat(
					b.map(
						(_, j) =>
							0.5 *
							(2 * b[j] +
								(c[j] - a[j]) * n +
								(2 * a[j] - 5 * b[j] + 4 * c[j] - d[j]) * n ** 2 +
								(3 * b[j] - a[j] - 3 * c[j] + d[j]) * n ** 3)
					) as Point3
				)
			);
		}
	}
	return k.pathOf([...out, flat(points[points.length - 1])]);
}
/** The plate that everything stands on, on four feet */
export function bench(plan: Plan, h: number) {
	const { x, y, w, d } = plan;
	const front = y + d;
	const feet = k
		.corners(plan, 18)
		.map(
			([a, b]) =>
				can(a, b, 9, -h - 7, 3, { material: "ink" }) +
				can(a, b, 6.5, -h - 4, 4, { material: "steel" })
		);
	const vents = Array.from({ length: 9 }, (_, i) =>
		patch(x + w, y + 22 + i * 5, -h + 2.6, 2, 5.6, "slot")
	);
	return (
		path(k.haloOf(plan, -h - 7, 6, CAMERA), "halo") +
		feet.join("") +
		slab(x, y, w, d, -h, h, {
			r: plan.r,
			steps: 8,
			bevel: 1.4,
			inner: seam(plan, -h + 3, "faint", 8),
		}) +
		line(outline(k.insetPlan(plan, 4.5), 0), "faint") +
		screws(plan, 10, 0, 2.2) +
		slab(x + 16, front, 34, 1, -h + 2.2, 6.6, { r: 0.3, bevel: 0, steps: 2 }) +
		label([x + 33, front + 1, -h + 3.6], "left", "VTO-02", 5.2) +
		vents.join("")
	);
}
