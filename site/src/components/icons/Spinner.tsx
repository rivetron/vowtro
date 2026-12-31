import type { CSSProperties } from "react";
import { cx } from "@/utils/tailwind";

const RING = [
	[0, 0],
	[4, 0],
	[8, 0],
	[8, 4],
	[8, 8],
	[4, 8],
	[0, 8],
	[0, 4],
] as const;

/** Eight pixels that light up in turn, the same ones the product shows while it works. */
export function Spinner({ className }: { className?: string }) {
	return (
		<svg
			viewBox="0 0 11 11"
			width="1em"
			height="1em"
			fill="currentColor"
			aria-hidden="true"
			className={cx("spin", className)}
		>
			{RING.map(([x, y], i) => (
				<rect
					key={`${x}${y}`}
					x={x}
					y={y}
					width="3"
					height="3"
					style={{ "--i": i } as CSSProperties}
				/>
			))}
		</svg>
	);
}
