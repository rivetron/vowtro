import { axisVector, translateAlong } from "../../../../docs/explainer/src/iso-kit.mjs";
import {
	bench,
	CAMERA,
	can,
	circle,
	contact,
	dotAt,
	drum,
	flat,
	hang,
	knurled,
	label,
	line,
	outline,
	type Point3,
	patch,
	path,
	ruler,
	screw,
	screws,
	seam,
	seg,
	slab,
} from "./parts";

// ─── The field of records ───

const COLUMNS = 6;
const ROWS = 4;
const PITCH = 27;
const [LEFT, BACK] = [-69, -56];
export type Place = [number, number];
/** The middle of every record, row by row */
export const RECORDS = Array.from(
	{ length: COLUMNS * ROWS },
	(_, i): Place => [
		LEFT + ((i % COLUMNS) + 0.5) * PITCH,
		BACK + (Math.floor(i / COLUMNS) + 0.5) * PITCH,
	]
);
/** Where the lens stands when the page opens */
export const START = RECORDS[1];
/** The ones about the person we look for */
export const MATCHES = [8, 15, 23];
const FIRST = RECORDS[0];
const LAST = RECORDS[RECORDS.length - 1];

const BENCH = { x: -128, y: -94, w: 256, d: 188, r: 12 };
/** The beam stands this far behind the lens */
const REACH = 42;
const LENS = 31;
const GLASS = LENS + 7;
const POWER = 1.75;
const RADIUS = 23;

const times = (n: number, draw: (i: number) => string) =>
	Array.from({ length: n }, (_, i) => draw(i)).join("");
const [ox, oy] = flat([0, 0, 0]);
/** Copies of a drawing that was made around 0, 0 */
const copy = (id: string, [x, y]: Place, extra = "") => {
	const [px, py] = flat([x, y, 0]);
	return `<use href="#${id}" x="${(px - ox).toFixed(1)}" y="${(py - oy).toFixed(1)}"${extra}/>`;
};
const everyRecord = (plain: string, match: string) =>
	RECORDS.map(
		(at, i) =>
			copy(plain, at) +
			(MATCHES.includes(i) ? copy(match, at, ` data-match="${i}" opacity="0"`) : "")
	).join("");

/** A record on the field. A match has the same words in white, on purple. */
const record = (match: boolean) =>
	slab(-11, -11, 22, 22, 5, match ? 2.4 : 1.6, {
		material: match ? "violet" : "paper",
		r: 1.4,
		bevel: 0,
	}) +
	[-5, 0, 5]
		.map((y, i) => {
			const z = match ? 7.4 : 6.6;
			return seg([-7, y, z], [i === 2 ? 0.5 : 7, y, z], match ? "white" : "lo");
		})
		.join("");
/** The same record as the glass shows it, with words you can tell apart */
const page = (match: boolean) =>
	path(outline({ x: -11, y: -11, w: 22, d: 22, r: 1.7 }, GLASS), match ? "violet" : "plate") +
	[7.5, 4, 6.5, -0.9]
		.map((end, i) =>
			seg(
				[-7.5, -5.3 + i * 3.5, GLASS],
				[end, -5.3 + i * 3.5, GLASS],
				match ? "white" : i === 1 ? "accent" : "mid"
			)
		)
		.join("");

// ─── The machine ───

const field = () => {
	const [x, y, w, d] = [LEFT - 9, BACK - 8, COLUMNS * PITCH + 18, ROWS * PITCH + 16];
	return (
		contact(x, y + 2, w + 2, d + 4, 6) +
		slab(x, y, w, d, 0, 5, { material: "ink", r: 5 }) +
		line(outline({ x: x + 4, y: y + 4, w: w - 8, d: d - 8, r: 3 }, 5), "dim") +
		RECORDS.map(([a, b]) =>
			path(outline({ x: a - 12, y: b - 12, w: 24, d: 24, r: 2 }, 5), "hole")
		).join("")
	);
};
const rail = (y: number) =>
	contact(-116, y - 2, 236, 14, 2) +
	slab(-116, y, 232, 9, 0, 6, { material: "steel", r: 1.5 }) +
	seg([-114, y + 3, 6], [114, y + 3, 6]) +
	seg([-114, y + 6, 6], [114, y + 6, 6]) +
	times(8, (i) => screw(-102 + i * 29, y + 4.5, 6, i)) +
	[-121, 114]
		.map(
			(x) =>
				slab(x, y - 2, 7, 13, 0, 12, { material: "ink", r: 1.5 }) +
				screw(x + 3.5, y + 4.5, 12, x, 1.7)
		)
		.join("");
