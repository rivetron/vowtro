import { useEffect, useRef } from "react";
import { type RequestDetail, useLoad } from "../api.ts";
import { Badge, Problem, StatusBadge } from "../ui.tsx";
import { away, day, KIND } from "../words.ts";
import type { FromPanel } from "./messages.ts";

type Card = {
	person: string;
	uses: {
		name: string;
		state: "agreed" | "withdrawn" | "stopped" | "never" | "other";
		at: string | null;
	}[];
	requests: Pick<
		RequestDetail,
		"id" | "ref" | "kind" | "status" | "due_at" | "created_at" | "closed_at"
	>[];
};

const STATE: Record<Card["uses"][number]["state"], [string, "good" | "bad" | "quiet"]> = {
	agreed: ["Said yes", "good"],
	withdrawn: ["Took it back", "bad"],
	stopped: ["Do not use", "bad"],
	never: ["No answer", "quiet"],
	other: ["No consent needed", "quiet"],
};

/** One customer, next to their details in the company's own platform. It only shows. The work happens in Vowtro. */
export function PersonCard({ error }: { error: string }) {
	const { data, error: failed } = useLoad<Card>("/panel/person", 15_000);
	const box = useRef<HTMLDivElement>(null);
	useEffect(() => {
		const el = box.current;
		if (!el) return;
		const watch = new ResizeObserver(() =>
			window.parent.postMessage(
				{ vowtro: "height", height: el.offsetHeight } satisfies FromPanel,
				"*"
			)
		);
		watch.observe(el);
		return () => watch.disconnect();
	}, []);
	return (
		<div ref={box} className="p-0.5">
			<section aria-label="Privacy" className="rounded-box border bg-card p-4">
				<h2 className="text-lg">Privacy</h2>
				<Problem text={error || failed} />
				{data && (
					<div className="mt-3 grid grid-cols-1 gap-4">
						{data.requests.length > 0 && (
							<ul className="divide-y border-y">
								{data.requests.map((r) => (
									<li
										key={r.id}
										className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1 py-2"
									>
										<div>
											<a
												className="font-semibold text-link underline underline-offset-4"
												href={`/requests/${r.id}`}
												target="_blank"
												rel="noreferrer"
											>
												{KIND[r.kind]}
												<span className="sr-only"> {r.ref}, opens Vowtro in a new tab</span>
											</a>
											<p className="text-sm text-quiet">
												{r.closed_at
													? `Finished ${day(r.closed_at)}`
													: `Answer by ${day(r.due_at)}, ${away(r.due_at)}`}
											</p>
										</div>
										<StatusBadge r={r} />
									</li>
								))}
							</ul>
						)}
						{data.uses.length > 0 ? (
							<ul className="grid gap-2">
								{data.uses.map((u) => {
									const [text, tone] = STATE[u.state];
									return (
										<li
											key={u.name}
											className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1"
										>
											<span>
												{u.name}
												{u.at && (
													<span className="block text-sm text-quiet">since {day(u.at)}</span>
												)}
											</span>
											<Badge tone={tone}>{text}</Badge>
										</li>
									);
								})}
							</ul>
						) : (
							<p className="text-quiet">Vowtro knows no uses of personal data yet.</p>
						)}
						{data.requests.length === 0 && (
							<p className="text-sm text-quiet">No privacy requests from this person.</p>
						)}
					</div>
				)}
			</section>
		</div>
	);
}
