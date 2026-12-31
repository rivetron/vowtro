import { useLayoutEffect, useRef } from "react";

/** Tells the box where its chosen item is, so that the fill can slide there (.glide in globals.css). */
export function useGlide<T extends HTMLElement>(chosen: unknown) {
	const ref = useRef<T>(null);
	useLayoutEffect(() => {
		const box = ref.current;
		if (!box) return;
		const place = () => {
			const on = box.querySelector<HTMLElement>(
				'[aria-pressed="true"], [aria-current="true"], :has(> :checked)'
			);
			if (!on) return box.removeAttribute("data-placed");
			const { offsetLeft: x, offsetTop: y, offsetWidth: w, offsetHeight: h } = on;
			box.style.cssText = `--x:${x}px;--y:${y}px;--w:${w}px;--h:${h}px`;
			box.dataset.placed = "";
		};
		place();
		const size = new ResizeObserver(place);
		for (const el of [box, ...box.children]) size.observe(el);
		return () => size.disconnect();
	}, [chosen]);
	return ref;
}
