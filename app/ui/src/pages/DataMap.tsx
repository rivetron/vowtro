import { useState } from "react";
import { useSearchParams } from "react-router";
import { call, type Purpose, type Suggestion, type System, useLoad } from "../api.ts";
import { useCan, useSession } from "../session.ts";
import { Button, Card, Dialog, Empty, Loaded, Page, Problem, useAction } from "../ui.tsx";
import { away, count } from "../words.ts";
import { FieldAnswer } from "./FieldAnswer.tsx";
import { AddDatabases } from "./map/AddDatabases.tsx";
import { AddTools } from "./map/AddTools.tsx";
import { Canvas } from "./map/Canvas.tsx";
import { matches } from "./map/layout.ts";
import { SystemPanel } from "./map/SystemPanel.tsx";
import { BLANK_PURPOSE, PurposeForm } from "./PurposeForm.tsx";
import { SystemForm } from "./SystemForm.tsx";

type Adding = "choose" | "tools" | "system" | "databases" | { system_id: string; database: string };

export function DataMap() {
	const { modules } = useSession();
	const admin = useCan("admin");
	const [scan, setScan] = useState<{ from: number; before: string } | null>(null);
	const systems = useLoad<System[]>("/systems", scan ? 1000 : 10000);
	const purposes = useLoad<Purpose[]>("/purposes");
	const suggestions = useLoad<Suggestion[]>(
		modules.suggestions ? "/suggestions" : null,
		scan ? 1000 : 5000
	);
	const [params, setParams] = useSearchParams();
	const [editing, setEditing] = useState<System | null>(null);
	const [adding, setAdding] = useState<Adding | null>(null);
	const [purpose, setPurpose] = useState<Purpose | null>(null);
	const [query, setQuery] = useState("");
	const reload = async () => {
		await Promise.all([systems.reload(), suggestions.reload()]);
	};
	const open = (id: string) => setParams(id ? { system: id } : {}, { replace: true });
	const asks = suggestions.data ?? [];
	const databases = systems.data?.filter((s) => s.form === "tables") ?? [];
	const reads = databases.map((d) => d.described_at ?? "").sort();
	// One that cannot be reached is never read, so the look also ends after a while.
	const reading =
		scan !== null && reads.some((r) => r <= scan.before) && Date.now() - scan.from < 15_000;
	const look = async () => {
		await call("POST", "/suggestions/scan");
		setScan({ from: Date.now(), before: reads.at(-1) ?? "" });
		setTimeout(() => setScan(null), 15_000);
	};
	return (
		<Page
			title="Data map"
			intro="Why you hold personal data, where it lives, and where it goes next."
			action={
				admin && (
					<div className="flex flex-wrap gap-2">
						<Button look="plain" onClick={() => setPurpose(BLANK_PURPOSE)}>
							Add purpose
						</Button>
						<Button onClick={() => setAdding("choose")}>Add to the map</Button>
					</div>
				)
			}
		>
			<Loaded from={purposes}>
				{(p) => (
					<Loaded from={systems}>
						{(s) => {
							const shown = query.trim() ? s.filter((x) => matches(x, query)) : s;
							const selected = s.find((x) => x.id === params.get("system"));
							return (
								<>
									{s.length + p.length > 0 ? (
										<section
											aria-label="Map"
											className="@container overflow-hidden rounded-box border bg-card"
										>
											<Bar
												systems={s}
												databases={databases}
												read={reads.at(-1)}
												reading={reading}
												query={query}
												onQuery={setQuery}
												onLook={admin && modules.suggestions ? look : undefined}
											/>
											<div className="map-paper p-4 sm:p-6">
												{shown.length || !query.trim() ? (
													<Canvas
														systems={shown}
														purposes={p}
														suggestions={query.trim() ? [] : asks}
														reading={reading}
														searching={!!query.trim()}
														admin={admin}
														onOpen={(x) => open(x.id)}
														onPurpose={setPurpose}
														onAdd={(x) => setAdding({ system_id: x.system_id, database: x.field })}
													/>
												) : (
													<p className="py-10 text-center text-quiet">
														Nothing on the map matches “{query.trim()}”.
													</p>
												)}
											</div>
											<Legend />
										</section>
									) : (
										<Empty title="Nothing on the map yet">
											<p>
												Start with a purpose: a reason for using personal data, such as marketing or
												delivering orders. Then add the databases and tools that hold it.
											</p>
										</Empty>
									)}
									{asks.length > 0 && (
										<Asks
											list={asks}
											admin={admin}
											reload={reload}
											onAdd={(x) => setAdding({ system_id: x.system_id, database: x.field })}
										/>
									)}
									{selected && (
										<SystemPanel
											key={selected.id}
											s={selected}
											all={s}
											purposes={p}
											onEdit={() => setEditing(selected)}
											onOpen={(x) => open(x.id)}
											onClose={() => open("")}
											reload={reload}
										/>
									)}
									{(editing || adding === "system") && (
										<SystemForm
											system={editing}
											systems={s}
											purposes={p}
											onClose={() => {
												setEditing(null);
												setAdding(null);
											}}
											onDone={() => {
												setEditing(null);
												setAdding(null);
												reload();
											}}
										/>
									)}
									{adding === "choose" && (
										<Chooser onChoose={setAdding} onClose={() => setAdding(null)} />
									)}
									{adding === "tools" && (
										<AddTools
											systems={s}
											purposes={p}
											onClose={() => setAdding(null)}
											onDone={reload}
										/>
									)}
									{(adding === "databases" || (adding !== null && typeof adding === "object")) && (
										<AddDatabases
											systems={s}
											purposes={p}
											start={typeof adding === "object" ? adding : undefined}
											onClose={() => setAdding(null)}
											onDone={reload}
										/>
									)}
								</>
							);
						}}
					</Loaded>
				)}
			</Loaded>
			{purpose && (
				<PurposeForm
					purpose={purpose}
					onClose={() => setPurpose(null)}
					onDone={() => {
						setPurpose(null);
						purposes.reload();
					}}
				/>
			)}
		</Page>
	);
}

