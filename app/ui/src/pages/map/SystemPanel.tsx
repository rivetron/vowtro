import { type ReactNode, useState } from "react";
import { call, type Purpose, type System, sentence } from "../../api.ts";
import { useCan } from "../../session.ts";
import { Badge, Button, Confirm, Dialog, Problem, Secret, useAction } from "../../ui.tsx";
import { away, count, HANDLING, IDENTITY, time } from "../../words.ts";
import { type Asked, FieldAnswer } from "../FieldAnswer.tsx";

/** Everything about one system, beside the map. */
export function SystemPanel({
	s,
	all,
	purposes,
	onEdit,
	onOpen,
	onClose,
	reload,
}: {
	s: System;
	all: System[];
	purposes: Purpose[];
	onEdit: () => void;
	onOpen: (s: System) => void;
	onClose: () => void;
	reload: () => Promise<void>;
}) {
	const admin = useCan("admin");
	const approver = useCan("approver");
	const { busy, error, run } = useAction();
	const [reported, setReported] = useState(false);
	const [key, setKey] = useState("");
	const [asked, setAsked] = useState<Asked | null>(null);
	const givers = all.filter((x) => x.gives_id);
	const list = (systems: System[]) =>
		systems.length > 0 && (
			<span className="flex flex-wrap gap-x-3">
				{systems.map((x) => (
					<button
						key={x.id}
						type="button"
						className="font-semibold text-link underline underline-offset-4 hover:no-underline"
						onClick={() => onOpen(x)}
					>
						{x.name}
					</button>
				))}
			</span>
		);
	const facts: [string, ReactNode][] = [
		["Notes", s.description],
		["Used for", s.purposes.map((k) => purposes.find((p) => p.key === k)?.name ?? k).join(", ")],
		["Gets data from", list(all.filter((x) => x.links_to.includes(s.id)))],
		["Sends data to", list(all.filter((x) => s.links_to.includes(x.id)))],
		["Kept for", s.retention],
		["Own backups", s.backup_days && `Gone after ${count(s.backup_days, "day")}`],
		["On hold", s.hold_reason],
		["Finds people by", IDENTITY[s.identity]],
		[
			"Their ID comes from",
			s.identity === "external_id" &&
				(list(givers) || (
					<span className="text-warn">
						No system yet. Edit the database with your customers and name the column with your ID.
					</span>
				)),
		],
		["Personal data", !s.fields?.length && (s.data_fields.join(", ") || "Not listed yet")],
		[
			"Looks at rows",
			s.look_inside &&
				(s.looked_inside_at
					? `Yes, last on ${time(s.looked_inside_at)}. Vowtro keeps no values.`
					: "Yes, soon for the first time"),
		],
		[
			"Deletion",
			s.kind === "manual"
				? "Done by a person"
				: s.allow_delete
					? "Allowed after approval"
					: "Your team deletes, and Vowtro checks",
		],
	];
	return (
		<Dialog side="right" title={s.name} onClose={onClose}>
			<div className="grid gap-6">
				<div className="flex flex-wrap items-center gap-x-3 gap-y-2">
					{s.kind !== "manual" && (
						<Badge tone={s.health === "ok" ? "good" : s.health === "failing" ? "bad" : "quiet"}>
							{s.health === "ok"
								? "Connected"
								: s.health === "failing"
									? "Not reachable"
									: "Not tested"}
						</Badge>
					)}
					<p className="text-quiet">
						{s.product}
						{s.area && ` · ${s.area}`}
					</p>
					{s.database && (
						<p className="w-full font-mono text-sm break-all text-quiet">
							{s.database} on {s.server}
						</p>
					)}
				</div>
				{s.health_error && <p className="text-sm break-words text-bad">{s.health_error}</p>}
				{admin && s.advice.length > 0 && (
					<section className="grid gap-2">
						<h3 className="text-lg">Make it faster</h3>
						<p className="text-sm text-quiet">
							{s.advice.length === 1 ? "A table is" : "Some tables are"} large and{" "}
							{s.advice.length === 1 ? "has" : "have"} no index that Vowtro can use, so every look
							reads {s.advice.length === 1 ? "all of it" : "all of them"}. Whoever runs this
							database can add {s.advice.length === 1 ? "one" : "them"}. Vowtro never does.
						</p>
						<Secret label="Run this there" value={s.advice.join("\n")} />
					</section>
				)}

				{s.cautions.length > 0 && (
					<section className="rounded-control border border-warn p-4">
						<h3 className="text-lg">Before Vowtro deletes here</h3>
						<ul className="mt-2 grid list-disc gap-1.5 pl-5 text-sm">
							{s.cautions.map((c) => (
								<li key={c} className="break-words">
									{sentence(c)}
								</li>
							))}
						</ul>
					</section>
				)}

				<dl className="grid gap-2.5">
					{facts
						.filter(([, v]) => v)
						.map(([k, v]) => (
							<div key={k} className="grid grid-cols-[8.5rem_1fr] gap-3">
								<dt className="text-quiet">{k}</dt>
								<dd className="min-w-0 break-words">{v}</dd>
							</div>
						))}
				</dl>

				{s.fields && s.fields.length > 0 && (
					<section>
						<h3 className="text-lg">What a deletion does</h3>
						<ul className="mt-2 divide-y rounded-control border bg-card px-3.5">
							{s.fields.map((f) => (
								<li
									key={f.field}
									className="flex items-center justify-between gap-3 py-2.5 text-sm"
								>
									<span className="min-w-0">
										<span className="font-mono break-all">{f.field}</span>
										<span className={`block ${f.handling ? "text-quiet" : "text-warn"}`}>
											{HANDLING[f.handling]}
											{f.reason && `: ${f.reason}`}
											{!f.field.includes(".") && ". Edit it to read table.column"}
										</span>
									</span>
									{admin && f.table !== "delete" && f.field.includes(".") && (
										<Button
											look={f.handling ? "text" : "plain"}
											aria-label={`${f.handling ? "Change" : "Decide"} ${f.field}`}
											onClick={() => setAsked({ ...f, system_id: s.id, system: s.name })}
										>
											{f.handling ? "Change" : "Decide"}
										</Button>
									)}
								</li>
							))}
						</ul>
					</section>
				)}
				{asked && <FieldAnswer asked={asked} onClose={() => setAsked(null)} onDone={reload} />}

				{(s.checked_at || s.watching > 0) && (
					<section>
						<h3 className="text-lg">How Vowtro watches it</h3>
						<ul className="mt-1 grid gap-1 text-quiet">
							{s.checked_at && (
								<li title={time(s.checked_at)}>
									Connection tested {away(s.checked_at)}, then every hour
								</li>
							)}
							{s.described_at && (
								<li title={time(s.described_at)}>
									Column names read {away(s.described_at)}, then every day
								</li>
							)}
							{s.watching > 0 && (
								<li>
									{s.watching === 1 ? "1 check" : `${s.watching} checks`} planned for data that
									comes back
								</li>
							)}
						</ul>
					</section>
				)}

				<Problem text={error} />
				<div className="flex flex-wrap gap-2 border-t pt-5">
					{admin && <Button onClick={onEdit}>Edit</Button>}
					{admin && s.kind !== "manual" && (
						<Button
							look="plain"
							busy={busy}
							onClick={() =>
								run(async () => {
									await call("POST", `/systems/${s.id}/test`);
									await reload();
								})
							}
						>
							Test
						</Button>
					)}
					{approver && ["tables", "keys", "series", "webhook"].includes(s.form) && (
						<Confirm
							look="plain"
							question={`Was a backup restored in ${s.name}?`}
							onYes={async () => {
								await call("POST", `/systems/${s.id}/restored`);
								setReported(true);
							}}
						>
							Report a restore
						</Confirm>
					)}
					{admin && s.kind === "webhook" && (
						<Button
							look="plain"
							onClick={() =>
								run(async () =>
									setKey(
										(await call<{ match_key: string }>("GET", `/systems/${s.id}/match-key`))
											.match_key
									)
								)
							}
						>
							Match key
						</Button>
					)}
					{admin && (
						<Confirm
							question={`Remove ${s.name} from the map?`}
							onYes={async () => {
								await call("DELETE", `/systems/${s.id}`);
								onClose();
								await reload();
							}}
						>
							Remove
						</Confirm>
					)}
				</div>
				{reported && (
					<div role="status" className="grid gap-3">
						<p>Checking for deleted people. If anyone is back, a new request opens.</p>
						<Secret
							label="Your backup tool can say this by itself next time, with an API key that may report restores"
							value={`POST ${window.location.origin}/api/v1/systems/${s.id}/restored`}
						/>
					</div>
				)}
				{key && (
					<Dialog title="Match key" onClose={() => setKey("")}>
						<Secret
							label="Your webhook uses this to recognise deleted people after a restore"
							value={key}
						/>
					</Dialog>
				)}
			</div>
		</Dialog>
	);
}
