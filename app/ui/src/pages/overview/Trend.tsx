import { useState } from "react";
import { useLoad } from "../../api.ts";
import { Card, cx, Fold } from "../../ui.tsx";

type Day = { day: string; opened: number; finished: number };

const short = new Intl.DateTimeFormat("en-IN", { day: "numeric", month: "short" });
const name = (d: Day) => short.format(new Date(`${d.day}T12:00:00`));

/** Requests that came in, above the line, and requests that ended, below it. */
export function Trend() {
	const days = useLoad<Day[]>(`/activity?offset=${-new Date().getTimezoneOffset()}`, 30000);
	const [at, setAt] = useState<number | null>(null);
	if (!days.data) return null;
	const rows = days.data;
	const total = (k: "opened" | "finished") => rows.reduce((n, d) => n + d[k], 0);
	const [opened, finished] = [total("opened"), total("finished")];
	const top = Math.max(2, ...rows.map((d) => Math.max(d.opened, d.finished)));
	const picked = at === null ? null : rows[at];
	const bar = (n: number) => ({ height: `${(n / top) * 100}%` });
	return (
		<Card title="Requests in 30 days">
			<div className="mb-4 flex flex-wrap gap-x-8 gap-y-2">
				<Total n={opened} label="came in" swatch="bg-ink/55" />
				<Total n={finished} label="ended" swatch="bg-link" />
			</div>
			{opened + finished === 0 ? (
				<p className="text-quiet">The first request will show here.</p>
			) : (
				<>
					{/* biome-ignore lint/a11y/useSemanticElements: a fieldset is for form fields */}
					<div
						role="group"
						// biome-ignore lint/a11y/noNoninteractiveTabindex: the arrow keys read one day at a time
						tabIndex={0}
						aria-label={`Requests per day. ${opened} came in and ${finished} ended. Use the arrow keys to read each day.`}
						className="relative rounded-control"
						onMouseMove={(e) => {
							const day = (e.target as Element).closest<HTMLElement>("[data-day]")?.dataset.day;
							setAt(day === undefined ? null : Number(day));
						}}
						onMouseLeave={() => setAt(null)}
						onBlur={() => setAt(null)}
						onKeyDown={(e) => {
							const step = { ArrowLeft: -1, ArrowRight: 1 }[e.key];
							if (!step) return;
							e.preventDefault();
							setAt(Math.min(rows.length - 1, Math.max(0, (at ?? rows.length) + step)));
						}}
					>
						<div aria-hidden="true" className="flex h-36">
							<div className="flex w-6 flex-col justify-between font-mono text-xs leading-none text-quiet">
								<span>{top}</span>
								<span>0</span>
								<span>{top}</span>
							</div>
							<div className="relative flex min-w-0 flex-1 before:absolute before:inset-x-0 before:top-1/2 before:h-px before:bg-line before:pointer-events-none">
								{rows.map((d, i) => (
									<div
										key={d.day}
										data-day={i}
										className={cx(
											"grid min-w-0 flex-1 grid-rows-2 px-px transition-colors",
											i === at && "bg-soft"
										)}
									>
										<div className="flex items-end justify-center pb-px">
											<span
												className="block w-full max-w-3 rounded-t-[4px] bg-ink/55"
												style={bar(d.opened)}
											/>
										</div>
										<div className="flex items-start justify-center pt-px">
											<span
												className="block w-full max-w-3 rounded-b-[4px] bg-link"
												style={bar(d.finished)}
											/>
										</div>
									</div>
								))}
							</div>
						</div>
						<div
							aria-hidden="true"
							className="mt-1.5 flex justify-between pl-6 font-mono text-xs text-quiet"
						>
							{[0, 10, 20, 29].map((i) => (
								<span key={i}>{i === 29 ? "Today" : rows[i] && name(rows[i])}</span>
							))}
						</div>
						<p
							role="status"
							className={cx(
								"pointer-events-none absolute -top-9 rounded-control bg-ink px-2.5 py-1.5 text-sm whitespace-nowrap text-paper",
								!picked && "sr-only"
							)}
							style={
								at === null
									? undefined
									: at < 15
										? { left: `calc(1.5rem + ${(at / 30) * 100}%)` }
										: { right: `${((29 - at) / 30) * 100}%` }
							}
						>
							{picked && (
								<>
									<strong>{name(picked)}</strong>: {picked.opened} in, {picked.finished} ended
								</>
							)}
						</p>
					</div>
					<Fold className="mt-2 -ml-1 text-sm" summary="Show the numbers">
						<table className="mt-2 w-full max-w-sm text-left text-sm">
							<thead>
								<tr className="border-b">
									<th className="py-1.5">Day</th>
									<th className="py-1.5 text-right">Came in</th>
									<th className="py-1.5 text-right">Ended</th>
								</tr>
							</thead>
							<tbody>
								{rows
									.filter((d) => d.opened || d.finished)
									.map((d) => (
										<tr key={d.day}>
											<th scope="row" className="py-1 font-normal">
												{name(d)}
											</th>
											<td className="py-1 text-right tabular-nums">{d.opened}</td>
											<td className="py-1 text-right tabular-nums">{d.finished}</td>
										</tr>
									))}
							</tbody>
						</table>
					</Fold>
				</>
			)}
		</Card>
	);
}

const Total = ({ n, label, swatch }: { n: number; label: string; swatch: string }) => (
	<p className="flex items-baseline gap-2">
		<span className={cx("size-2.5 rounded-[3px]", swatch)} aria-hidden="true" />
		<span className="font-pixel text-3xl leading-none">{n}</span>
		<span className="text-quiet">{label}</span>
	</p>
);
