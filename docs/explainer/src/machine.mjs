// Vowtro, drawn as a machine. Everything it does is a function of one number, the time in seconds, so the film can
// be recorded frame by frame and the website can play any part of it. Iso helpers come from iso-kit.mjs.
import { iso, pathOf, joinPaths, convexHull, extrude, ringOf, slabOf, circleRing, cylinder, insetPlan, onTop, planOutline, lineOnTop, ring, corners, knurl, sideSeam, sideRing, topTicks, sideTicks, radialTicks, haloOf, translateAlong, topMatrix, sideMatrix, lineSvg, dotsSvg, faceTextSvg } from "./iso-kit.mjs";

const P = { origin: [0, 0], scale: 2 / Math.sqrt(1.6), azimuth: 45, elevation: 30 };
// Every side wall is vertical, so its tone depends only on how far across the picture it is. One
// sideways gradient therefore shades a box, a rounded corner or a drum without any steps.
const RAMPS = {
	paper: [[0, [214, 206, 199]], [0.07, [200, 191, 183]], [0.15, [211, 203, 195]], [0.5, [232, 226, 218]], [0.72, [250, 247, 242]], [0.86, [240, 235, 228]], [1, [228, 221, 213]]],
	ink: [[0, [52, 38, 70]], [0.07, [33, 21, 50]], [0.15, [40, 27, 58]], [0.5, [62, 46, 82]], [0.74, [112, 95, 134]], [0.86, [72, 55, 93]], [1, [54, 39, 73]]],
	vio: [[0, [88, 40, 172]], [0.07, [70, 26, 146]], [0.15, [80, 32, 162]], [0.5, [106, 48, 204]], [0.72, [150, 102, 240]], [0.86, [116, 56, 216]], [1, [100, 44, 194]]],
};
const toneOf = (lit, mat) => {
	const ramp = RAMPS[mat] ?? RAMPS.paper;
	const i = Math.max(1, ramp.findIndex(([n]) => n >= lit - 1e-9));
	const [[a, from], [b, to]] = [ramp[i - 1], ramp[i]];
	return `rgb(${from.map((v, k) => Math.round(v + ((to[k] - v) * (lit - a)) / (b - a)))})`;
};
const R2 = Math.SQRT1_2;
function gradientOf(ring, mat) {
	const middle = ring.reduce((sum, p) => [sum[0] + p[0] / ring.length, sum[1] + p[1] / ring.length], [0, 0]);
	const stops = [];
	ring.forEach((a, i) => {
		const b = ring[(i + 1) % ring.length];
		const len = Math.hypot(b[0] - a[0], b[1] - a[1]);
		if (len < 1e-6) return;
		let n = [(b[1] - a[1]) / len, (a[0] - b[0]) / len];
		if (n[0] * (a[0] - middle[0]) + n[1] * (a[1] - middle[1]) < 0) n = [-n[0], -n[1]];
		if ((n[0] + n[1]) * R2 <= 1e-6) return;
		const tone = toneOf(((n[1] - n[0]) * R2 + 1) / 2, mat);
		const [ax, bx] = [iso([...a, 0], P)[0], iso([...b, 0], P)[0]];
		if (ring.length > 4 && len < 5) stops.push([(ax + bx) / 2, tone]);
		else stops.push([Math.min(ax, bx), tone], [Math.max(ax, bx), tone]);
	});
	stops.sort((a, b) => a[0] - b[0]);
	const [x0, x1] = [stops[0][0], stops.at(-1)[0]];
	return [x0, x1, stops.map(([x, tone]) => `<stop offset="${(x1 > x0 ? (x - x0) / (x1 - x0) : 0).toFixed(4)}" stop-color="${tone}"/>`).join("")];
}
const hash = (text) => [...text].reduce((h, c) => (h * 31 + c.charCodeAt(0)) >>> 0, 7).toString(36);
const solid = (ring, z, h, o = {}) => ({ ...extrude(ring, z, h, P, { convex: true, bevel: o.bevel ?? 0 }), wall: (mat) => gradientOf(ring, mat) });
const slab = (plan, z, h, _, steps = 8, bevel = 0) => solid(ringOf(plan, steps), z, h, { bevel });
const S = (p, { tone = "hi", crease = "faint", inner = "", className = "" } = {}) => {
	const [x0, x1, stops] = p.wall(className);
	const id = `w${hash(x0.toFixed(2) + x1.toFixed(2) + stops)}`;
	return (
		`<g class="iso-solid ${className}"><linearGradient id="${id}" gradientUnits="userSpaceOnUse" x1="${x0.toFixed(2)}" x2="${x1.toFixed(2)}" y1="0" y2="0">${stops}</linearGradient>` +
		`<path d="${p.fill}" style="fill:url(#${id})"/><path class="iso-top" d="${p.top}"/>` +
		(crease === "none" ? "" : `<path class="iso-line" data-tone="${crease}" d="${p.crease}"/>${p.bevel ? `<path class="iso-line" data-tone="${crease}" d="${p.bevel}"/>` : ""}`) +
		`${inner}<path class="iso-line iso-edge" data-tone="${tone}" d="${p.outline}"/></g>`
	);
};
const box = (x, y, w, d, z, h, o = {}) => S(slab({ x, y, w, d, r: o.r ?? 2 }, z, h, P, o.steps ?? 4, o.bevel ?? 0.6), { tone: "mid", ...o });
const can = (x, y, r, z, h, o = {}) => S(solid(circleRing(x, y, r, o.steps ?? 40), z, h, { bevel: o.bevel }), { tone: "mid", ...o });
// A turned part that narrows as it rises, a ball, and a dome. All three are round, so they turn no corner.
const PX = 2; // one world unit across, on the page
const cone = (x, y, r0, z0, r1, z1, o = {}) => {
	const [low, high] = [circleRing(x, y, r0, 32).map((p) => iso([...p, z0], P)), circleRing(x, y, r1, 32).map((p) => iso([...p, z1], P))];
	const [x0, x1, stops] = gradientOf(circleRing(x, y, Math.max(r0, r1), 32), o.className);
	const id = `w${hash(x0.toFixed(2) + x1.toFixed(2) + stops)}`;
	const d = pathOf(convexHull([...low, ...high]), true);
	return `<g class="iso-solid ${o.className ?? ""}"><linearGradient id="${id}" gradientUnits="userSpaceOnUse" x1="${x0.toFixed(2)}" x2="${x1.toFixed(2)}" y1="0" y2="0">${stops}</linearGradient><path d="${d}" style="fill:url(#${id})"/><path class="iso-top" d="${pathOf(high, true)}"/><path class="iso-line" data-tone="${o.tone ?? "mid"}" d="${d}"/></g>`;
};
const ball = (x, y, z, r, o = {}) => {
	const [cx, cy] = iso([x, y, z], P);
	return `<circle class="ball ${o.className ?? ""}" cx="${cx.toFixed(2)}" cy="${cy.toFixed(2)}" r="${(r * PX).toFixed(2)}" style="fill:url(#ball-${o.className || "paper"})"/>`;
};
const dome = (x, y, z, r, o = {}) => {
	const [cx, cy] = iso([x, y, z], P);
	const cap = Array.from({ length: 33 }, (_, i) => [cx - r * PX * Math.cos((i * Math.PI) / 32), cy - r * PX * Math.sin((i * Math.PI) / 32)]);
	return `<path class="ball ${o.className ?? ""}" d="${pathOf(convexHull([...cap, ...circleRing(x, y, r, 40).map((p) => iso([...p, z], P))]), true)}" style="fill:url(#ball-${o.className || "paper"})"/>`;
};
// Flat shapes on the two visible walls: "left" runs along x, "right" runs along y.
const wallAt = (face, at) => (u, z) => iso(face === "left" ? [u, at, z] : [at, u, z], P);
const patch = (face, at, u, z, w, h, cls = "cavity", r = 0) => {
	const on = wallAt(face, at);
	const pts = r ? ringOf({ x: u, y: z, w, d: h, r }, 4) : [[u, z], [u + w, z], [u + w, z + h], [u, z + h]];
	return `<path class="${cls}" d="${pathOf(pts.map((p) => on(...p)), true)}"/>`;
};
const rule = (face, at, u0, u1, z, tone = "lo") => line(pathOf([wallAt(face, at)(u0, z), wallAt(face, at)(u1, z)]), tone, { free: true });
/** A line round the visible side of a drum. It stops short of the silhouette, which has its own outline. */
const band = (x, y, r, z) =>
	pathOf(Array.from({ length: 33 }, (_, i) => -0.6 + (i / 32) * 2.77).map((n) => iso([x + r * Math.cos(n), y + r * Math.sin(n), z], P)));
// Every loose cable ends the same way: an upright plug, standing in a dark round socket.
const socket = (x, y, z) => can(x, y, 5.8, z, 1.4, { steps: 32, className: "ink" }) + `<path class="cavity" d="${ring(x, y, 4.4, z + 1.4, P, 28)}"/>`;
const PLUG = 18; // from the foot of its socket to where the cable leaves
const upright = (x, y, z) =>
	can(x, y, 3.9, z + 1.4, 10, { steps: 32, bevel: 0.5, tone: "hi" }) + line(band(x, y, 3.9, z + 5), "lo") + line(band(x, y, 3.9, z + 8), "lo") + cone(x, y, 3.2, z + 11.4, 1.9, z + PLUG, { steps: 24, className: "ink" });
