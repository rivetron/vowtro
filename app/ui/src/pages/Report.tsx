import { useParams } from "react-router";
import { type RequestDetail, type Task, useLoad, type Verification } from "../api.ts";
import { useSession } from "../session.ts";
import { BrandMark, Button, Loaded, Page } from "../ui.tsx";
import { count, day, KIND, STATUS, time } from "../words.ts";
import { unchanged } from "./evidence/words.ts";

/** What happened in each system, in words an auditor can check against the evidence below it. */
function result(tasks: Task[]) {
	const last = (action: Task["action"]) => tasks.filter((t) => t.action === action).at(-1);
	const del = last("delete");
	const checks = tasks.filter((t) => t.action === "recheck" && t.status === "done");
	const clean = checks.filter((t) => t.round === del?.round && t.found === 0).at(-1);
	const returns = checks.filter((t) => (t.found ?? 0) > 0).length;
	const stop = last("stop");
	const uses = tasks.filter((t) => t.action === "recheck_use");
	const use = uses.filter((t) => t.status === "done" || t.status === "kept").at(-1);
	const resumed = uses.filter((t) => t.found).length;
	return {
		use: use
			? use.detail ||
				`${use.found ? "Stopped again" : "Still stopped"} after ${use.label}, ${day(use.finished_at as string)}`
			: stop?.status === "done" && del?.status !== "done"
				? "Not checked again"
				: "",
		resumed: resumed ? `Started again ${count(resumed, "time")}` : "",
		stopped: stop
			? stop.status === "done"
				? stop.detail
					? `By hand: ${stop.detail}`
					: "Yes"
				: stop.status === "kept"
					? stop.detail
					: "Not confirmed"
			: "Not needed",
		deleted: !del
			? "Not deleted"
			: del.status === "done"
				? del.found === null
					? `By hand: ${del.detail}`
					: [del.found ? `${count(del.found, "record")} removed` : "Nothing was there", del.detail]
							.filter(Boolean)
							.join(". ")
				: del.status === "kept"
					? del.found === 0
						? "Nothing was there"
						: `Kept: ${del.detail}`
					: "Not confirmed",
		checked:
			del?.status !== "done"
				? "–"
				: clean
					? `Gone after ${clean.label}, ${day(clean.finished_at as string)}`
					: "Not checked again",
		returns: returns ? count(returns, "time") : "Never",
	};
}

/** What went into someone's copy of their data. */
function Copied({ tasks }: { tasks: Task[] }) {
	return (
		<dl className="divide-y border-y">
			{tasks.map((t) => (
				<div key={t.id} className="grid gap-x-4 py-2 sm:grid-cols-[14rem_1fr]">
					<dt className="font-semibold">{t.system}</dt>
					<dd>
						{t.status !== "done"
							? "Not confirmed"
							: t.found === null
								? `By hand: ${t.detail}`
								: `${count(t.found, "record")} copied. ${t.detail}`}
					</dd>
				</div>
			))}
		</dl>
	);
}

export function Report() {
	const { id } = useParams();
	const loaded = useLoad<RequestDetail>(`/requests/${id}`);
	const chain = useLoad<Verification>("/evidence/verify");
	const { theme } = useSession();
	return (
		<Loaded from={loaded}>
			{(r) => {
				const systems = [...new Set(r.tasks.map((t) => t.system))];
				return (
					<Page
						title={`Evidence report ${r.ref}`}
						back={{ to: `/requests/${r.id}`, label: "Back to the request" }}
						action={
							<Button className="print:hidden" onClick={() => window.print()}>
								Print or save as PDF
							</Button>
						}
					>
						<div className="flex items-center gap-3">
							<BrandMark logo={theme.logo} name={theme.name} />
							<p className="font-semibold">{theme.name}</p>
						</div>
						<dl className="grid gap-4 border-y py-5 sm:grid-cols-3">
							{Object.entries({
								Request: KIND[r.kind],
								Person: r.person,
								Status: STATUS[r.status],
								Received: time(r.created_at),
								"Identity check": r.verified_note || "Not done",
								Finished: r.closed_at ? time(r.closed_at) : "Still open",
								...(r.outcome && { Outcome: r.outcome }),
							}).map(([k, v]) => (
								<div key={k}>
									<dt className="text-sm text-quiet">{k}</dt>
									<dd className="font-semibold">{v}</dd>
								</div>
							))}
						</dl>
						{systems.length > 0 && (
							<section>
								<h2 className="mb-3 text-2xl">Result by system</h2>
								{r.tasks.some((t) => t.action === "copy") ? (
									<Copied tasks={r.tasks} />
								) : (
									<div className="overflow-x-auto">
										<table className="w-full min-w-[44rem] text-left">
											<thead>
												<tr className="border-b-2 border-ink">
													{[
														"System",
														"Use stopped",
														"Deletion",
														"Last clean check",
														"Data came back",
													].map((h) => (
														<th key={h} scope="col" className="py-2 pr-4 align-bottom">
															{h}
														</th>
													))}
												</tr>
											</thead>
											<tbody>
												{systems.map((name) => {
													const x = result(r.tasks.filter((t) => t.system === name));
													return (
														<tr key={name} className="border-b align-top">
															<th scope="row" className="py-2 pr-4">
																{name}
															</th>
															<td className="py-2 pr-4">
																{[x.stopped, x.resumed, x.use].filter(Boolean).map((line) => (
																	<span key={line} className="block">
																		{line}
																	</span>
																))}
															</td>
															<td className="py-2 pr-4">{x.deleted}</td>
															<td className="py-2 pr-4">{x.checked}</td>
															<td className="py-2 pr-4">{x.returns}</td>
														</tr>
													);
												})}
											</tbody>
										</table>
									</div>
								)}
							</section>
						)}
						<section>
							<h2 className="mb-2 text-2xl">What this report does not cover</h2>
							<ul className="grid list-disc gap-1 pl-5">
								{r.not_included && r.not_included.length > 0 && (
									<li>
										These systems on the data map were not part of the request:{" "}
										{r.not_included.join(", ")}.
									</li>
								)}
								<li>Systems that are not on the data map.</li>
								<li>
									Backups. When a restore is reported, deleted data is looked for again. Stopped use
									is not.
								</li>
								<li>Steps done by hand are recorded as stated by the person who confirmed them.</li>
							</ul>
						</section>
						<section>
							<h2 className="mb-3 text-2xl">Evidence</h2>
							<ol className="grid gap-2 text-sm">
								{r.evidence.map((e) => (
									<li
										key={e.seq}
										className="grid break-inside-avoid gap-x-4 sm:grid-cols-[4rem_12rem_1fr]"
									>
										<span className="font-mono">#{e.seq}</span>
										<time dateTime={e.at} className="font-mono">
											{time(e.at)}
										</time>
										<span>
											{e.summary} <span className="text-quiet">· {e.actor}</span>
											<span className="block font-mono text-xs break-all text-quiet">{e.hash}</span>
										</span>
									</li>
								))}
							</ol>
						</section>
						{chain.data && (
							<p className="border-t pt-4">
								{chain.data.ok
									? `Checked on ${time(new Date().toISOString())}. ${unchanged(chain.data)}`
									: unchanged(chain.data)}
							</p>
						)}
					</Page>
				);
			}}
		</Loaded>
	);
}