function Bar({
	systems,
	databases,
	read,
	reading,
	query,
	onQuery,
	onLook,
}: {
	systems: System[];
	databases: System[];
	read?: string;
	reading: boolean;
	query: string;
	onQuery: (q: string) => void;
	onLook?: () => Promise<void>;
}) {
	const { busy, error, run } = useAction();
	const failing = systems.filter((s) => s.health === "failing").length;
	return (
		<div className="grid gap-3 border-b px-4 py-3 sm:px-6">
			<div className="flex flex-wrap items-center justify-between gap-x-6 gap-y-3">
				<p className="flex items-center gap-2.5" role="status">
					<span
						aria-hidden="true"
						className={`size-2.5 shrink-0 rounded-full bg-current ${failing ? "text-bad" : "text-good"} ${reading ? "map-pulse" : ""}`}
					/>
					<span>
						<span className="font-semibold">
							{failing
								? `${count(failing, "system")} not reachable`
								: count(systems.length, "system")}
						</span>
						{databases.length > 0 && (
							<span className="text-quiet">
								{" · "}
								{reading
									? `reading column names in ${count(databases.length, "database")}`
									: `watching ${count(databases.length, "database")}${read ? `, last read ${away(read)}` : ""}`}
							</span>
						)}
					</span>
				</p>
				<div className="flex w-full min-w-0 items-center gap-2 sm:w-auto">
					<input
						type="search"
						aria-label="Find on the map"
						placeholder="Find a system or field"
						className="field min-w-0 flex-1 rounded-button! px-4! sm:w-56 sm:flex-none"
						value={query}
						onChange={(e) => onQuery(e.target.value)}
					/>
					{onLook && databases.length > 0 && (
						<Button look="plain" busy={busy || reading} onClick={() => run(onLook)}>
							Look now
						</Button>
					)}
				</div>
			</div>
			<Problem text={error} />
		</div>
	);
}