const screw = (x, y, z, turn = 0.6) =>
	`<path class="screw" d="${ring(x, y, 2, z, P, 20)}"/>` + line(lineOnTop([x - 1.3 * Math.cos(turn), y - 1.3 * Math.sin(turn)], [x + 1.3 * Math.cos(turn), y + 1.3 * Math.sin(turn)], z, P), "mid");
const screws = (plan, inset, z) => corners(plan, inset).map(([x, y], i) => screw(x, y, z, 0.6 + i * 0.7)).join("");
const contact = (x, y, w, d, r = 4, z = 0) => `<path class="contact" d="${planOutline({ x, y, w, d, r }, z, P)}"/>`;
const line = (d, tone = "lo", o = {}) => lineSvg(d, { tone, ...o });
const dots = (pts, size = 1.3, tone = "mid") => dotsSvg(pts.map((p) => iso(p, P)), { size, tone });
const halo = (x, y, w, d) => `<path class="iso-halo" d="${haloOf({ x, y, w, d, r: 4 }, 0, 1, P)}"/>`;
const move = (v) => translateAlong(P, v);
// The mark from logo.svg, in its 200 by 200 box.
const LOGO = "M28 92H38A46 46 0 0 1 84 138V174H74A46 46 0 0 1 28 128ZM94 174V104A78 78 0 0 1 172 26V96A78 78 0 0 1 94 174Z";
const engrave = (x, y, z, face, text, size, tone = "mid", anchor = "middle") =>
	faceTextSvg(sideMatrix([x, y], z, P, face), text, { size, tone, anchor });

// ---- time ----
const clamp = (n) => Math.min(1, Math.max(0, n));
const out = (n) => 1 - (1 - n) ** 3;
const both = (n) => (n < 0.5 ? 4 * n ** 3 : 1 - (-2 * n + 2) ** 3 / 2);
const at = (t, from, len, ease = out) => ease(clamp((t - from) / len));
const mix = (a, b, n) => a + (b - a) * n;

// ---- the console and what stands on it ----
const W = 240;
const D = 120;
const TOP = 60;
const WELLS = Array.from({ length: 14 }, (_, i) => 8.5 + i * 11.9);
const DB_TO = [40, 111]; // where the database's cable ends, in front of the cartridges
const layers = [];
const layer = (id, html, defs = "") => layers.push(`${defs}<g id="f-${id}">${html}</g>`);
const clipOf = (id, d) => `<clipPath id="${id}"><path d="${d}"/></clipPath>`;

const OUTS = [
	{ id: "mail", x: 78, plate: "EMAIL", label: "Team email", from: 296.2 },
	{ id: "hook", x: 138, plate: "WEBHOOK", label: "Signed webhooks", from: 296.5 },
	{ id: "bq", x: 198, plate: "BIGQUERY", label: "BigQuery · counts only", from: 296.8 },
	{ id: "ai", x: 258, plate: "ASSISTANT", label: "AI · read-only", from: 283 },
];
const OUT_Y = -176;
const OUT_FRONT = OUT_Y + 23; // the front of its base, where the cable plugs in, left of the name
const outArt = {
	// a post box with a letter going in
	mail: (x) =>
		contact(x - 16, OUT_Y - 11, 36, 26, 4, 6) + box(x - 17, OUT_Y - 12, 34, 24, 6, 17, { r: 3 }) + `<path class="cavity" d="${planOutline({ x: x - 13, y: OUT_Y - 3, w: 26, d: 6, r: 2 }, 23, P, 4)}"/>` +
		box(x - 11, OUT_Y - 1, 22, 2, 22, 13, { r: 0.5, tone: "hi", bevel: 0 }) + line(pathOf([[x - 11, 35], [x, 27.5], [x + 11, 35]].map((p) => wallAt("left", OUT_Y + 1)(...p))), "mid") +
		patch("left", OUT_Y + 12, x - 9, 10, 18, 7, "plate", 1) + rule("left", OUT_Y + 12, x - 6, x + 6, 13.5),
	// a desk bell
	hook: (x) =>
		contact(x - 14, OUT_Y - 13, 32, 30, 14, 6) + can(x, OUT_Y, 15, 6, 4, { className: "ink", steps: 56 }) + can(x, OUT_Y, 13, 10, 2, { steps: 56 }) + dome(x, OUT_Y, 12, 11.6) + can(x, OUT_Y, 2.2, 23, 3, { steps: 24 }) + can(x, OUT_Y, 3.6, 26, 2, { className: "ink", steps: 28 }),
	// counts, as bars
	bq: (x) =>
		contact(x - 15, OUT_Y - 8, 34, 20, 3, 6) + box(x - 18, OUT_Y - 11, 36, 22, 6, 2, { r: 2, className: "ink" }) +
		[[-15, 11], [-4.5, 20], [6, 31]].map(([dx, h]) => box(x + dx, OUT_Y - 8, 9, 16, 8, h, { r: 1.2 }) + Array.from({ length: Math.floor(h / 6) }, (_, i) => rule("left", OUT_Y + 8, x + dx + 2.4, x + dx + 6.6, 12 + i * 6)).join("")).join(""),
	// an assistant that can only look
	ai: (x) =>
		contact(x - 13, OUT_Y - 10, 32, 26, 4, 6) + can(x, OUT_Y, 8, 6, 3, { className: "ink" }) + box(x - 15, OUT_Y - 11, 30, 22, 9, 22, { r: 4, steps: 8, tone: "hi" }) + patch("left", OUT_Y + 11, x - 11.5, 13, 23, 14, "glass", 3) +
		[-5, 5].map((dx) => `<path class="eye" d="${sideRing([x + dx, OUT_Y + 11, 20], 2.5, "y", P)}"/>`).join("") + [-6, 0, 6].map((dy) => patch("right", x + 15, OUT_Y + dy - 1, 16, 2, 8, "slot", 1)).join("") +
		can(x, OUT_Y, 1.1, 31, 6, { steps: 16 }) + ball(x, OUT_Y, 38.5, 2.6, { className: "ink" }),
};
for (const o of OUTS)
	layer(
		`out-${o.id}`,
		halo(o.x - 24, OUT_Y - 17, 48, 40) + box(o.x - 24, OUT_Y - 17, 48, 40, 0, 12, { r: 4 }) + screws({ x: o.x - 24, y: OUT_Y - 17, w: 48, d: 40 }, 4.4, 12) +
			patch("left", OUT_FRONT, o.x - 7, 3, 27, 6.4, "plate", 1) + engrave(o.x + 6.5, OUT_FRONT, 4.6, "left", o.plate, 4) + patch("left", OUT_FRONT, o.x - 20.6, 1.6, 11.6, 9, "lip", 1) + patch("left", OUT_FRONT, o.x - 18.8, 3, 8, 6.2) +
			`<g transform="${move([0, 0, 6])}">${outArt[o.id](o.x)}</g>`,
	);

// Docker's tray: both containers stand on it.
{
	const T = { x: -132, y: -14, w: 388, d: 148, r: 8 };
	const feet = corners(T, 16).map(([x, y]) => can(x, y, 7, -14, 5, { className: "ink" })).join("");
	const strip = { x: -110, y: 124.5, w: 88, d: 6, r: 1 };
	const ticks = topTicks(strip.x + 4, strip.x + strip.w - 4, 4, 5, strip.y, 0.6, [2, 4], P);
	const slots = Array.from({ length: 12 }, (_, i) => `<path class="slot" d="${planOutline({ x: -122 + i * 8, y: -9, w: 3, d: 9, r: 1.5 }, 0, P, 4)}"/>`).join("");
	layer(
		"tray",
		`<path class="iso-halo" d="${haloOf(T, -14, 4, P)}"/>` + feet + box(T.x, T.y, T.w, T.d, -9, 9, { r: 8, steps: 8, bevel: 1.4 }) +
			line(planOutline(insetPlan(T, 4), 0, P), "faint") + screws(T, 10, 0) + slots + patch("left", T.y + T.d, -120, -7.6, 40, 6.2, "plate", 1) + engrave(-100, T.y + T.d, -6.2, "left", "DOCKER", 4.6) +
			box(strip.x, strip.y, strip.w, strip.d, 0, 0.6, { r: 1, tone: "lo", crease: "none" }) + line(ticks.minor) + line(ticks.major, "mid"),
	);
}

// Vowtro's own database, which docks into the console's side.
{
	const [cx, cy] = [-66, 60];
	let s = contact(cx - 45, cy - 43, 94, 92, 46) + can(cx, cy, 44, 0, 5, { steps: 72, bevel: 0.8 });
	for (let i = 0; i < 3; i++) {
		s += can(cx, cy, 38, 5 + i * 17, 14, { steps: 72, bevel: 1 }) + line(band(cx, cy, 38, 15.4 + i * 17), "faint");
		// a handle and a light on the front of each shelf
		const at = (turn, r) => [cx + r * Math.cos(turn), cy + r * Math.sin(turn)];
		const arc = (from, to, z) => Array.from({ length: 13 }, (_, k) => iso([...at(from + ((to - from) * k) / 12, 38), z], P));
		s += `<path class="cavity" d="${pathOf([...arc(1.35, 0.95, 13 + i * 17), ...arc(0.95, 1.35, 9 + i * 17)], true)}"/>`;
		const [lx, ly] = iso([...at(1.55, 38), 11 + i * 17], P);
		s += `<circle class="lamp" cx="${lx.toFixed(1)}" cy="${ly.toFixed(1)}" r="2.2"/>`;
		if (i < 2) s += can(cx, cy, 35, 19 + i * 17, 3, { steps: 72, className: "ink" });
	}
	s += line(ring(cx, cy, 30, 53, P, 56), "lo") + line(ring(cx, cy, 14, 53, P, 40), "faint") + can(cx, cy, 9, 53, 5, { bevel: 0.6, className: "ink" }) + line(knurl(cx, cy, 9, 53, 58, 30, P), "mid") + can(cx, cy, 5.5, 58, 1, { steps: 32 });
	s += Array.from({ length: 8 }, (_, i) => screw(cx + 34 * Math.cos(((i + 0.5) * Math.PI) / 4), cy + 34 * Math.sin(((i + 0.5) * Math.PI) / 4), 53, i)).join("");
	s += socket(-40, 66, 53);
	layer("drum", s + [0, 1, 2].map((i) => `<path class="iso-line vio-line drum-glow" style="stroke-width:3.4" d="${band(cx, cy, 38, 12 + i * 17)}"/>`).join(""));
}