const post = (y: number) =>
	slab(-16, y - 4, 32, 17, 6, 9, { material: "ink" }) +
	screws({ x: -16, y: y - 4, w: 32, d: 17 }, 3.5, 15, 1.4) +
	slab(-7, y - 1, 14, 11, 15, 43) +
	seg([7, y + 4.5, 16], [7, y + 4.5, 58], "faint");
const beam = () => {
	const plan = { x: -6, y: -84, w: 12, d: 162, r: 2 };
	return (
		slab(plan.x, plan.y, plan.w, plan.d, 58, 11, { inner: seam(plan, 63.5) }) +
		times(29, (i) =>
			seg([6, -72 + i * 5, 58.6], [6, -72 + i * 5, i % 5 ? 60.2 : 61.8], i % 5 ? "lo" : "mid")
		) +
		times(7, (i) => screw(0, -64 + i * 22, 69, i)) +
		drum([0, -84, 63.5], 8, 14, "ink") +
		can(0, -75, 3, 69, 3, { material: "ink" })
	);
};
const lens = () => {
	const rim = circle(0, 0, RADIUS, GLASS);
	const shine = Array.from({ length: 12 }, (_, i): Point3 => {
		const a = 2.5 + i * 0.09;
		return [18.5 * Math.cos(a), 18.5 * Math.sin(a), GLASS];
	});
	return (
		path(circle(0, 0, 25, 7), "contact") +
		slab(-REACH + 10, -6, 6.5, 12, LENS + 1, 17, { material: "steel" }) +
		can(0, 0, 27.5, LENS, 7) +
		knurled(27.5, LENS + 1, LENS + 4.5, 72) +
		`<clipPath id="mg-lens"><path d="${rim}"/></clipPath>${path(rim, "hole")}` +
		`<g clip-path="url(#mg-lens)">${moving("seen", everyRecord("mg-page", "mg-page-match"))}</g>` +
		path(rim, "glass") +
		path(hang(shine), "shine") +
		times(6, (i) => {
			const a = (i / 6) * Math.PI * 2;
			return dotAt([25.3 * Math.cos(a), 25.3 * Math.sin(a), GLASS], 1.2);
		})
	);
};
const head = () => {
	const x = -REACH;
	return (
		slab(x + 6, -14, 13, 28, 47, 26, {
			material: "ink",
			inner: seam({ x: x + 6, y: -14, w: 13, d: 28, r: 2 }, 50, "dim"),
		}) +
		patch(x + 19, -9, 60, 18, 7, "plate") +
		label([x + 19, 0, 62], "right", "SEEK", 4.6) +
		dotAt([x + 19, 0, 54.5], 15, "glow", ' data-part="lamp" opacity="0"') +
		dotAt([x + 19, 0, 54.5], 3, "lamp-off") +
		dotAt([x + 19, 0, 54.5], 3, "lamp", ' data-part="lamp" opacity="0"') +
		slab(x + 7, -7, 11, 14, 73, 6, { material: "steel" }) +
		screws({ x: x + 7, y: -7, w: 11, d: 14 }, 2.4, 79, 1) +
		can(x + 12, 0, 2.6, 79, 2.4, { material: "ink" })
	);
};
const cable = ([x, y]: Place) => {
	const beamX = x - REACH;
	return hang([
		[beamX + 12, y, 81],
		[beamX + 11, y - 1, 88],
		[beamX + 3, (y - 75) / 2, 92 + (y + 72) * 0.09],
		[beamX, -74, 82],
		[beamX, -75, 72],
	]);
};

const DEFS =
	`<defs><radialGradient id="mg-glow"><stop offset="0" stop-color="#b48cf6" stop-opacity=".85"/><stop offset=".4" stop-color="#a274f2" stop-opacity=".3"/><stop offset="1" stop-color="#a274f2" stop-opacity="0"/></radialGradient>` +
	`<linearGradient id="mg-glass" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="#fff" stop-opacity=".62"/><stop offset=".45" stop-color="#d9c8fb" stop-opacity=".2"/><stop offset="1" stop-color="#b48cf6" stop-opacity=".38"/></linearGradient>` +
	// A copy only takes the styles of what is inside it, so each one brings the class along
	Object.entries({
		"mg-record": record(false),
		"mg-match": record(true),
		"mg-page": page(false),
		"mg-page-match": page(true),
	})
		.map(([id, body]) => `<g id="${id}" class="magnifier">${body}</g>`)
		.join("") +
	"</defs>";