function Legend() {
	return (
		<p className="flex flex-wrap items-center gap-x-5 gap-y-1 border-t px-4 py-3 text-sm text-quiet sm:px-6">
			<span className="hidden items-center gap-2 @3xl:flex">
				<svg viewBox="0 0 28 8" className="w-7" aria-hidden="true">
					<path d="M0 4h28" className="stroke-link" strokeWidth="2" />
				</svg>
				Why a system holds data
			</span>
			<span className="hidden items-center gap-2 @3xl:flex">
				<svg viewBox="0 0 28 8" className="w-7" aria-hidden="true">
					<path d="M0 4h21" className="stroke-ink" strokeWidth="2" strokeDasharray="5 4" />
					<path d="m21 .5 7 3.500-7 3.500z" className="fill-ink" />
				</svg>
				Where it sends data
			</span>
			<span>Select a system to see its fields and what a deletion does.</span>
		</p>
	);
}

const CHOICES: { to: Adding; title: string; text: string }[] = [
	{
		to: "databases",
		title: "Databases",
		text: "Vowtro lists every database on a server and suggests the rules for each. Best when each service has its own.",
	},
	{
		to: "tools",
		title: "Tools you use",
		text: "Tick email, support, payment, analytics and AI tools from a list.",
	},
	{
		to: "system",
		title: "One system, step by step",
		text: "Any database, cache, queue or web API, a service of your own, or something a person handles.",
	},
];

function Chooser({ onChoose, onClose }: { onChoose: (a: Adding) => void; onClose: () => void }) {
	return (
		<Dialog title="What holds personal data?" onClose={onClose}>
			<div className="grid gap-3">
				{CHOICES.map((c) => (
					<button
						key={c.title}
						type="button"
						onClick={() => onChoose(c.to)}
						className="rounded-control border bg-card p-4 text-left transition hover:border-link hover:bg-tint"
					>
						<span className="block font-display text-lg font-bold">{c.title}</span>
						<span className="text-quiet">{c.text}</span>
					</button>
				))}
			</div>
		</Dialog>
	);
}

/** What Vowtro found and only a person can answer. */
function Asks({
	list,
	admin,
	reload,
	onAdd,
}: {
	list: Suggestion[];
	admin: boolean;
	reload: () => Promise<void>;
	onAdd: (s: Suggestion) => void;
}) {
	const { busy, error, run } = useAction();
	const [asked, setAsked] = useState<Suggestion | null>(null);
	return (
		<Card title="Found, and waiting for your answer">
			<Problem text={error} />
			<ul className="divide-y">
				{list.map((s) => (
					<li key={s.id} className="flex flex-wrap items-center justify-between gap-3 py-3">
						<p>
							{s.kind === "database" && "Database "}
							<span className="font-mono font-semibold break-all">{s.field}</span>
							{s.kind === "field" && ` in ${s.system}`}
							<span className="block text-sm text-quiet">
								It {s.reason}. Found {away(s.found_at)}.
							</span>
						</p>
						{admin && (
							<div className="flex flex-wrap gap-2">
								<Button
									disabled={busy}
									onClick={() => (s.kind === "field" ? setAsked(s) : onAdd(s))}
								>
									{s.kind === "field" ? "It is personal" : "Look inside"}
								</Button>
								<Button
									look="plain"
									busy={busy}
									onClick={() =>
										run(async () => {
											await call("POST", `/suggestions/${s.id}/dismiss`);
											await reload();
										})
									}
								>
									{s.kind === "field" ? "Not personal" : "No personal data"}
								</Button>
							</div>
						)}
					</li>
				))}
			</ul>
			{asked && <FieldAnswer asked={asked} onClose={() => setAsked(null)} onDone={reload} />}
		</Card>
	);
}
