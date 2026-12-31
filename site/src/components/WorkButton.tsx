import { Arrow } from "@/components/icons/Arrow";
import { Spinner } from "@/components/icons/Spinner";
import { Swap } from "@/components/Swap";
import { cx } from "@/utils/tailwind";

/**
 * A button for one of the examples: it says what comes next, and shows that Vowtro is at work.
 * Not `disabled` meanwhile, or someone on a keyboard would lose their place.
 */
export function WorkButton({
	labels,
	label,
	working,
	onClick,
	className,
}: {
	/** Every text it can have, so that it keeps one size */
	labels: readonly string[];
	label: string;
	working: boolean;
	onClick: () => void;
	className?: string;
}) {
	return (
		<button
			type="button"
			aria-disabled={working}
			aria-label={label}
			onClick={() => {
				if (!working) onClick();
			}}
			className={cx(
				"pill justify-between text-left aria-disabled:cursor-progress aria-disabled:active:transform-none",
				className
			)}
		>
			<span aria-hidden="true">
				<Swap all={labels} shown={label} />
			</span>
			<span className="disc">
				<span className={cx("swap", !working && "is-shown")}>
					<Arrow direction="right" />
				</span>
				<span className={cx("swap", working && "is-shown")}>
					<Spinner />
				</span>
			</span>
		</button>
	);
}
