import { MATCHES, type Place, RECORDS, START } from "./drawing";

/** The records the lens reads on its own, in this order. It comes across all three matches. */
const TOUR = [1, 8, 9, 4, 11, 16, 15, 18, 13, 20, 23, 17];
const READ = 0.75; // seconds on a record
const REST = 3.4; // seconds with everything found, before it starts over
const NEAR = 5; // how close to the middle of a record the lens has to be to read it

/** How the lens moves from record to record, and what it has found so far */
export function createSearch() {
	const at: Place = [...START];
	const speed: Place = [0, 0];
	const found = new Set<number>();
	/** How far each mark has faded in */
	const marks = new Map<number, number>();
	let stop = 0;
	let read = 0;
	let rested = 0;
	let glow = 0;
	/** The match that someone asked for */
	let asked: number | undefined;

	const next = () => MATCHES.find((i) => !found.has(i));

	return {
		at,
		marks,
		get glow() {
			return glow;
		},
		get found() {
			return found.size;
		},
		/** Someone wants the next match */
		ask() {
			if (next() === undefined) found.clear();
			rested = 0;
			asked = next();
		},
		/** Moves on by some seconds. True on the moment that it finds what someone asked for. */
		step(seconds: number, pointer?: Place) {
			const free = asked === undefined;
			const goal = free ? (pointer ?? RECORDS[TOUR[stop]]) : RECORDS[asked as number];
			// A spring without a bounce: it sets off gently and lands softly, also when the goal changes on the way
			const pull = free && pointer ? 13 : free ? 5.2 : 7;
			for (const i of [0, 1] as const) {
				const away = at[i] - goal[i];
				const lead = (speed[i] + pull * away) * seconds;
				const fade = Math.exp(-pull * seconds);
				speed[i] = (speed[i] - pull * lead) * fade;
				at[i] = goal[i] + (away + lead) * fade;
			}

			const under = RECORDS.findIndex(([x, y]) => Math.hypot(at[0] - x, at[1] - y) < NEAR);
			const slow = Math.hypot(...speed) < 30;
			let landed = false;
			if (slow && MATCHES.includes(under)) {
				found.add(under);
				if (under === asked) {
					asked = undefined;
					landed = true;
					read = 0;
					// The tour goes on from here
					stop = TOUR.indexOf(under);
				}
			}
			if (free && !pointer && slow && under === TOUR[stop]) {
				read += seconds;
				if (read > READ && next() !== undefined) {
					read = 0;
					stop = (stop + 1) % TOUR.length;
				}
			}
			if (next() === undefined) {
				rested += seconds;
				if (rested > REST) {
					rested = 0;
					found.clear();
				}
			}
			for (const i of MATCHES) {
				const mark = marks.get(i) ?? 0;
				marks.set(i, Math.min(1, Math.max(0, mark + (found.has(i) ? 1 : -1) * seconds * 4)));
			}
			const lit = marks.get(under) ?? 0;
			glow += (lit - glow) * Math.min(1, seconds * 8);
			return landed;
		},
	};
}