// The app.
{
	const body = slab({ x: 0, y: 0, w: W, d: D, r: 7 }, 5, TOP - 5, P, 8, 1.4);
	const seam = line(sideSeam({ x: 0, y: 0, w: W, d: D, r: 7 }, 12, P, 8), "faint") + line(sideSeam({ x: 0, y: 0, w: W, d: D, r: 7 }, 52, P, 8), "faint");
	let s = contact(4, 2, W + 6, D + 8, 9) + box(4, 4, W - 8, D - 8, 0, 5, { r: 6, className: "ink" }) + S(body, { tone: "hi", inner: seam });
	s += line(planOutline({ x: 5, y: 5, w: W - 10, d: D - 10, r: 5 }, TOP, P), "faint") + screws({ x: 0, y: 0, w: W, d: D }, 10, TOP);
	// front face: slip slot and printer mouth in dark lips, cooling slots, maker's plate with its power light
	s += patch("left", D, 17, 8.4, 40, 11.6, "lip", 2) + patch("left", D, 20, 11.2, 34, 6) + patch("left", D, 139, 4.8, 48, 13, "lip", 2) + patch("left", D, 142, 7.2, 42, 8);
	s += engrave(37, D, 28, "left", "REQUESTS", 5.6) + engrave(163, D, 28, "left", "EVIDENCE", 5.6);
	for (let i = 0; i < 12; i++) s += patch("left", D, 104 + i * 5.4, 38, 2.2, 10, "slot", 1.1);
	s += box(193, D, 40, 1.2, 21, 25, { r: 0.4, bevel: 0, steps: 2 }) + engrave(213, D + 1.2, 34.5, "left", "VTO-02", 8.4, "hi") + engrave(211, D + 1.2, 26, "left", "RIVETRON", 4.4);
	const [px, py] = iso([228, D + 1.2, 27.6], P);
	s += `<circle class="lamp" cx="${px.toFixed(1)}" cy="${py.toFixed(1)}" r="2.6"/>`;
	// side face: three sockets for systems, each in a raised frame
	for (const y of [22, 60, 98])
		s += box(W, y - 13, 1.5, 26, 17, 24, { r: 0.4, bevel: 0, steps: 2 }) + patch("right", W + 1.5, y - 7, 23.4, 14, 11.2) + dots([[W + 1.5, y - 10.8, 38.4], [W + 1.5, y + 10.8, 38.4], [W + 1.5, y - 10.8, 19.6], [W + 1.5, y + 10.8, 19.6]], 1.1);
	s += engrave(W, 60, 45, "right", "SYSTEMS", 5.6);
	// top: fourteen cartridge wells, the output strip, the recheck dial
	for (const x of WELLS) s += `<path class="lip" d="${planOutline({ x: x - 1.2, y: 22.4, w: 11.6, d: 79.2, r: 2.6 }, TOP, P, 4)}"/><path class="cavity" d="${planOutline({ x, y: 24, w: 9.2, d: 76, r: 1.5 }, TOP, P, 4)}"/>`;
	s += socket(...DB_TO, TOP);
	layer("app", s);
}

// Eight are on from the start. Six wait: .6, .7, .8, .12, .13 and .14. This is when they seat. Feature flags never do.
const SEATS = { 5: Infinity, 6: 282.6, 7: 296.4, 11: 255.3, 12: 266.9, 13: 337.9 };
const order = (i) => Object.keys(SEATS).filter((k) => k < i).length;
const CARTS = WELLS.map((x, i) => ({ i, x, seats: SEATS[i], from: SEATS[i] ? 63 + order(i) * 0.3 : 58.2 + (i - order(i)) * 0.4 }));
for (const c of CARTS) {
	const plan = { x: c.x + 0.6, y: 25, w: 8, d: 74, r: 1.4 };
	const mid = c.x + 4.6;
	const s =
		S(slab(plan, 18, 78, P, 4, 0.7), { tone: "hi", inner: line(sideSeam(plan, 88, P, 4), "faint") }) +
		patch("left", 99, c.x + 1.3, 68.5, 6.6, 14.5, "plate", 1.4) + engrave(mid, 99, 73.6, "left", `.${c.i + 1}`, c.i > 8 ? 3.6 : 5.4, "hi") +
		// finger ribs on the wide side, a dark pull on top
		Array.from({ length: 9 }, (_, k) => patch("right", c.x + 8.6, 36 + k * 6, 67, 2.4, 17, "slot", 1.2)).join("") +
		box(mid - 2.2, 42, 4.4, 40, 96, 4.4, { r: 2, className: "ink" }) + screw(mid, 32, 96, c.i) + screw(mid, 92, 96, c.i + 1);
	layer(`cart-${c.i}`, `<g clip-path="url(#c-cart-${c.i})"><g data-move>${s}</g></g>`, clipOf(`c-cart-${c.i}`, slabOf({ x: c.x, y: 24, w: 9.2, d: 76, r: 1.5 }, TOP, 320, P, 4).fill));
}

const DIAL = [204, 70];
const DAYS = [0.2, 0.45, 0.8]; // where 1, 7 and 30 days sit on the dial, as turns
{
	const [x, y] = DIAL;
	const ticks = radialTicks(x, y, 23, 60, 5, 72, [2, 3.6], P);
	const spot = (n, r) => [x + Math.sin(n * 2 * Math.PI) * r, y - Math.cos(n * 2 * Math.PI) * r];
	let s = contact(x - 27, y - 27, 58, 58, 28, TOP) + can(x, y, 28, TOP, 3, { steps: 72 }) + can(x, y, 26.4, 63, 9, { steps: 80, className: "ink", tone: "hi" }) + line(knurl(x, y, 26.4, 63, 72, 84, P, 1), "mid") + `<path class="dial-face" d="${ring(x, y, 23.4, 72, P, 72)}"/>` + line(ticks.minor) + line(ticks.major, "mid");
	["1", "7", "30"].forEach((day, i) => {
		const [a, b] = spot(DAYS[i], 14.6);
		s += `<path class="mark" d="${ring(...spot(DAYS[i], 20.6), 1.3, 72, P, 16)}"/>`;
		s += faceTextSvg(topMatrix([a, b + 2.2], 72, P, "x"), day, { size: 5.8, tone: "hi", anchor: "middle" });
	});
	s += `<path id="f-needle" class="vio-fill"/>` + can(x, y, 3, 72, 2.6, { className: "ink", steps: 28 });
	layer("dial", s);
}
{
	let s = box(171, 5, 62, 16, TOP, 4, { r: 2, className: "ink" });
	OUTS.forEach((_, i) => (s += socket(179.5 + i * 14.5, 13, 64)));
	layer("jacks", s);
}

// ---- cables: two bezier curves in the world, redrawn when a plug moves ----
const curve = (a, b, c, d) =>
	Array.from({ length: 41 }, (_, i) => {
		const n = i / 40;
		const m = 1 - n;
		return a.map((_, k) => m ** 3 * a[k] + 3 * m * m * n * b[k] + 3 * m * n * n * c[k] + n ** 3 * d[k]);
	});
const cable = (id) => layer(id, `<path class="cable-shadow"/><path class="cable-edge"/><path class="cable"/><path class="cable-shine"/><g data-pulses></g>`);
for (let i = 0; i < 4; i++) {
	const [x, o] = [179.5 + i * 14.5, OUTS[i]];
	cable(`outcable-${i}`);
	layer(`outplug-${i}`, upright(x, 13, 64));
	const px = o.x - 14.8;
	layer(
		`outjack-${i}`,
		box(px - 5.4, OUT_FRONT + 0.6, 10.8, 10, 1, 10.4, { r: 2, steps: 6, tone: "hi" }) + [3.4, 6, 8.4].map((k) => line(pathOf([[px - 4.4, OUT_FRONT + k, 11.4], [px + 4.6, OUT_FRONT + k, 11.4]].map((p) => iso(p, P))), "lo")).join("") +
			[[10.6, 3.6], [13, 2.8], [15.4, 2.1]].map(([k, half]) => box(px - half, OUT_FRONT + k, half * 2, 2.4, 6.2 - half, half * 2, { r: 0.7, bevel: 0, className: "ink" })).join(""),
	);
}
// The database plugs into the app the same way.
const DB_FROM = [-40, 66];
cable("dbcable");
layer("dbplug-0", upright(...DB_FROM, 53));
layer("dbplug-1", upright(...DB_TO, TOP));

