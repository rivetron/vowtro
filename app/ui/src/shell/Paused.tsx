import { call } from "../api.ts";
import { useCan, useCounts } from "../session.ts";
import { Button, Problem, useAction } from "../ui.tsx";
import { time } from "../words.ts";

/** Nobody should wonder why nothing is deleted, so this shows on every page while someone holds deletions back. */
export function Paused() {
	const { data, reload } = useCounts();
	const can = useCan("approver");
	const { busy, error, run } = useAction();
	const paused = data?.deletions_paused;
	if (!paused) return null;
	return (
		<section
			aria-label="Deletions are paused"
			className="mb-6 flex flex-wrap items-center gap-x-6 gap-y-3 rounded-box border-2 border-warn bg-card p-4 print:hidden"
		>
			<div className="min-w-0 grow basis-72">
				<p className="font-semibold">Deletions are paused</p>
				<p className="break-words text-quiet">
					{paused.reason.replace(/[.!]$/, "")}. {paused.by}, {time(paused.at)}.
				</p>
			</div>
			{can && (
				<Button
					look="plain"
					busy={busy}
					onClick={() =>
						run(async () => {
							await call("DELETE", "/deletions/pause");
							await reload();
						})
					}
				>
					Let deletions go on
				</Button>
			)}
			<Problem text={error} />
		</section>
	);
}
