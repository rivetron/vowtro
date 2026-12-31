import { cx } from "@/utils/tailwind";

/** One of several texts, in a space that fits the longest, so nothing below it moves when they change. */
export function Swap({ all, shown }: { all: readonly string[]; shown: string }) {
	return (
		<span className="grid">
			{[...new Set(all)].map((text) => (
				<span key={text} className={cx("swap", text === shown && "is-shown")}>
					{text}
				</span>
			))}
		</span>
	);
}

/** The same for words that say what is going on. Screen readers hear each new one, unless it is only a tour. */
export function LiveSwap({
	all,
	shown,
	quiet,
	className,
}: {
	all: readonly string[];
	shown: string;
	quiet?: boolean;
	className?: string;
}) {
	return (
		<div className={className}>
			<p aria-live={quiet ? "off" : "polite"} className="sr-only">
				{shown}
			</p>
			<p aria-hidden="true">
				<Swap all={all} shown={shown} />
			</p>
		</div>
	);
}