/** Where everything that moves belongs when the lens is at a place */
function poseOf(at: Place) {
	const [cx, cy] = flat([0, 0, GLASS]);
	const [mx, my] = flat([at[0], at[1], GLASS]);
	return {
		gantry: translateAlong(CAMERA, [at[0] - REACH, 0, 0]),
		lens: translateAlong(CAMERA, [at[0], at[1], 0]),
		// The glass holds the whole field, enlarged around the point under its middle
		seen: `translate(${cx.toFixed(2)} ${cy.toFixed(2)}) scale(${POWER}) translate(${(-mx).toFixed(2)} ${(-my).toFixed(2)})`,
		cable: cable(at),
	};
}
const FIRST_POSE = poseOf(START);
const moving = (name: "gantry" | "lens" | "seen", body: string) =>
	`<g data-part="${name}" transform="${FIRST_POSE[name]}">${body}</g>`;

/** Every part, from back to front. Those that move are drawn at 0, 0 and carried to their place. */
export const ART = [
	DEFS,
	bench(BENCH, 11),
	field(),
	rail(-76),
	everyRecord("mg-record", "mg-match"),
	moving("gantry", post(-78)),
	slab(-112, 78, 224, 6.5, 0, 0.8, { r: 1, bevel: 0, crease: false }) + ruler(-108, 108, 78.4, 0.8),
	moving("lens", lens()),
	rail(66),
	moving("gantry", post(64) + beam()),
	moving("lens", head()),
	["edge", "body", "shine"]
		.map((name) => `<path class="cable cable-${name}" data-part="cable" d="${FIRST_POSE.cable}"/>`)
		.join(""),
].join("");

export const VIEW_BOX = (() => {
	const back: Point3 = [FIRST[0] - REACH, -98, 72];
	const points = [
		...[BENCH.x, BENCH.x + BENCH.w].flatMap((x) =>
			[BENCH.y, BENCH.y + BENCH.d].flatMap((y): Point3[] => [
				[x, y, 0],
				[x, y, -18],
			])
		),
		back,
		[FIRST[0] - REACH, -58, 100] as Point3,
	].map(flat);
	const [xs, ys] = [points.map((p) => p[0]), points.map((p) => p[1])];
	const [left, top] = [Math.min(...xs) + 16, Math.min(...ys) - 4];
	return [left, top, Math.max(...xs) - 16 - left, Math.max(...ys) + 4 - top]
		.map(Math.round)
		.join(" ");
})();

const [xAxis, yAxis] = [axisVector(CAMERA, [1, 0, 0]), axisVector(CAMERA, [0, 1, 0])];
/** Where the lens has to stand to show what lies at this point of the drawing */
export function placeAt(px: number, py: number): Place {
	const [cx, cy] = flat([0, 0, 6]);
	const [dx, dy] = [px - cx, py - cy];
	const det = xAxis[0] * yAxis[1] - xAxis[1] * yAxis[0];
	return within([(dx * yAxis[1] - dy * yAxis[0]) / det, (dy * xAxis[0] - dx * xAxis[1]) / det]);
}
const within = ([x, y]: Place): Place => [
	Math.min(LAST[0], Math.max(FIRST[0], x)),
	Math.min(LAST[1], Math.max(FIRST[1], y)),
];

/** Finds the moving parts, and returns the function that puts them in their place */
export function rig(svg: SVGSVGElement) {
	const all = (name: string) => [...svg.querySelectorAll(`[data-part="${name}"]`)];
	const [gantry, glass, cables, lamps] = ["gantry", "lens", "cable", "lamp"].map(all);
	const seen = all("seen")[0];
	const matches = [...svg.querySelectorAll<SVGElement>("[data-match]")];
	return (at: Place, marks: Map<number, number>, glow: number) => {
		const pose = poseOf(at);
		for (const el of gantry) el.setAttribute("transform", pose.gantry);
		for (const el of glass) el.setAttribute("transform", pose.lens);
		for (const el of cables) el.setAttribute("d", pose.cable);
		seen.setAttribute("transform", pose.seen);
		for (const el of lamps) el.setAttribute("opacity", glow.toFixed(2));
		for (const el of matches)
			el.setAttribute("opacity", (marks.get(Number(el.dataset.match)) ?? 0).toFixed(2));
	};
}
