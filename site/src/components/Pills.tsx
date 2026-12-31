import { useGlide } from "@/components/animated/useGlide";
import { cx } from "@/utils/tailwind";

/** A row of choices, of which one is on. */
export function Pills({
	names,
	chosen,
	onChoose,
	onNear,
}: {
	names: readonly string[];
	chosen: number;
	onChoose: (i: number) => void;
	/** Someone is about to choose this one, so it can start to load */
	onNear?: (i: number) => void;
}) {
	const ref = useGlide<HTMLDivElement>(chosen);
	return (
		<div
			ref={ref}
			className="glide flex flex-wrap gap-0.5 rounded-[1.5rem] border border-border bg-card/70 p-1"
		>
			{names.map((name, i) => (
				<button
					key={name}
					type="button"
					aria-pressed={i === chosen}
					onClick={() => onChoose(i)}
					onPointerEnter={onNear && (() => onNear(i))}
					onFocus={onNear && (() => onNear(i))}
					className={cx(
						"min-h-10 rounded-full px-3 text-sm sm:px-4 transition-colors duration-300",
						i === chosen
							? "bg-foreground text-background"
							: "text-muted-foreground hover:text-foreground"
					)}
				>
					{name}
				</button>
			))}
		</div>
	);
}
