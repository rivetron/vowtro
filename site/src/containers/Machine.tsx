"use client";

import "../../../docs/explainer/src/machine.css";
import { useEffect, useRef, useState } from "react";
import { Spinner } from "@/components/icons/Spinner";
import { Pills } from "@/components/Pills";
import { LiveSwap } from "@/components/Swap";
import { STEPS } from "@/data/data";

type Point = [number, number];
/** What the camera looks at, how far it is zoomed in, in that order. */
type View = [number, number, number];

const BASE = process.env.NEXT_PUBLIC_BASE_PATH ?? "";
const FLIGHT = 1300;
/** How long a finished step stays before the next one. */
const REST = 1300;
/** Parts that lead to a step when someone clicks them. */
const PARTS: Record<string, string> = {
	found: "find",
	web: "ask",
	slip: "verify",
	kiosk: "verify",
	rail: "verify",
	arm: "verify",
	post: "verify",
	sys: "stop",
	plug: "stop",
	desk: "approve",
	key: "approve",
	dial: "recheck",
	tape: "prove",
	tapebed: "prove",
};

async function load(svg: SVGSVGElement) {
	const [m, { ISO_CSS }] = await Promise.all([
		import("../../../docs/explainer/src/machine.mjs"),
		import("../../../docs/explainer/src/iso-kit.mjs"),
	]);
	const style = document.createElement("style");
	style.textContent = ISO_CSS;
	const pose = m.drawMachine(svg, { whole: true });
	svg.prepend(style);
	const room = m.block(120, 240, 0, 120, 0, 101);
	const shots: Record<(typeof STEPS)[number]["key"], Point[]> = {
		all: m.WHOLE,
		find: [...m.block(200, 240, 0, 120, 0, 60), ...m.systems(-72, 100), ...m.FOUND_BOX],
		ask: [...m.WEBSITE, ...m.block(-60, 20, 60, 134, 0, 60)],
		verify: [...m.block(0, 100, 60, 120, 0, 60), ...m.block(12, 64, 302, 336, 0, 64)],
		stop: [...room, ...m.systems(-72, 292)],
		approve: [...m.FRONT, ...room, ...m.systems(20, 104)],
		recheck: [...room, ...m.systems(-72, 196)],
		prove: [...m.FRONT, ...m.block(100, 240, 60, 120, 0, 60)],
	};
	return { pose, both: m.both, shots };
}
type Loaded = Awaited<ReturnType<typeof load>>;

function fit(points: Point[], width: number, height: number): View {
	const [xs, ys] = [points.map((p) => p[0]), points.map((p) => p[1])];
	const [x0, x1, y0, y1] = [Math.min(...xs), Math.max(...xs), Math.min(...ys), Math.max(...ys)];
	return [
		(x0 + x1) / 2,
		(y0 + y1) / 2,
		Math.min((width * 0.9) / (x1 - x0), (height * 0.86) / (y1 - y0)),
	];
}

/** Moves the machine. Everything in it follows from a time in the film, so a step is a stretch of that time. */
function run(svg: SVGSVGElement, { pose, both, shots }: Loaded, onEnd: () => void) {
	const camera = svg.querySelector("#camera") as SVGGElement;
	let step: (typeof STEPS)[number] = STEPS[0];
	let t: number = step.clip[0];
	let [from, to, at]: [View, View, View] = [
		[0, 0, 1],
		[0, 0, 1],
		[0, 0, 1],
	];
	let flight = 1;
	let rested = 0;
	let frame = 0;
	let last = 0;
	const still = matchMedia("(prefers-reduced-motion: reduce)");

	const draw = () => {
		const { clientWidth: w, clientHeight: h } = svg;
		const n = both(flight);
		at = to.map((v, i) => (from[i] as number) + (v - (from[i] as number)) * n) as View;
		camera.setAttribute(
			"transform",
			`translate(${w / 2} ${h / 2}) scale(${at[2]}) translate(${-at[0]} ${-at[1]})`
		);
		svg.style.setProperty("--line", Math.min(1, 0.35 + at[2] * 0.42).toFixed(2));
		pose(t);
	};
	const tick = (now: number) => {
		const passed = Math.min(50, now - last);
		last = now;
		flight = Math.min(1, flight + passed / FLIGHT);
		// The part starts to move once the camera is nearly there.
		if (flight > 0.7) t = Math.min(step.clip[1], t + (passed / 1000) * step.speed);
		if (t >= step.clip[1]) rested += passed;
		draw();
		if (rested < REST) frame = requestAnimationFrame(tick);
		else {
			frame = 0;
			onEnd();
		}
	};
	const resume = () => {
		if (frame || rested >= REST) return;
		last = performance.now();
		frame = requestAnimationFrame(tick);
	};
	const pause = () => {
		cancelAnimationFrame(frame);
		frame = 0;
	};
	const size = () => {
		svg.setAttribute("viewBox", `0 0 ${svg.clientWidth} ${svg.clientHeight}`);
		to = fit(shots[step.key], svg.clientWidth, svg.clientHeight);
		if (flight === 1) from = to;
		draw();
	};
	size();
	return {
		size,
		pause,
		resume,
		show(next: (typeof STEPS)[number]) {
			step = next;
			rested = 0;
			from = at;
			to = fit(shots[step.key], svg.clientWidth, svg.clientHeight);
			[t, flight] = still.matches ? [step.clip[1], 1] : [step.clip[0], 0];
			if (still.matches) {
				rested = REST;
				draw();
			}
		},
	};
}

