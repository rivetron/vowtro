import { useState } from "react";
import { Link } from "react-router";
import { call, type Evidence, message, useLoad, type Verification } from "../api.ts";
import { Button, Download, Loaded, Page, Problem, useAction } from "../ui.tsx";
import { day, time } from "../words.ts";
import { Stamps } from "./evidence/Stamps.tsx";
import { unchanged } from "./evidence/words.ts";

const hour = new Intl.DateTimeFormat("en-IN", { hour: "numeric", minute: "2-digit" });

/** Entries come newest first, so each day is one run of them. */
function byDay(all: Evidence[]) {
	const days = new Map<string, Evidence[]>();
	for (const e of all) days.set(day(e.at), [...(days.get(day(e.at)) ?? []), e]);
	return [...days];
}

export function EvidencePage() {
	const first = useLoad<Evidence[]>("/evidence");
	const [older, setOlder] = useState<Evidence[]>([]);
	const [end, setEnd] = useState(false);
	const [checked, setChecked] = useState<Verification | null>(null);
	const [error, setError] = useState("");
	const { busy, error: failed, run } = useAction();
	return (
		<Page
			title="Evidence"
			intro="Everything that happened, in order. Each entry is locked to the one before it, so a change shows."
			action={
				<div className="flex flex-wrap gap-2">
					<Download path="/evidence/export" look="plain">
						Download all
					</Download>
					<Button
						busy={busy}
						onClick={() => run(async () => setChecked(await call("GET", "/evidence/verify")))}
					>
						Check for changes
					</Button>
				</div>
			}
		>
			<Problem text={failed || error} />
			<div role="status" className="empty:absolute">
				{checked && (
					<p
						className={`rounded-control border bg-card p-4 font-semibold ${checked.ok ? "border-good text-good" : "border-bad text-bad"}`}
					>
						{unchanged(checked)}
					</p>
				)}
			</div>
			<Stamps />
			<Loaded from={first}>
				{(rows) => {
					const all = [...rows, ...older];
					return (
						<>
							<div className="overflow-clip rounded-box border bg-card">
								{byDay(all).map(([date, entries]) => (
									<section key={date} aria-label={date} className="border-t first:border-t-0">
										<h2 className="label sticky top-0 z-1 border-b bg-soft px-5 py-2 tracking-[0.06em]">
											{date}
										</h2>
										<ol className="divide-y">
											{entries.map((e) => (
												<li
													key={e.seq}
													className="grid grid-cols-[1fr_auto] gap-x-4 px-5 py-2.5 sm:grid-cols-[5.5rem_1fr_auto]"
												>
													<time
														dateTime={e.at}
														title={time(e.at)}
														className="font-mono text-sm leading-6 text-quiet max-sm:order-1"
													>
														{hour.format(new Date(e.at))}
													</time>
													<span className="min-w-0 break-words max-sm:col-span-2">
														{e.request_id ? (
															<Link
																className="underline decoration-ink/30 underline-offset-4 hover:decoration-ink"
																to={`/requests/${e.request_id}`}
															>
																{e.summary}
															</Link>
														) : (
															e.summary
														)}
														<span className="text-quiet"> · {e.actor}</span>
													</span>
													<span className="font-mono text-sm leading-6 text-quiet max-sm:order-2">
														#{e.seq}
													</span>
												</li>
											))}
										</ol>
									</section>
								))}
							</div>
							{!end && rows.length === 100 && (
								<Button
									look="plain"
									className="justify-self-center"
									onClick={() =>
										call<Evidence[]>("GET", `/evidence?before=${all.at(-1)?.seq}`).then(
											(more) => {
												setOlder([...older, ...more]);
												setEnd(more.length < 100);
											},
											(e) => setError(message(e))
										)
									}
								>
									Show older
								</Button>
							)}
						</>
					);
				}}
			</Loaded>
		</Page>
	);
}