// ---- the customer's own website, with the cookie banner on it ----
const WEB = { x: -176, y: 194, w: 94, d: 48, r: 5 };
const WEB_FACE = 213; // the front of its screen
const PAGE = { u: -167, z: 24, w: 68, h: 41 }; // the page in the browser window
const SCRIPTS = [{ x: -167, plate: "ANALYTICS" }, { x: -120, plate: "MARKETING" }];
const WEB_FROM = [-93, 203];
const WEB_TO = [-13, 113]; // Docker publishes the app's port, so the cable ends on its tray
{
	const { x, y, w, d } = WEB;
	const f = WEB_FACE;
	const { u, z, w: pw, h: ph } = PAGE;
	let s = halo(x, y, w, d) + S(slab(WEB, 0, 10, P, 8, 1), { tone: "mid", inner: line(sideSeam(WEB, 2.4, P, 8), "lo") }) + [[6, 6], [6, 42]].map(([dx, dy], i) => screw(x + dx, y + dy, 10, i)).join("");
	s += contact(-146, 201, 26, 13, 5, 10) + can(-133, 207, 7, 10, 8, { className: "ink", steps: 36 }) + box(-172, 201, 78, 12, 16, 60, { r: 3.4, steps: 8, tone: "hi" });
	s += patch("left", f, -169.4, 18.6, 72.8, 54.6, "glass", 2.6) + patch("left", f, u, z - 3, pw, ph + 10.4, "screen", 1.4);
	// the browser's bar: three dots and an address
	s += rule("left", f, u, u + pw, z + ph + 0.6, "lo") + [0, 1, 2].map((i) => `<path class="cavity" d="${sideRing([u + 3.4 + i * 3.4, f, z + ph + 3.8], 0.9, "y", P)}"/>`).join("") + patch("left", f, u + 15, z + ph + 2, 34, 3.6, "field", 1.8);
	// the page: a heading, a line and three pictures
	s += patch("left", f, u + 4, z + 32.5, 30, 4, "ink-fill", 1) + patch("left", f, u + 4, z + 27.5, 44, 2, "slot", 1) + [0, 1, 2].map((i) => patch("left", f, u + 4 + i * 20.6, z + 5, 18.4, 18.5, "bubble", 1.4)).join("");
	s += [0, 1, 2].map((i) => patch("right", -94, 204, 30 + i * 6, 6, 2.2, "slot", 1.1)).join("");
	for (const c of SCRIPTS) s += box(c.x, 221, 32, 14, 10, 3, { r: 2, className: "ink" }) + `<path class="cavity" d="${planOutline({ x: c.x + 5, y: 225.6, w: 14, d: 4.8, r: 2.4 }, 13, P, 6)}"/>` + engrave(c.x + 16, y + d, 3.2, "left", c.plate, 4.6);
	s += socket(...WEB_FROM, 10);
	layer("web", s);
	layer("web-banner", "");
	layer("web-switches", "");
	cable("webcable");
	layer("webplug-0", upright(...WEB_FROM, 10));
	layer("webplug-1", upright(...WEB_TO, 0));
}

// ---- the front: request rail, key, tape ----
const GATE = 186;
{
	// The post stands on the floor behind the belt, so the belt is drawn over its foot.
	layer("post", halo(-1, GATE - 10, 18, 20) + box(-2, GATE - 10, 19, 20, 0, 3, { r: 2, className: "ink" }) + box(1, GATE - 6, 13, 12, 3, 33, { r: 3, steps: 8 }) + patch("left", GATE + 6, 3.6, 13, 7.6, 8, "plate", 1) + can(7.5, GATE, 4.4, 36, 1.6, { className: "ink" }) + dome(7.5, GATE, 37.6, 3.4, { className: "vio" }));
	let s = halo(22, 122, 30, 140) + box(20, 121, 34, 140, 0, 8.6, { r: 2 });
	s += `<path class="cavity" d="${planOutline({ x: 24, y: 121, w: 26, d: 137, r: 1 }, 8.6, P, 3)}"/>`;
	for (let y = 124; y < 256; y += 6.6) s += box(24.6, y, 24.8, 3.8, 8, 2.6, { r: 1.6, bevel: 0, tone: "lo" });
	s += box(20, 121, 3.4, 140, 8.6, 2.6, { r: 1 }) + box(50.6, 121, 3.4, 140, 8.6, 2.6, { r: 1 });
	const t = sideTicks(125, 257, 6, 4, 54, 8.6, [2, 4], P, "y");
	s += line(t.minor) + line(t.major, "mid");
	layer("rail", s);
	const slip = box(24, 262, 26, 30, 12, 2.4, { r: 1, className: "vio" }) + line(joinPaths([268, 274, 280].map((y, i) => lineOnTop([i === 2 ? 28 : 36, y], [i === 1 ? 43 : 46, y], 14.4, P))), "paper", { free: true }) + `<path class="face" d="${ring(30.4, 270, 2.5, 14.4, P, 20)}${planOutline({ x: 27.4, y: 273.4, w: 6, d: 3.4, r: 1.6 }, 14.4, P, 4)}"/>`;
	layer("slip", `<g clip-path="url(#c-slip)"><g data-move>${slip}</g></g>`, clipOf("c-slip", slabOf({ x: 16, y: D, w: 42, d: 260, r: 0 }, 11.5, 3.4, P, 1).fill));
	layer("arm", "");
	layer("fork", halo(57, GATE + 3, 9, 10) + box(56.5, GATE + 2.5, 10, 11, 0, 2.4, { r: 2, className: "ink" }) + box(59, GATE + 5, 5, 6, 2.4, 21.6, { r: 1 }) + box(59, GATE + 5, 5, 1.3, 24, 6, { r: 0.4, bevel: 0, className: "ink" }));
	layer("fork-near", box(59, GATE + 9.7, 5, 1.3, 24, 6, { r: 0.4, bevel: 0, className: "ink" }));
	layer(
		"kiosk",
		halo(12, 302, 52, 34) + box(12, 302, 52, 34, 0, 4, { r: 5, steps: 8 }) + contact(28, 311, 24, 18, 5, 4) + can(38, 318, 6.5, 4, 17, { className: "ink", steps: 32 }) + box(13, 310, 50, 17, 20, 42, { r: 4, steps: 8, tone: "hi" }) +
			patch("left", 327, 16.5, 23.5, 43, 35, "glass", 3) + patch("left", 327, 19, 26, 38, 30, "screen", 1.5) + patch("left", 327, 22, 49, 14, 3.4, "ink-fill", 1) + [44, 39.4].map((z) => patch("left", 327, 22, z, 31, 3, "field", 0.8)).join("") +
			patch("left", 327, 22, 29.5, 16, 6, "vio-fill", 2) + [0, 1, 2, 3].map((i) => patch("right", 63, 314, 32 + i * 5, 9, 2, "slot", 1)).join(""),
	);
}
const KEY = [100, 143];
{
	const [x, y] = KEY;
	layer(
		"desk",
		halo(74, 121, 52, 46) + box(76, 123, 48, 42, 0, 3, { r: 4, className: "ink" }) + box(74, 121, 52, 46, 3, 25, { r: 5, steps: 8, bevel: 1 }) + line(planOutline({ x: 77, y: 124, w: 46, d: 40, r: 3 }, 28, P), "faint") +
			screws({ x: 74, y: 121, w: 52, d: 46 }, 7.4, 28) + patch("left", 167, 81, 9.6, 38, 11, "plate", 1.6) + engrave(x, 167, 12.8, "left", "APPROVE", 6.2, "hi") +
			// the logo on its own small plate, on the side where the tick climbs
			box(126, 134.5, 1.2, 19, 6, 19, { r: 0.4, bevel: 0, steps: 2, className: "ink" }) + `<path class="logo" transform="${sideMatrix([127.2, 153.5], 25, P, "right")} scale(.095)" d="${LOGO}"/>` +
			contact(x - 15, y - 15, 34, 34, 16, 28) + can(x, y, 15.4, 28, 4, { className: "ink", steps: 56 }) + line(knurl(x, y, 15.4, 28, 32, 48, P), "mid") + can(x, y, 11, 32, 2.4, { tone: "hi", steps: 48, bevel: 0.5 }) + `<path class="cavity" d="${ring(x, y, 4.6, 34.4, P, 28)}"/>`,
	);
	layer("key", "");
}
{
	let s = halo(138, 121, 50, 176) + box(138, 121, 50, 176, 0, 7, { r: 3 }) + box(138.6, 122, 3, 172, 7, 1.6, { r: 1, className: "ink" }) + box(184.4, 122, 3, 172, 7, 1.6, { r: 1, className: "ink" });
	layer("tapebed", s);
	layer("tape", "");
}