/** The machine from the film, to look around in. It loads when it comes near and rests when out of sight. */
export function Machine() {
	const [chosen, setChosen] = useState(0);
	const [touring, setTouring] = useState(true);
	const [ready, setReady] = useState(false);
	const svg = useRef<SVGSVGElement>(null);
	const machine = useRef<ReturnType<typeof run>>(null);
	const inView = useRef(false);
	const ended = useRef(() => {});
	const step = STEPS[chosen] as (typeof STEPS)[number];

	ended.current = () => {
		if (touring) setChosen((i) => (i + 1) % STEPS.length);
	};

	useEffect(() => {
		const el = svg.current;
		if (!el) return;
		let gone = false;
		let asked = false;
		const near = new IntersectionObserver(
			([entry]) => {
				if (!entry?.isIntersecting || asked) return;
				asked = true;
				load(el).then((loaded) => {
					if (gone) return;
					machine.current = run(el, loaded, () => ended.current());
					setReady(true);
				});
			},
			{ rootMargin: "800px" }
		);
		const seen = new IntersectionObserver(
			([entry]) => {
				inView.current = !!entry?.isIntersecting;
				if (inView.current) machine.current?.resume();
				else machine.current?.pause();
			},
			{ threshold: 0.35 }
		);
		const resize = new ResizeObserver(() => machine.current?.size());
		near.observe(el);
		seen.observe(el);
		resize.observe(el);
		if (matchMedia("(prefers-reduced-motion: reduce)").matches) setTouring(false);
		return () => {
			gone = true;
			machine.current?.pause();
			for (const o of [near, seen, resize]) o.disconnect();
		};
	}, []);

	useEffect(() => {
		if (!ready) return;
		machine.current?.show(step);
		if (inView.current) machine.current?.resume();
	}, [ready, step]);

	const choose = (i: number) => {
		setTouring(false);
		setChosen(i);
		// Choosing the same step again plays it again.
		if (i === chosen) {
			machine.current?.show(step);
			machine.current?.resume();
		}
	};
	return (
		<div className="mt-[clamp(1.75rem,4vw,2.75rem)]">
			<fieldset className="flex flex-wrap items-center gap-x-6 gap-y-3">
				<legend className="sr-only">Choose a step</legend>
				<Pills names={STEPS.map((s) => s.name)} chosen={chosen} onChoose={choose} />
				<LiveSwap
					all={STEPS.map((s) => s.text)}
					shown={step.text}
					quiet={touring}
					className="min-w-0 flex-1 basis-72 leading-relaxed"
				/>
			</fieldset>
			<div className="fig mt-6">
				{/* biome-ignore lint/a11y/useKeyWithClickEvents: the same steps are buttons above */}
				<svg
					ref={svg}
					role="img"
					aria-label="Vowtro drawn as a machine. Your website and the request form are on the left, its cartridges and database in the middle, your systems on the right, and a paper tape with the evidence in front."
					className="iso iso-svg machine h-[clamp(20rem,46vw,37rem)]! w-full transition-opacity duration-700 data-ready:opacity-100 opacity-0"
					data-ready={ready || undefined}
					onClick={(e) => {
						const id = (e.target as Element).closest("g[id^='f-']")?.id.slice(2) ?? "";
						const key = PARTS[id] ?? PARTS[id.split("-")[0] ?? ""];
						const i = STEPS.findIndex((s) => s.key === key);
						if (i >= 0) choose(i);
					}}
				/>
				{!ready && (
					<p className="loading absolute inset-0 flex items-center justify-center gap-3 text-sm text-muted-foreground">
						<Spinner className="size-4 text-accent" />
						Building the machine
					</p>
				)}
				<button
					type="button"
					className="absolute right-3 bottom-3 min-h-10 rounded-full border border-border bg-background px-4 text-sm font-medium hover:border-foreground sm:right-4 sm:bottom-4"
					onClick={() => {
						if (!touring) setChosen((i) => (i + 1) % STEPS.length);
						setTouring(!touring);
					}}
				>
					{touring ? "Stop the tour" : "Take the tour"}
				</button>
			</div>
			<p className="mt-4 text-sm leading-relaxed text-muted-foreground">
				Click a part to see what it does. Drawn with{" "}
				<a href={`${BASE}/licences/anatomy.txt`} className="underline underline-offset-4">
					Anatomy
				</a>
				.
			</p>
		</div>
	);
}
