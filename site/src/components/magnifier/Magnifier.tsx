"use client";

import "./magnifier.css";
import { type PointerEvent, useEffect, useRef } from "react";
import { ART, MATCHES, type Place, placeAt, rig, VIEW_BOX } from "./drawing";
import { createSearch } from "./search";

const status = (found: number) =>
	found === MATCHES.length
		? `All ${found} records about Ravi found`
		: `Looking for Ravi · ${found} of ${MATCHES.length} found`;

/** A lens on rails that reads one record after the other and marks those about one person. It goes
    where the mouse is, and a press sends it to the next match. */
export function Magnifier({ className }: { className?: string }) {
	const svgRef = useRef<SVGSVGElement>(null);
	const readout = useRef<HTMLSpanElement>(null);
	const spoken = useRef<HTMLOutputElement>(null);
	const pointer = useRef<Place>(undefined);
	const ask = useRef(() => {});

	useEffect(() => {
		const svg = svgRef.current;
		if (!svg) return;
		const still = matchMedia("(prefers-reduced-motion: reduce)").matches;
		const search = createSearch();
		const pose = rig(svg);
		const draw = () => {
			pose(search.at, search.marks, search.glow);
			if (readout.current) readout.current.textContent = status(search.found);
		};
		const tell = () => {
			if (spoken.current) spoken.current.textContent = status(search.found);
		};
		// Without motion, it goes straight to the next match
		const jump = () => {
			search.ask();
			for (let i = 0; i < 400 && !search.step(0.03); i++);
			for (let i = 0; i < 20; i++) search.step(0.03, search.at);
			draw();
		};
		ask.current = () => {
			if (!still) return search.ask();
			jump();
			tell();
		};
		if (still) jump();
		else draw();

		let frame = 0;
		let last = 0;
		const loop = (now: number) => {
			frame = requestAnimationFrame(loop);
			const seconds = Math.min(0.04, Math.max(0, now - last) / 1000);
			last = now;
			if (search.step(seconds, pointer.current)) tell();
			draw();
		};
		const visible = new IntersectionObserver(([entry]) => {
			cancelAnimationFrame(frame);
			if (!entry.isIntersecting || still) return;
			last = performance.now();
			frame = requestAnimationFrame(loop);
		});
		visible.observe(svg);
		return () => {
			cancelAnimationFrame(frame);
			visible.disconnect();
		};
	}, []);

	const follow = (event: PointerEvent) => {
		const matrix = svgRef.current?.getScreenCTM();
		if (event.pointerType !== "mouse" || !matrix) return;
		const { x, y } = new DOMPoint(event.clientX, event.clientY).matrixTransform(matrix.inverse());
		pointer.current = placeAt(x, y);
	};
	const leave = () => {
		pointer.current = undefined;
	};

	return (
		<div className={className}>
			<button
				type="button"
				className="magnifier block w-full rounded-card"
				onClick={() => ask.current()}
				onPointerMove={follow}
				onPointerLeave={leave}
			>
				<span className="sr-only">
					Find the next record about Ravi. A lens on rails reads records one by one, and marks the
					ones about them.
				</span>
				<svg
					ref={svgRef}
					viewBox={VIEW_BOX}
					aria-hidden="true"
					suppressHydrationWarning
					// biome-ignore lint/security/noDangerouslySetInnerHtml: drawn by us, no input
					dangerouslySetInnerHTML={{ __html: ART }}
				/>
				<span
					ref={readout}
					aria-hidden="true"
					className="label mt-2 block text-center normal-case! tabular-nums"
				>
					{status(0)}
				</span>
			</button>
			<output ref={spoken} className="sr-only" />
		</div>
	);
}