// ---- the customer's systems ----
const INLET = [9.5, 30]; // where a system's cable plugs in, on its near left corner
const PEOPLE = 5;
const NEHA = 2;
const SYSTEMS = [
	{ id: "shop", c: -34, sock: 22, from: 25.2, label: "Shop database · Postgres" },
	{ id: "mailer", c: 62, sock: 60, from: 27, label: "Email tool · webhook" },
	{ id: "desk", c: 158, sock: 98, from: 29.4, label: "Support desk · web API" },
	{ id: "books", c: 254, sock: 0, from: 33.2, label: "Accounts · by hand" },
];
const X = 372;
const pegAt = (s, i) => [X + 60, s.c - 26 + i * 13];
const systemArt = {
	shop: (c) =>
		contact(X + 3, c - 21, 48, 48, 23, 8) + can(X + 24, c, 23, 8, 3, { steps: 56, className: "ink" }) +
		[0, 1, 2].map((i) => can(X + 24, c, 21, 11 + i * 12, 10, { steps: 56, bevel: 0.8 }) + line(band(X + 24, c, 21, 18.6 + i * 12), "faint") + (() => {
			const [lx, ly] = iso([X + 24 + 21 * Math.cos(1.2), c + 21 * Math.sin(1.2), 15 + i * 12], P);
			return `<circle class="lamp" cx="${lx.toFixed(1)}" cy="${ly.toFixed(1)}" r="1.9"/>`;
		})() + (i < 2 ? can(X + 24, c, 19, 21 + i * 12, 2, { steps: 56, className: "ink" }) : "")).join("") +
		line(ring(X + 24, c, 16, 45, P, 40), "lo") + can(X + 24, c, 4, 45, 2, { steps: 28, className: "ink" }),
	mailer: (c) => {
		const [x0, x1, y0, y1] = [X + 8.6, X + 39.4, c - 23.4, c + 25.4];
		return (
			contact(X + 4, c - 28, 44, 60, 4, 8) + box(X + 3, c - 30, 42, 60, 8, 4, { r: 3, className: "ink" }) + box(X + 6, c - 26, 34, 50, 12, 3.4, { r: 1 }) + box(X + 9, c - 23, 32, 50, 15.4, 3.4, { r: 1 }) + box(X + 6, c - 27, 33, 51, 18.8, 3.4, { r: 1 }) + box(X + 8, c - 24, 32, 50, 22.2, 3.8, { r: 1, tone: "hi" }) +
			line(onTop([[x0, y0], [X + 21, c - 3], [x0, y1]], 26, P), "lo") + `<path class="flap" d="${onTop([[x1, y0], [X + 20, c + 1], [x1, y1]], 26, P, true)}"/>`
		);
	},
	desk: (c) => {
		const f = X + 30;
		return (
			contact(X + 8, c - 17, 28, 38, 5, 8) + box(X + 9, c - 15, 22, 30, 8, 2.4, { r: 4, steps: 8 }) + box(X + 15, c - 5, 8, 10, 10.4, 11, { r: 2, className: "ink" }) + box(X + 14, c - 28, 16, 56, 19, 38, { r: 3, tone: "hi" }) +
			patch("right", f, c - 25.5, 22, 51, 32, "glass", 2.4) + patch("right", f, c - 23, 24.4, 46, 27.2, "screen", 1.4) +
			patch("right", f, c - 2, 41, 21, 7, "bubble", 2.4) + patch("right", f, c - 20, 31.4, 24, 7, "vio-fill", 2.4) + rule("right", f, c + 1, c + 15, 44.5, "mid") + `<path class="white-line" d="${pathOf([wallAt("right", f)(c - 17, 34.9), wallAt("right", f)(c - 1, 34.9)])}"/>` +
			box(X + 36, c - 17, 11, 34, 8, 2, { r: 1.4 }) + [0, 1, 2].map((k) => line(lineOnTop([X + 38.6 + k * 2.9, c - 14], [X + 38.6 + k * 2.9, c + 14], 10, P), "lo")).join("")
		);
	},
	// ring binders: a dark spine, pages between two boards
	books: (c) =>
		contact(X + 5, c - 27, 44, 58, 3, 8) + [0, 1, 2, 3].map((i) => {
			const [x, y, z] = [X + 6 + (i % 2) * 3, c - 27 + (i % 3) * 2, 8 + i * 9];
			return (
				box(x, y, 35, 51, z, 1.5, { r: 1.2, bevel: 0, className: i === 1 ? "ink" : "" }) + box(x + 1.6, y + 1.6, 31, 47.4, z + 1.5, 5.4, { r: 0.4, bevel: 0, tone: "lo" }) +
				[3, 4.6].map((k) => line(sideSeam({ x: x + 1.6, y: y + 1.6, w: 31, d: 47.4, r: 0.4 }, z + k, P, 4), "faint")).join("") + box(x, y, 35, 51, z + 6.9, 1.9, { r: 1.2, bevel: 0, className: i === 1 ? "ink" : "", tone: i === 3 ? "hi" : "mid" })
			);
		}).join("") + `<path class="plate" d="${planOutline({ x: X + 18, y: c - 13, w: 17, d: 26, r: 1.4 }, 43.8, P)}"/>` + line(joinPaths([23, 27, 31].map((k) => lineOnTop([X + k, c - 9], [X + k, c + (k === 31 ? 2 : 9)], 43.8, P))), "lo", { free: true }),
};
// One person in a system's records.
const person = (x, y, cls = "") =>
	can(x, y, 4, -6, 6, { steps: 28, className: cls, tone: "hi" }) + cone(x, y, 3.9, 0, 2, 13, { className: cls, tone: "hi" }) + can(x, y, 2.7, 12.6, 1.4, { steps: 24, className: cls, tone: "hi" }) + ball(x, y, 17.6, 3.7, { className: cls });
// A database nobody told Vowtro about. It is on the same server as the shop's, so one short cable joins them.
const FOUND = { x: X, y: -160, w: 60, d: 60, r: 5 };
const FOUND_AT = [X + 34, -130];
const FOUND_FROM = [X + 8.5, -108.5];
const FOUND_TO = [X + 38.5, -63];
{
	const [x, y] = FOUND_AT;
	let s = halo(FOUND.x, FOUND.y, FOUND.w, FOUND.d) + S(slab(FOUND, 0, 8, P, 8, 1), { tone: "mid", inner: line(sideSeam(FOUND, 2.2, P, 8), "lo") }) + screw(X + 6, -154, 8, 0.4) + screw(X + 54, -106, 8, 1.4);
	s += contact(x - 18, y - 16, 40, 40, 19, 8) + can(x, y, 19.6, 8, 3, { steps: 56, className: "ink" });
	for (const i of [0, 1]) s += can(x, y, 17.6, 11 + i * 12, 10, { steps: 56, bevel: 0.8 }) + line(band(x, y, 17.6, 18.6 + i * 12), "faint") + (i ? "" : can(x, y, 15.6, 21, 2, { steps: 56, className: "ink" }));
	s += line(ring(x, y, 13, 33, P, 40), "lo") + can(x, y, 4, 33, 2, { steps: 28, className: "ink" }) + socket(...FOUND_FROM, 8);
	layer("found", s);
	layer("found-lamps", [15, 27].map((z) => { const [lx, ly] = iso([x + 17.6 * Math.cos(1.2), y + 17.6 * Math.sin(1.2), z], P); return `<circle class="lamp" cx="${lx.toFixed(1)}" cy="${ly.toFixed(1)}" r="1.9"/>`; }).join(""));
	layer("found-flag", can(x, y, 1.3, 35, 27, { steps: 16, className: "ink" }) + ball(x, y, 63, 2.2, { className: "ink" }) + patch("right", x, y + 1.3, 47, 21, 14, "vio-fill", 1) + engrave(x, y + 11.5, 50.4, "right", "?", 10, "paper"));
}
for (const s of SYSTEMS) {
	const plan = { x: X, y: s.c - 38, w: 72, d: 76, r: 5 };
	let art = halo(plan.x, plan.y, plan.w, plan.d) + S(slab(plan, 0, 8, P, 8, 1), { tone: "mid", inner: line(sideSeam(plan, 2.2, P, 8), "lo") });
	art += (s.sock ? [[6, -32]] : [[6, -32], [6, 32]]).map(([dx, dy], i) => screw(X + dx, s.c + dy, 8, i + 0.5)).join("") + `<path class="tray" d="${planOutline({ x: X + 51, y: s.c - 34, w: 18, d: 68, r: 6 }, 8, P)}"/>`;
	art += systemArt[s.id](s.c - (s.id === "mailer" ? 6 : s.id === "desk" ? 4 : 0)) + (s.sock ? socket(X + INLET[0], s.c + INLET[1], 8) : "") + (s.id === "shop" ? socket(...FOUND_TO, 8) : "");
	for (let i = 0; i < PEOPLE; i++) {
		const [x, y] = pegAt(s, i);
		art += `<path class="cavity" d="${ring(x, y, 4.6, 8, P, 24)}"/>`;
		const peg = person(x, y, i === NEHA ? "vio" : "");
		if (i !== NEHA) art += `<g clip-path="url(#c-peg-${s.id}-${i})">${peg}</g>`;
		else art += `<g clip-path="url(#c-peg-${s.id}-${i})"><g id="f-peg-${s.id}">${peg}</g></g>`;
		art = clipOf(`c-peg-${s.id}-${i}`, cylinder(x, y, 4.6, 8, 90, P, 24).fill) + art;
	}
	layer(`sys-${s.id}`, art);
}

for (const s of SYSTEMS) {
	if (!s.sock) continue;
	// What has gone into the wall is clipped away.
	const outside = slabOf({ x: W + 1.5, y: s.sock - 6, w: 190, d: 12, r: 0 }, 23.6, 10.8, P, 1).fill;
	layer(
		`plug-${s.id}`,
		`<g clip-path="url(#c-plug-${s.id})"><g data-move>${box(W - 6, s.sock - 6, 10, 12, 23.6, 10.8, { r: 1, className: "ink" })}</g></g><g data-move>${
			box(W + 2.5, s.sock - 9, 17, 18, 21.5, 15, { r: 3, steps: 8, tone: "hi" }) +
			[7, 10.5, 14].map((k) => line(pathOf([[W + k, s.sock - 7.6, 36.5], [W + k, s.sock + 8.2, 36.5]].map((p) => iso(p, P))) + pathOf([wallAt("left", s.sock + 9)(W + k, 35.4), wallAt("left", s.sock + 9)(W + k, 22.4)]), "lo")).join("") +
			[[19.5, 5.4, 10.8], [22.9, 4.4, 8.8], [26.3, 3.4, 6.8]].map(([k, half, h]) => box(W + k, s.sock - half, 3.2, half * 2, 29 - h / 2, h, { r: 1, bevel: 0, className: "ink" })).join("")
		}</g>`,
		clipOf(`c-plug-${s.id}`, outside),
	);
	cable(`cable-${s.id}`);
	layer(`inlet-${s.id}`, upright(X + INLET[0], s.c + INLET[1], 8));
}

