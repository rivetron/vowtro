import { Link } from "react-router";
import { Card, cx } from "../../ui.tsx";
import { away, day } from "../../words.ts";

export type Due = { at: string; label: string; to: string };

const DAYS = 30;
const DAY = 86_400_000;
const midnight = (t: number) => new Date(t).setHours(0, 0, 0, 0);

/** What has to be finished in the next 30 days, on a line from today. */
export function Deadlines({ due, listed }: { due: Due[]; listed: Set<string> }) {
	const start = midnight(Date.now());
	const near = due.filter((d) => Date.parse(d.at) < start + (DAYS + 1) * DAY);
	// Those that wait for a person are listed with their dates at the top of the page.
	const rest = near.filter((d) => !listed.has(d.to));
	const marks = new Map<number, Due[]>();
	for (const d of near) {
		// Late ones gather at today.
		const n = Math.max(0, Math.round((midnight(Date.parse(d.at)) - start) / DAY));
		marks.set(n, [...(marks.get(n) ?? []), d]);
	}
	return (
		<Card title="Deadlines in the next 30 days">
			{near.length ? (
				<>
					<div aria-hidden="true" className="relative mx-3 mt-3 mb-7 h-6">
						<div className="absolute inset-x-0 top-1/2 h-px bg-line" />
						{[0, 7, 14, 21, 28].map((n) => (
							<span
								key={n}
								className="absolute top-1/2 h-2 w-px -translate-y-1/2 bg-line"
								style={{ left: `${(n / DAYS) * 100}%` }}
							>
								<span className="label absolute top-4 left-1/2 -translate-x-1/2 whitespace-nowrap normal-case">
									{n ? `${n} days` : "Today"}
								</span>
							</span>
						))}
						{[...marks].map(([n, list]) => (
							<span
								key={n}
								title={list.map((d) => d.label).join("\n")}
								className={cx(
									"absolute top-1/2 grid size-6 -translate-1/2 place-items-center rounded-full font-mono text-xs font-semibold ring-2 ring-card",
									n < 3
										? "bg-bad text-card"
										: n < 7
											? "bg-warn text-card"
											: "bg-accent text-on-accent"
								)}
								style={{ left: `${(n / DAYS) * 100}%` }}
							>
								{list.length}
							</span>
						))}
					</div>
					<ul className="-mx-2 empty:hidden">
						{rest.slice(0, 5).map((d) => {
							const late = Date.parse(d.at) < Date.now();
							return (
								<li key={`${d.to}${d.label}`}>
									<Link
										to={d.to}
										className="flex min-h-9 items-center justify-between gap-4 rounded-control px-2 py-1 hover:bg-soft"
									>
										<span className="truncate">{d.label}</span>
										<span
											className={cx(
												"shrink-0 text-sm",
												late ? "font-semibold text-bad" : "text-quiet"
											)}
										>
											<span className="max-sm:hidden">{day(d.at)}, </span>
											{away(d.at)}
										</span>
									</Link>
								</li>
							);
						})}
					</ul>
					{rest.length > 5 && (
						<p className="mt-1 text-sm text-quiet">And {rest.length - 5} later on.</p>
					)}
				</>
			) : (
				<p className="text-quiet">Nothing is due.</p>
			)}
		</Card>
	);
}
