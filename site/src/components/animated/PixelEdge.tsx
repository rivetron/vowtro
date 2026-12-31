"use client";

import { useEffect, useRef } from "react";
import { cx } from "@/utils/tailwind";
import { clamp, mix, readGrounds } from "./tones";

/** What meets here: paper above ink, ink above paper, or paper on both sides of a line */
type Kind = "to-ink" | "to-paper" | "line";

const SIZE = 24; // pixels from top to bottom
const FRAME_MS = 33;
const ROUND = 9; // seconds that a word stays as it is
const COVER = 0.7; // seconds to cover it, or to show it again

// Capitals of three by five pixels, for the words below
const LETTERS: Record<string, string> = {
	a: "### #.# ### #.# #.#",
	b: "##. #.# ##. #.# ##.",
	c: "### #.. #.. #.. ###",
	d: "##. #.# #.# #.# ##.",
	e: "### #.. ##. #.. ###",
	h: "#.# #.# ### #.# #.#",
	i: "### .#. .#. .#. ###",
	l: "#.. #.. #.. #.. ###",
	m: "#.# ### ### #.# #.#",
	n: "##. #.# #.# #.# #.#",
	o: "### #.# #.# #.# ###",
	p: "### #.# ### #.. #..",
	r: "##. #.# ##. #.# #.#",
	s: "### #.. ### ..# ###",
	t: "### .#. .#. .#. .#.",
	y: "#.# #.# .#. .#. .#.",
};
const WORDS = "name email phone address city card birthday orders salary photo".split(" ");

/** The rows of words: where each starts, and how much of it is covered. The closer to the ink, the more. */
const ROWS: Record<Kind, [y: number, covered: number][]> = {
	"to-ink": [
		[1, 0.12],
		[8, 0.5],
		[15, 0.88],
	],
	"to-paper": [
		[4, 0.88],
		[11, 0.5],
		[18, 0.12],
	],
	line: [
		[5, 0.35],
		[13, 0.6],
	],
};

/** A steady random number from 0 to 1 */
function noise(x: number, y: number) {
	const n = Math.sin(x * 127.1 + y * 311.7) * 43758.5453;
	return n - Math.floor(n);
}

// From paper to ink. The words stay quiet, and so do the bars where no ink begins.
const PAPER = 0;
const FAINT = 1;
const SOFT = 2;
const INK = 3;
function readShades(el: HTMLElement) {
	const [paper, ink] = readGrounds(el);
	return [0, 0.2, 0.38, 1].map((step) => mix(paper, ink, step));
}

const FALLBACK: Record<Kind, string> = {
	"to-ink": "bg-linear-to-b from-background from-87% to-foreground to-87%",
	"to-paper": "bg-linear-to-t from-background from-87% to-foreground to-87%",
	// It uses the empty space at the end of the section above
	line: "-mt-8",
};

/** The edge between two sections is a page being blacked out. Lines of personal data are covered word
    by word, and the closer they are to the ink, the more of them. */
export function PixelEdge({ kind }: { kind: Kind }) {
	const ref = useRef<HTMLCanvasElement>(null);

	useEffect(() => {
		const canvas = ref.current;
		const ctx = canvas?.getContext("2d");
		const box = canvas?.parentElement;
		if (!canvas || !ctx || !box) return;

		const still = matchMedia("(prefers-reduced-motion: reduce)").matches;
		let shades = readShades(canvas);
		let image = ctx.createImageData(1, SIZE);
		// Its place on the page, so that no two edges have the same words
		const first = Math.round(box.offsetTop);
		const bar = kind === "line" ? FAINT : INK;

		const put = (x: number, y: number, shade: number) => {
			if (x < 0 || y < 0 || x >= image.width || y >= SIZE) return;
			const [r, g, b] = shades[shade];
			const i = (y * image.width + x) * 4;
			image.data[i] = r;
			image.data[i + 1] = g;
			image.data[i + 2] = b;
			image.data[i + 3] = 255;
		};

		const drawWord = (
			word: string,
			left: number,
			top: number,
			covered: number,
			seed: number,
			t: number
		) => {
			const width = word.length * 4 - 1;
			const clock = t + noise(seed, 3) * ROUND;
			const round = Math.floor(clock / ROUND);
			const now = noise(seed, round) < covered;
			const before = noise(seed, round - 1) < covered;
			// The bar is drawn from left to right, and pulled off the same way
			const done = 1 - (1 - clamp((clock % ROUND) / COVER)) ** 3;
			const front = Math.round(done * (width + 2));
			for (let i = -1; i <= width; i++) {
				const hidden = i + 1 < front ? now : before;
				for (let j = -1; j < 6; j++) {
					if (hidden) put(left + i, top + j, bar);
					else if (LETTERS[word[i >> 2]]?.[j * 4 + (i & 3)] === "#" && (i & 3) < 3 && j >= 0)
						put(left + i, top + j, SOFT);
				}
			}
			return width + 5;
		};

		const draw = (t: number) => {
			const { width } = image;
			for (let x = 0; x < width; x++) {
				for (let y = 0; y < SIZE; y++) {
					const ink = kind === "to-ink" ? y > 20 : kind === "to-paper" && y < 3;
					put(x, y, ink ? INK : kind === "line" && y === 21 ? FAINT : PAPER);
				}
			}
			ROWS[kind].forEach(([y, covered], row) => {
				let x = -Math.floor(noise(first, row) * 12);
				let last = -1;
				for (let n = 0; x < width; n++) {
					const seed = first + row * 997 + n;
					// Never the same word twice in a row
					const pick = Math.floor(noise(seed, 7) * WORDS.length);
					last = pick === last ? (pick + 1) % WORDS.length : pick;
					x += drawWord(WORDS[last], x, y, covered, seed, t);
				}
			});
			ctx.putImageData(image, 0, 0);
		};
		const redraw = () => draw(still ? 0 : performance.now() / 1000);

		const resize = new ResizeObserver(() => {
			const pixel = box.clientHeight / SIZE;
			canvas.width = Math.ceil(box.clientWidth / pixel);
			canvas.height = SIZE;
			canvas.style.width = `${canvas.width * pixel}px`;
			image = ctx.createImageData(canvas.width, SIZE);
			redraw();
		});
		resize.observe(box);

		// next-themes flips a class on <html>
		const theme = new MutationObserver(() => {
			shades = readShades(canvas);
			redraw();
		});
		theme.observe(document.documentElement, { attributeFilter: ["class"] });

		let frame = 0;
		let last = 0;
		const loop = (ms: number) => {
			frame = requestAnimationFrame(loop);
			if (ms - last < FRAME_MS) return;
			last = ms;
			redraw();
		};
		const visible = new IntersectionObserver(([entry]) => {
			cancelAnimationFrame(frame);
			if (entry.isIntersecting && !still) frame = requestAnimationFrame(loop);
		});
		visible.observe(box);

		return () => {
			cancelAnimationFrame(frame);
			resize.disconnect();
			theme.disconnect();
			visible.disconnect();
		};
	}, [kind]);

	// A plain edge stands in for the canvas until it draws, and without JavaScript
	return (
		<div
			aria-hidden="true"
			className={cx("pointer-events-none relative h-12 overflow-hidden", FALLBACK[kind])}
		>
			<canvas
				ref={ref}
				className="absolute top-0 left-0 h-full max-w-none [image-rendering:pixelated]"
			/>
		</div>
	);
}