cable("foundcable");
layer("foundplug-0", upright(...FOUND_FROM, 8));
layer("foundplug-1", upright(...FOUND_TO, 8));

// A column someone adds later: one more disc on the shop's stack. It carries a flag until it has a rule.
{
	const [x, y] = [X + 24, SYSTEMS[0].c];
	const disc = (cls) => can(x, y, 19, 47, 2, { steps: 56, className: "ink" }) + can(x, y, 21, 49, 10, { steps: 56, bevel: 0.8, className: cls }) + can(x, y, 4, 59, 2, { steps: 28, className: "ink" });
	layer("column", disc("vio"));
	layer("column-masked", disc("ink") + [51.6, 53.8, 56].map((z) => line(band(x, y, 21, z), "faint")).join(""));
	const pole = can(x, y, 1.3, 61, 27, { steps: 16, className: "ink" }) + ball(x, y, 89, 2.2, { className: "ink" });
	layer("flag", pole + patch("right", x, y + 1.3, 73, 21, 14, "vio-fill", 1) + engrave(x, y + 11.5, 76.4, "right", "?", 10, "paper"));
}

// Cartridges that rise while the film talks about them.
const LIFTS = [
	{ i: 9, from: 88.9, to: 93.9, label: "Privacy notice" },
	{ i: 0, from: 234.1, to: 252.4, label: "Consent" },
];

// What happens to the machine, and when. `tape` counts the evidence entries of the recorded request.
const TURN = [131.8, 154.2];
const CALLS = {
	mailer: [108.8, 132.7, 151.3, 152.7, 155.2, 157.2, 158.4, 159.6],
	desk: [109.2, 145, 153.2, 157.1],
	shop: [109.6, 115.2, 144.7, 153, 156.9, 203.6, 227.6],
};
const TAPE = [100.6, 104.2, 106.2, 109.9, 110.3, 110.7, 111.1, 111.5, 111.9, 115.1, 126.6, 127.4, 128.4, 132.5, 134.8, 145.7, 146, 152.3, 153.7, 154, 154.2, 154.9, 156.7, 157.9, 158.1, 158.4, 159.5, 160.6, 161.1];
const LOWER = -9;
const PEGS = {
	shop: (t) => [LOWER * at(t, 110.5, 0.6), 1],
	desk: (t) => [LOWER * at(t, 110.1, 0.6), 1],
	books: () => [0, 1],
	mailer: (t) => {
		if (t < 133.6) return [LOWER * at(t, 109.7, 0.6), 1];
		if (t < 150.2) return [mix(LOWER, 46, at(t, 133.6, 1, both)), 1 - at(t, 134, 0.6)];
		if (t < 156.1) return [mix(46, 0, at(t, 150.2, 0.8, both)) + LOWER * at(t, 153.5, 0.6), at(t, 150.2, 0.4)];
		return [mix(LOWER, 46, at(t, 156.1, 1, both)), 1 - at(t, 156.5, 0.6)];
	},
};
// The dial shows the three waits, starts over, and starts over again when the data comes back.
const DIAL_STOPS = [[143.8, 0], [144.6, 0], [145.6, 1], [146.6, 2], [147.8, -1], [150, 0], [155.8, -1], [157.2, 0], [158.4, 1], [159.6, 2]];
const NEEDLE = (t) => {
	let n = 0;
	for (const [from, day] of DIAL_STOPS) if (t > from) n = mix(n, day < 0 ? 0 : DAYS[day], at(t, from, 0.8, both));
	return n;
};

// Where the banner sits on the page, and when: left, bottom, width, height. Nothing is asked again after the answer.
const PLACES = { corner: [39.5, 2.5, 26, 18], "bottom-left": [2.5, 2.5, 26, 18], bottom: [2.5, 2.5, 63, 9.5], right: [45, 2.5, 20.5, 36], center: [18.5, 10, 31, 20], top: [2.5, 29, 63, 9.5], done: [2.5, 2.5, 13, 4] };
// When the last scene starts, with every part back in view.
const LAST = 398.8;
const BANNER = [[68.4, "corner"], [73.5, "bottom-left"], [74.7, "bottom"], [75.8, "right"], [76.9, "center"], [77.9, "top"], [79, "corner"], [84.9, "done"]];

const block = (x0, x1, y0, y1, z0, z1) => [x0, x1].flatMap((x) => [y0, y1].flatMap((y) => [z0, z1].map((z) => iso([x, y, z], P))));
const APP = block(0, W, 0, D, -14, TOP);
const LOADED = block(0, W, 0, D, -14, 101);
const TRAY = block(-132, 256, -14, 134, -14, TOP);
const FRONT = block(74, 188, 121, 297, 0, 28);
const DRUM = block(-110, -22, 16, 104, 0, 78);
const PORTS = block(165, W, 0, D, 0, 101);
const systems = (from, to) => block(372, 444, from, to, 0, 56);
const WEBSITE = block(-176, -82, 194, 242, 0, 76);
const FOUND_BOX = block(372, 432, -160, -100, 0, 66);
const WHOLE = [...WEBSITE, ...FOUND_BOX, ...LOADED, ...TRAY, ...DRUM, ...FRONT, ...systems(-72, 292), ...block(12, 64, 302, 336, 0, 60), ...block(56, 280, -193, -143, 0, 44)];
// The banner on the website's screen: box number k, n of the way there from the one before.
function bannerSvg(k, n) {
	const name = BANNER[n < 0.5 && k ? k - 1 : k][1];
	const to = PLACES[BANNER[k][1]];
	const from = k ? PLACES[BANNER[k - 1][1]] : [to[0], to[1] - 6, to[2], to[3]];
	const [x, z, w, h] = to.map((v, i) => mix(from[i], v, n));
	const on = (u, v, a, b, cls, r = 0.8) => patch("left", WEB_FACE, PAGE.u + u, PAGE.z + v, a, b, cls, Math.min(r, a / 2.01, b / 2.01));
	const dark = BANNER[k][1] === "center" ? n : k && BANNER[k - 1][1] === "center" ? 1 - n : 0;
	const words = k ? Math.abs(2 * n - 1) : n;
	let s = dark ? `<g style="opacity:${0.45 * dark}">${on(0, -3, PAGE.w, PAGE.h + 3.4, "ink-fill", 1)}</g>` : "";
	s += `<g style="opacity:${k ? 1 : n}">${on(x + 0.8, z - 0.9, w, h, "banner-shadow", 1.6)}${on(x, z, w, h, "banner", 1.6)}<g style="opacity:${words}">`;
	const top = z + h;
	if (name === "done") s += on(x + 2, z + 1.4, w - 4, 1.2, "ink-fill");
	else if (w > 45) s += on(x + 3, top - 4, 15, 1.7, "ink-fill") + [6.4, 8].map((d, i) => on(x + 3, top - d, 27 - i * 9, 0.9, "slot")).join("") + [0, 1].map((i) => on(x + w - 27 + i * 12.4, z + 2.8, 11.4, 4, "vio-fill", 1)).join("");
	else {
		const b = (w - 6.4) / 2;
		s += on(x + 2.6, top - 4.2, w * 0.55, 1.7, "ink-fill") + [6.8, 8.6].map((d, i) => on(x + 2.6, top - d, (w - 5.2) * (i ? 0.7 : 1), 0.9, "slot")).join("") + [0, 1].map((i) => on(x + 2.6 + i * (b + 1.2), z + 2.6, b, 4, "vio-fill", 1)).join("");
		if (h > 30) s += [0, 1, 2].map((i) => on(x + 2.6, top - 15 - i * 5, 2.6, 2.6, i ? "field" : "ink-fill", 0.5) + on(x + 6.6, top - 14.2 - i * 5, 9 - i, 1, "slot")).join("");
	}
	return `${s}</g></g>`;
}

/**
 * Draws the machine into an svg and returns what moves it. With `whole`, every part is there from the start.
 * The film builds the machine up, so without it a part only appears once the story gets to it.
 */
