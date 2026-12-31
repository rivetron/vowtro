import type { Purpose, System } from "../../api.ts";

export const purposeNode = (key: string) => `purpose:${key}`;
const OTHER = "Everything else";

export type Group = { id: string; name: string; systems: System[] };
export type Link = { from: string; to: string; kind: "why" | "flow"; quiet: boolean };

/** Systems that receive data from another one go in their own lane, so that arrows run left to right. */
export function lanes(systems: System[]) {
	const receives = new Set(systems.flatMap((s) => s.links_to));
	const lane = (n: number, list: System[]): Group[] => {
		const names = [...new Set(list.map((s) => s.area || OTHER))].sort((a, b) =>
			a === OTHER ? 1 : b === OTHER ? -1 : a.localeCompare(b)
		);
		return names.map((name) => ({
			id: `group:${n}:${name}`,
			name,
			// The ones that feed the most others come first.
			systems: list
				.filter((s) => (s.area || OTHER) === name)
				.toSorted((a, b) => b.links_to.length - a.links_to.length),
		}));
	};
	return [
		lane(
			0,
			systems.filter((s) => !receives.has(s.id))
		),
		lane(
			1,
			systems.filter((s) => receives.has(s.id))
		),
	] as const;
}

/** Lines between what is on screen. A folded group stands in for its systems. */
export function links(systems: System[], purposes: Purpose[], groups: Group[], folded: string[]) {
	const node = new Map<string, string>();
	for (const g of groups)
		for (const s of g.systems) node.set(s.id, folded.includes(g.id) ? g.id : s.id);
	const second = new Set(systems.flatMap((s) => s.links_to));
	const out = new Map<string, Link>();
	const add = (l: Link) => {
		const id = `${l.from}>${l.to}`;
		if (l.from !== l.to && !out.has(id)) out.set(id, l);
	};
	// A purpose whose systems are all in the second lane would otherwise seem unused.
	const shows = (key: string) => systems.some((s) => !second.has(s.id) && s.purposes.includes(key));
	for (const s of systems) {
		const here = node.get(s.id);
		if (!here) continue;
		for (const key of s.purposes)
			if (purposes.some((p) => p.key === key))
				// These take the long way round, so they only show for what is pointed at.
				add({
					from: purposeNode(key),
					to: here,
					kind: "why",
					quiet: second.has(s.id) && shows(key),
				});
		for (const id of s.links_to) {
			const there = node.get(id);
			if (there) add({ from: here, to: there, kind: "flow", quiet: false });
		}
	}
	return [...out.values()];
}

export type Box = { x: number; y: number; w: number; h: number };
export type Path = Link & { id: string; d: string };

/** The boxes in "Where it lives", as one. */
export const MIDDLE = "middle lane";

/** A path through these points, with round corners. */
function rounded(points: [number, number][]) {
	let d = "";
	points.forEach(([x, y], i) => {
		const [before, after] = [points[i - 1], points[i + 1]];
		if (!before || !after) {
			d += `${i ? "L" : "M"}${x.toFixed(1)} ${y.toFixed(1)}`;
			return;
		}
		const near = ([px, py]: [number, number]) => {
			const far = Math.abs(px - x) + Math.abs(py - y);
			const r = Math.min(10, far / 2) / (far || 1);
			return `${(x + (px - x) * r).toFixed(1)} ${(y + (py - y) * r).toFixed(1)}`;
		};
		d += `L${near(before)}Q${x.toFixed(1)} ${y.toFixed(1)} ${near(after)}`;
	});
	return d;
}

/** Turns links into curves. Lines that share a side of a box are spread along it, in the order they leave. */
export function paths(all: Link[], boxes: Map<string, Box>): Path[] {
	const found = all.flatMap((l) => {
		const [a, b] = [boxes.get(l.from), boxes.get(l.to)];
		// Within a lane an arrow leaves and arrives on the right.
		return a && b ? [{ l, a, b, back: b.x < a.x + a.w, under: false }] : [];
	});
	// A reason for something in the last lane goes under the middle one, not through its boxes.
	const middle = boxes.get(MIDDLE);
	if (middle) for (const f of found) f.under = f.a.x < middle.x && f.b.x > middle.x + middle.w;
	const under = found.filter((f) => f.under).toSorted((f, g) => f.b.y - g.b.y || f.a.y - g.a.y);
	const mid = (b: Box) => b.y + b.h / 2;
	const ports = new Map<string, { key: string; at: number }[]>();
	const port = (side: string, key: string, at: number) =>
		ports.set(side, [...(ports.get(side) ?? []), { key, at }]);
	const LAST = 1e6;
	for (const { l, a, b, back, under } of found) {
		port(`${l.from}:out`, `${l.to}:${l.kind}`, mid(b) + (under ? LAST : 0));
		port(`${l.to}:${back ? "out" : "in"}`, `${l.from}:${l.kind}`, mid(a) + (under ? LAST : 0));
	}
	const y = (side: string, key: string, box: Box) => {
		const list = (ports.get(side) ?? []).toSorted((p, q) => p.at - q.at);
		const step = Math.min(11, (box.h - 18) / Math.max(1, list.length));
		return mid(box) + (list.findIndex((p) => p.key === key) - (list.length - 1) / 2) * step;
	};
	return found.map((f) => {
		const { l, a, b, back } = f;
		const x1 = a.x + a.w;
		const y1 = y(`${l.from}:out`, `${l.to}:${l.kind}`, a);
		const x2 = back ? b.x + b.w + 3 : b.x - (l.kind === "flow" ? 3 : 0);
		const y2 = y(`${l.to}:${back ? "out" : "in"}`, `${l.from}:${l.kind}`, b);
		const id = `${l.from}>${l.to}`;
		if (middle && f.under) {
			const i = under.indexOf(f);
			const step = Math.min(6, 24 / under.length);
			const down = middle.x - 10 - i * step;
			const along = middle.y + middle.h + 9 + i * step;
			const up = middle.x + middle.w + 10 + i * step;
			const points: [number, number][] = [
				[x1, y1],
				[down, y1],
				[down, along],
				[up, along],
				[up, y2],
				[x2, y2],
			];
			return { ...l, id, d: rounded(points) };
		}
		const reach = back
			? Math.min(30, 16 + Math.abs(y2 - y1) * 0.08)
			: Math.max(28, (x2 - x1) * 0.5);
		const c1 = back ? Math.max(x1, x2) + reach : x1 + reach;
		const c2 = back ? Math.max(x1, x2) + reach : x2 - reach;
		const n = (v: number) => v.toFixed(1);
		return {
			...l,
			id,
			d: `M${n(x1)} ${n(y1)}C${n(c1)} ${n(y1)} ${n(c2)} ${n(y2)} ${n(x2)} ${n(y2)}`,
		};
	});
}

/** What a person would search the map for. */
export const matches = (s: System, query: string) =>
	[s.name, s.area, s.description, s.database, ...s.data_fields]
		.join("\n")
		.toLowerCase()
		.includes(query.trim().toLowerCase());