function drawMachine(svg, { whole = false } = {}) {
	const shine = (id, light, mid, dark) => `<radialGradient id="ball-${id}" cx=".36" cy=".3" r=".78"><stop offset="0" stop-color="${light}"/><stop offset=".45" stop-color="${mid}"/><stop offset="1" stop-color="${dark}"/></radialGradient>`;
	const flat = (id, from, to) => `<linearGradient id="${id}" x1=".1" y1="0" x2=".9" y2="1"><stop offset="0" stop-color="${from}"/><stop offset="1" stop-color="${to}"/></linearGradient>`;
	// Safari ignores CSS blur() inside an SVG, and draws these.
	const soft = (by) => `<filter id="m-soft-${by}" x="-50%" y="-50%" width="200%" height="200%" color-interpolation-filters="sRGB"><feGaussianBlur stdDeviation="${by}"/></filter>`;
	svg.innerHTML = `<defs>${shine("paper", "#fff", "#eeeae3", "#c6bdb5")}${shine("ink", "#8b7aa3", "#46345d", "#211433")}${shine("vio", "#c3a3ff", "#7a3ee0", "#4a1b9a")}${flat("m-top", "#fffefb", "#f4f0e9")}${flat("m-top-ink", "#5d4a75", "#43315a")}${flat("m-top-vio", "#a878f6", "#8449e2")}${flat("m-glass", "#4a3862", "#241636")}${[4, 5, 9].map(soft).join("")}</defs><g id="camera">${layers.join("")}</g>`;
	const part = (id) => svg.querySelector(`#f-${id}`);
	const show = (el, alpha, by) => {
		el.style.display = alpha <= 0.001 ? "none" : "";
		el.style.opacity = alpha >= 0.999 ? "" : alpha;
		if (by) el.setAttribute("transform", move(by));
	};

	const DOTS = 6;
	svg.querySelectorAll("[data-pulses]").forEach((g) => (g.innerHTML = '<circle class="pulse"/>'.repeat(DOTS)));
	function drawCable(id, pts, alpha, pulses) {
		const g = part(id);
		show(g, alpha);
		if (alpha <= 0.001) return;
		const flat = pts.map((p) => iso(p, P));
		const d = pathOf(flat);
		// The others hang behind the console, where no shadow shows.
		const ground = id.startsWith("cable") ? pathOf(pts.filter(([x]) => x > 262 && x < 368).map(([x, y]) => iso([x, y, 0], P))) : id === "webcable" ? pathOf(pts.filter(([, y]) => y > 140 && y < 190).map(([x, y]) => iso([x, y, 0], P))) : "";
		for (const p of g.querySelectorAll(":scope > path")) p.setAttribute("d", p.classList.contains("cable-shadow") ? ground : d);
		g.querySelectorAll("circle").forEach((c, i) => {
			const n = pulses[Math.floor(i / 3)];
			const lag = n === undefined ? -1 : n - (i % 3) * 0.045;
			const on = n !== undefined && n > 0 && n < 1 && lag > 0;
			c.style.display = on ? "" : "none";
			if (!on) return;
			const k = lag * 40;
			const a = flat[Math.floor(k)];
			const b = flat[Math.min(40, Math.floor(k) + 1)];
			c.setAttribute("cx", mix(a[0], b[0], k % 1));
			c.setAttribute("cy", mix(a[1], b[1], k % 1));
			c.setAttribute("r", 4.4 - (i % 3) * 1.1);
		});
	}
	const born = (t, from, len, ease) => (whole ? 1 : at(t, from, len, ease));
	// Some parts leave again while they are out of the picture, and come back for the last scene.
	const there = (t, from, to) => (whole ? 1 : at(t, from, 0.5) - at(t, to, 0.5) + at(t, LAST, 0.5));

	return function seek(t) {
		// scene 1 and 2: the tray, the app, then its database docks
		const land = at(t, 0.5, 1.1);
		for (const id of ["app", "dial", "jacks"]) show(part(id), at(t, 0.5, 0.5), [0, 0, 60 * (1 - land)]);
		show(part("tray"), at(t, 0.1, 0.6), [0, 0, 0]);
		const dock = at(t, 12, 1.4, both);
		show(part("drum"), at(t, 11.6, 0.5), [-85 * (1 - dock), 0, 0]);
		for (const id of ["desk", "key", "tapebed", "tape"]) show(part(id), at(t, 2 + (id[0] === "t" ? 0.5 : 0), 0.5), [0, 34 * (1 - at(t, 2 + (id[0] === "t" ? 0.5 : 0), 0.9)), 0]);

		// a cable joins it to the app, once it has docked
		const joined = at(t, 13.3, 0.4);
		const lower = 34 * (1 - at(t, 13.4, 0.8, both));
		for (const id of ["dbplug-0", "dbplug-1"]) show(part(id), joined, [0, 0, lower]);
		const ends = [[...DB_FROM, 53 + PLUG - 0.6 + lower], [...DB_TO, TOP + PLUG - 0.6 + lower]];
		const busy = (t > 14.6 && t < 20.4) || (t > 178.2 && t < 193.6) || t > LAST;
		drawCable("dbcable", curve(ends[0], [DB_FROM[0] + 2, DB_FROM[1] + 2, 126 + lower], [DB_TO[0] - 1, DB_TO[1] - 1, 158 + lower], ends[1]), joined, busy ? [both((t * 0.55) % 1)] : []);

		// its shelves light up while the film looks inside
		svg.querySelectorAll(".drum-glow").forEach((g, i) => (g.style.opacity = t > 177.7 && t < 194.2 ? 0.5 + 0.5 * Math.sin(t * 3 - i * 1.4) : 0));

		// scene 3: systems rise, then their plugs go in
		for (const s of SYSTEMS) {
			const up = at(t, s.from, 0.9);
			show(part(`sys-${s.id}`), at(t, s.from, 0.5), [26 * (1 - up), 0, 0]);
			const [z, alpha] = PEGS[s.id](t);
			show(part(`peg-${s.id}`), alpha, [0, 0, z]);
			if (!s.sock) continue;
			const push = 58 * (1 - at(t, s.from + 0.9, 0.9, both));
			const seen = at(t, s.from + 0.4, 0.4);
			show(part(`plug-${s.id}`), seen);
			part(`plug-${s.id}`).querySelectorAll("[data-move]").forEach((g) => g.setAttribute("transform", move([push, 0, 0])));
			const aside = 26 * (1 - up);
			const drop = 30 * (1 - at(t, s.from + 0.7, 0.7, both));
			show(part(`inlet-${s.id}`), seen, [aside, 0, drop]);
			const from = [W + 28.6 + push, s.sock, 29];
			const to = [X + INLET[0] + aside, s.c + INLET[1], 8 + PLUG - 0.6 + drop];
			const n = (from2) => (t - from2) / 1;
			const calls = CALLS[s.id].filter(Boolean).map(n);
			const idle = t > LAST ? [((t * 0.45 + s.sock * 0.01) % 1)] : [];
			const live = [...calls.filter((c) => c > 0 && c < 1), ...calls.map((c) => 2.05 - c).filter((c) => c > 0 && c < 1), ...idle];
			drawCable(`cable-${s.id}`, curve(from, [from[0] + 44, s.sock, 22], [to[0] - 18, to[1] - 6, 66 + drop], to), seen, live.map(both));
		}

		// the new column lands, waves its flag, and turns dark once it is masked
		const masked = at(t, 228.6, 0.5);
		const landed = [0, 0, 44 * (1 - at(t, 196.6, 0.9, both))];
		show(part("column"), masked < 1 ? at(t, 196.6, 0.3) : 0, landed);
		show(part("column-masked"), masked);
		const wave = at(t, 204.2, 0.6) * (1 - at(t, 224.6, 0.4));
		show(part("flag"), wave, [0, 0, -14 * (1 - wave)]);

		// scene 4: cartridges. The ones that wait stay raised until they are needed.
		for (const c of CARTS) {
			const g = part(`cart-${c.i}`);
			const wait = c.seats ? 20 * (1 - (c.seats < t ? at(t, c.seats, 0.7, both) : 0)) : 0;
			const raised = LIFTS.reduce((n, l) => (l.i === c.i ? n + 26 * (at(t, l.from, 0.7, both) - at(t, l.to, 0.6, both)) : n), 0);
			show(g, born(t, c.from, 0.1));
			g.querySelector("[data-move]").setAttribute("transform", move([0, 0, mix(110, wait, born(t, c.from, 0.85)) + raised]));
		}

		// scene 5: the request
		const kiosk = born(t, 95.1, 0.8);
		for (const id of ["rail", "post", "kiosk", "arm", "fork", "fork-near"]) show(part(id), born(t, 95.1, 0.5), [0, 40 * (1 - kiosk), 0]);
		// It leaves while it is out of the picture, so no half of it shows beside the tape.
		if (!whole && t > 161.2 && t < LAST + 1) show(part("kiosk"), 1 - at(t, 161.2, 0.5) + at(t, LAST, 0.5));
		const y = 30 - 96 * at(t, 98.8, 1.8, both) - 112 * at(t, 104.9, 1.3, both);
		show(part("slip"), t < 106.4 ? at(t, 98.4, 0.4) : 0);
		part("slip").querySelector("[data-move]").setAttribute("transform", move([0, y, 0]));
		const lift = at(t, 104.2, 0.6, both) * (1 - at(t, 106.4, 0.6, both)) * 1.25;
		// The arm is a flat striped board that turns on the front of the post.
		{
			const [px, pz, y0, y1, len] = [7.5, 27, GATE + 6.6, GATE + 9.4, 59];
			const on = (k, up, dy) => iso([px + k * Math.cos(lift) - up * Math.sin(lift), dy, pz + k * Math.sin(lift) + up * Math.cos(lift)], P);
			const quad = (k0, k1, cls) => `<path class="${cls}" d="${pathOf([on(k0, 2.4, y1), on(k1, 2.4, y1), on(k1, -2.4, y1), on(k0, -2.4, y1)], true)}"/>`;
			const over = Math.tan(lift) < 0.8 ? 2.4 : -2.4; // the edge we can see: the upper one, until it stands steep
			const edge = pathOf([on(-9, over, y0), on(len - 3, over, y0), on(len - 3, over, y1), on(-9, over, y1)], true);
			const end = pathOf([on(len - 3, 2.4, y0), on(len - 3, 2.4, y1), on(len - 3, -2.4, y1), on(len - 3, -2.4, y0)], true);
			const stripes = Array.from({ length: 5 }, (_, i) => quad(9 + i * 10, Math.min(14 + i * 10, len - 3), "ink-fill")).join("");
			const [hx, hy] = [sideRing([px, y1 + 0.4, pz], 5, "y", P), sideRing([px, y1 + 0.4, pz], 1.8, "y", P)];
			part("arm").innerHTML =
				`<path class="contact" style="opacity:${0.3 * (1 - lift / 1.25)}" d="${planOutline({ x: 24, y: y0 - 1, w: 26, d: 5, r: 1 }, 11, P)}"/>` +
				`<path class="board-side" d="${edge}"/><path class="board-side" d="${end}"/>${quad(-9, len - 3, "board")}${stripes}${quad(-9, len - 3, "board-line")}<path class="hub" d="${hx}"/><path class="lamp" d="${hy}"/>`;
		}

		// scenes 7 and 8: the key, turned by a person each time
		const turned = TURN.reduce((n, from) => n + at(t, from, 0.7, both) - at(t, from + 2, 0.7, both), 0);
		const ang = turned * (Math.PI / 2);
		const turn = ([px, py]) => [KEY[0] + px * Math.cos(ang) - py * Math.sin(ang), KEY[1] + px * Math.sin(ang) + py * Math.cos(ang)];
		const cls = turned > 0.5 ? "vio" : "";
		const shaft = S(solid([[-3, -1.6], [3, -1.6], [3, 1.6], [-3, 1.6]].map(turn), 33, 9), { className: cls });
		// The bow is a flat ring, standing up. We see its near face, its rim, and through the hole.
		const near = Math.cos(ang) - Math.sin(ang) >= 0 ? 1.9 : -1.9;
		const loop = (r, side, squash = 1) => Array.from({ length: 40 }, (_, i) => iso([...turn([r * Math.cos((i * Math.PI) / 20), side]), 50 + r * squash * Math.sin((i * Math.PI) / 20)], P));
		const [face, back, hole, far] = [loop(11, near, 0.9), loop(11, -near, 0.9), loop(4.4, near), loop(4.4, -near)];
		const rim = pathOf(convexHull([...face, ...back]), true);
		part("key").innerHTML = `${shaft}<clipPath id="c-hole"><path d="${pathOf(hole, true)}"/></clipPath><g class="keybow ${cls}"><path class="rim" d="${rim}"/><path class="near" d="${pathOf(face, true)}"/><path class="rim" d="${pathOf(hole, true)}"/><path class="through" clip-path="url(#c-hole)" d="${pathOf(far, true)}"/><path class="edge" d="${pathOf(hole, true)}"/><path class="edge" d="${rim}"/></g>`;

		part("needle").setAttribute("d", (() => {
			const n = NEEDLE(t) * 2 * Math.PI;
			const p = (r, side) => [DIAL[0] + Math.sin(n) * r + Math.cos(n) * side, DIAL[1] - Math.cos(n) * r + Math.sin(n) * side];
			return onTop([p(-6, -1.5), p(-6, 1.5), p(9.6, 0.5), p(9.6, -0.5)], 72.4, P, true);
		})());

		// the tape: one row per entry, each joined to the one before
		const fed = TAPE.reduce((n, from) => n + at(t, from, 0.35), 0);
		if (fed > 0.01) {
			const GAP = 5.7; // the longest tape that still fits its bed
			const end = D + 1 + fed * GAP + 3;
			let s = S(slab({ x: 143, y: D + 1, w: 40, d: end - D - 1, r: 0.6 }, 7, 0.8, P, 2), { tone: "hi", crease: "none" });
			const rows = Math.ceil(fed);
			const rowY = (i) => D + 1 + (fed - i) * GAP + 1;
			const glow = t > 164.2 ? ((t - 164.2) * 5) % 34 : -9;
			for (let i = 0; i < rows; i++) {
				const ry = rowY(i) - 4;
				if (ry < D + 2) continue;
				s += line(lineOnTop([155, ry], [168 + ((i * 7) % 11), ry], 7.8, P), "mid", { free: true });
				if (i + 1 < rows && ry - GAP > D + 1) s += line(lineOnTop([149, ry - 1.8], [149, ry - GAP + 1.8], 7.8, P), "mid");
				s += `<path class="seal${Math.abs(glow - i) < 1.6 || (i === rows - 1 && t < 162.2) ? " on" : ""}" d="${ring(149, ry, 1.9, 7.8, P, 16)}"/>`;
			}
			part("tape").innerHTML = s;
		} else part("tape").innerHTML = "";

		// scene 10: what it tells others
		OUTS.forEach((o, i) => {
			const up = born(t, o.from, 0.8);
			const drop = 15 * (1 - born(t, o.from + 0.4, 0.8, both));
			show(part(`out-${o.id}`), born(t, o.from, 0.5), [0, -26 * (1 - up), 0]);
			const jack = 175 + i * 14.5 + 4.5;
			for (const id of [`outplug-${i}`, `outjack-${i}`]) show(part(id), born(t, o.from + 0.2, 0.4), id[3] === "j" ? [0, -26 * (1 - up) + drop * 0.7, 0] : [0, 0, drop]);
			const from = [jack, 13, 64 + PLUG - 0.6 + drop];
			const to = [o.x - 14.8, OUT_FRONT + 17.4 - 26 * (1 - up) + drop * 0.7, 6.2];
			const go = ((t - o.from - 1.4) / 1.6) % 1;
			const n = t > o.from + 1.4 ? (o.id === "ai" ? 1 - go : go) : undefined;
			// up out of the jack, then straight into the plug: the pull stays small so that no two cables cross
			drawCable(`outcable-${i}`, curve(from, [jack, 13, from[2] + 28], [to[0], to[1] + 42, 6.2], to), born(t, o.from + 0.2, 0.4), n === undefined ? [] : [both(n)]);
		});

		// a database nobody told it about: it is flagged, then put on the map, and a short cable joins it
		const came = there(t, 40.2, 56.8);
		const met = at(t, 49.6, 0.4);
		const sink = 26 * (1 - at(t, 49.7, 0.7, both));
		const rise = [0, 0, whole ? 0 : -26 * (1 - at(t, 40.2, 0.9))];
		show(part("found"), came, rise);
		show(part("found-lamps"), came * met, rise);
		const asks = at(t, 42.6, 0.6) * (1 - met);
		show(part("found-flag"), asks, [0, 0, -14 * (1 - asks)]);
		for (const i of [0, 1]) show(part(`foundplug-${i}`), came * met, [0, 0, sink]);
		const hop = [[...FOUND_FROM, 8 + PLUG - 0.6 + sink], [...FOUND_TO, 8 + PLUG - 0.6 + sink]];
		drawCable("foundcable", curve(hop[0], [hop[0][0], hop[0][1] + 6, hop[0][2] + 24], [hop[1][0], hop[1][1] - 6, hop[1][2] + 24], hop[1]), came * met, t > 50.4 && t < 56 ? [both(((t - 50.4) / 1.6) % 1)] : []);

		// the website: its banner moves from place to place, and a script only starts once it may
		const site = there(t, 67.3, 94.7);
		const slide = [whole ? 0 : -30 * (1 - at(t, 67.3, 0.9)), 0, 0];
		for (const id of ["web", "web-banner", "web-switches"]) show(part(id), site, slide);
		const wired = whole ? 1 : at(t, 68.1, 0.4);
		const down = whole ? 0 : 26 * (1 - at(t, 68.2, 0.8, both));
		for (const i of [0, 1]) show(part(`webplug-${i}`), Math.min(site, wired), [0, 0, down]);
		const reach = [[...WEB_FROM, 10 + PLUG - 0.6 + down], [...WEB_TO, PLUG - 0.6 + down]];
		const told = [1 - (t - 69.2) / 1.2, (t - 85.4) / 1.3].filter((n) => n > 0 && n < 1); // the banner comes, the answer goes
		drawCable("webcable", curve(reach[0], [reach[0][0] + 6, reach[0][1] - 8, 62 + down], [reach[1][0] - 4, reach[1][1] + 6, 56 + down], reach[1]), Math.min(site, wired), t > LAST ? [both((t * 0.4) % 1)] : told.map(both));
		if (site > 0) {
			let k = BANNER.findLastIndex(([from]) => t > from);
			if (whole && k < 0) k = BANNER.length - 1;
			part("web-banner").innerHTML = k < 0 ? "" : bannerSvg(k, whole && t < BANNER[0][0] ? 1 : at(t, BANNER[k][0], 0.6, both));
			part("web-switches").innerHTML = SCRIPTS.map((c, i) => {
				const on = i ? 0 : at(t, 85.4, 0.35, both);
				const foot = iso([c.x + 12, 228, 13], P);
				const tip = iso([c.x + mix(5, 19, on), 228, 24], P);
				const [bx, by] = tip;
				return `<path class="lever-edge" d="${pathOf([foot, tip])}"/><path class="lever" d="${pathOf([foot, tip])}"/><circle class="ball${on > 0.5 ? " vio" : ""}" cx="${bx.toFixed(2)}" cy="${by.toFixed(2)}" r="6" style="fill:url(#ball-${on > 0.5 ? "vio" : "paper"})"/><path class="seal${on > 0.5 ? " on" : ""}" d="${ring(c.x + 26, 228, 2.6, 13, P, 20)}"/>`;
			}).join("");
		}
	};
}

export { APP, at, BANNER, block, both, CALLS, CARTS, clamp, DIAL_STOPS, D, drawMachine, DRUM, FOUND_AT, FOUND_BOX, FRONT, GATE, LAST, LIFTS, LOADED, mix, out, OUT_Y, OUTS, P, PORTS, SYSTEMS, systems, TAPE, TOP, TRAY, TURN, W, WEBSITE, WHOLE, X };
