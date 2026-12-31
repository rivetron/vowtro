import type { ReactNode } from "react";
import { Link } from "react-router";
import {
	type Overview as Counts,
	type Evidence,
	type Incident,
	type Request,
	type System,
	useLoad,
	type Vendor,
} from "../api.ts";
import { Icon, type IconName } from "../icons.tsx";
import { useCan, useCounts, useSession } from "../session.ts";
import { buttonClass, Card, cx, Loaded, Page } from "../ui.tsx";
import { away, count, KIND } from "../words.ts";
import { Deadlines, type Due } from "./overview/Deadlines.tsx";
import { Trend } from "./overview/Trend.tsx";
import { Timeline } from "./Timeline.tsx";

const today = new Intl.DateTimeFormat("en-IN", { weekday: "long", day: "numeric", month: "long" });

export function Overview() {
	const { modules } = useSession();
	const counts = useCounts();
	const open = useLoad<Request[]>("/requests?open=true", 5000);
	const systems = useLoad<System[]>("/systems", 15000);
	const incidents = useLoad<Incident[]>(modules.incidents ? "/incidents" : null, 30000);
	const vendors = useLoad<Vendor[]>(modules.vendors ? "/vendors" : null, 60000);
	const evidence = useLoad<Evidence[]>("/evidence", 15000);
	const can = useCan("approver");
	const admin = useCan("admin");
	return (
		<Page
			title="What needs you today"
			intro={`${today.format(new Date())}. Everything not listed here is running by itself.`}
			action={
				can && (
					<Link to="/requests?new=1" className={buttonClass()}>
						New request
					</Link>
				)
			}
		>
			<Loaded from={counts}>
				{(c) => (
					<Loaded from={open}>
						{(requests) => {
							const running = (incidents.data ?? []).filter((i) => !i.resolved_at);
							const jobs = [
								...requests.flatMap(requestJob),
								...running.map(incidentJob),
								...(systems.data ?? []).filter((s) => s.health === "failing").map(systemJob),
								...(c.work_waits_minutes ? [workerJob(c.work_waits_minutes)] : []),
								...(admin ? backupJob(c.backup) : []),
								...mapJobs(c),
								...(admin && c.no_email && c.requests ? [NO_EMAIL] : []),
							].sort((a, b) => (a.due ?? "9").localeCompare(b.due ?? "9"));
							return (
								<>
									{admin && !(c.purposes && c.systems && c.requests) ? (
										<FirstSteps c={c} />
									) : (
										<Figures c={c} calm={!jobs.length} />
									)}
									{jobs.length > 0 && <Jobs jobs={jobs} />}
									<div className="grid grid-cols-1 items-start gap-5 xl:grid-cols-[minmax(0,1.65fr)_minmax(0,1fr)]">
										<div className="grid grid-cols-1 gap-5">
											<Deadlines
												due={dues(requests, running, vendors.data ?? [])}
												listed={new Set(jobs.map((j) => j.to))}
											/>
											<Trend />
										</div>
										<div className="grid grid-cols-1 gap-5">
											{systems.data && systems.data.length > 0 && <Health systems={systems.data} />}
											{evidence.data && <Activity rows={evidence.data.slice(0, 5)} />}
										</div>
									</div>
								</>
							);
						}}
					</Loaded>
				)}
			</Loaded>
		</Page>
	);
}

type Job = {
	id: string;
	icon: IconName;
	title: ReactNode;
	/** What the person has to do. */
	todo: string;
	to: string;
	due?: string;
	bad?: boolean;
};

const TODO: Partial<Record<Request["status"], string>> = {
	received: "Check who they are",
	awaiting_approval: "Decide what is deleted",
	in_review: "Answer the person",
};

function requestJob(r: Request): Job[] {
	const todo = r.attention ? "A step needs your help" : TODO[r.status];
	if (!todo) return [];
	return [
		{
			id: r.id,
			icon: "requests",
			title: `${KIND[r.kind]} for ${r.person}`,
			todo,
			to: `/requests/${r.id}`,
			due: r.due_at,
			bad: r.attention,
		},
	];
}

/** Steps a law still asks for, soonest first in the order they are done. */
const stepsLeft = (i: Incident) => i.steps.filter((s) => s.needed && !s.done);

const incidentJob = (i: Incident): Job => {
	const left = stepsLeft(i);
	return {
		id: i.id,
		icon: "incidents",
		title: i.title,
		todo: left[0]?.label ?? "Resolve it",
		to: "/incidents",
		due: left.find((s) => s.due)?.due ?? undefined,
		bad: true,
	};
};

const systemJob = (s: System): Job => ({
	id: s.id,
	icon: "system",
	title: `${s.name} cannot be reached`,
	todo: "Check its connection",
	to: `/map?system=${s.id}`,
	bad: true,
});

const workerJob = (minutes: number): Job => ({
	id: "worker",
	icon: "system",
	title: `Nothing has moved for ${count(minutes, "minute")}`,
	todo: "Ask whoever runs Vowtro to restart its worker",
	to: "/requests",
	bad: true,
});

/** A backup is late when a night went by without one. */
const LATE = 30 * 60 * 60 * 1000;

function backupJob(b: Counts["backup"]): Job[] {
	const late = b?.success && Date.now() - Date.parse(b.success) > LATE;
	if (!b?.error && !late) return [];
	return [
		{
			id: "backup",
			icon: "system",
			title: b.error
				? "The backup of Vowtro failed"
				: `The last backup of Vowtro was ${away(b.success as string)}`,
			todo: "See what went wrong",
			to: "/settings?tab=backup",
			bad: true,
		},
	];
}

const NO_EMAIL: Job = {
	id: "email",
	icon: "incidents",
	title: "Nobody gets an email when something needs them",
	todo: "Set up a mail server",
	to: "/settings?tab=email",
};

/** Gaps in the map and the notice. Each is one line, however many there are. */
function mapJobs(c: Counts): Job[] {
	const gaps: [number, string, string][] = [
		[
			c.databases_not_on_map,
			`${count(c.databases_not_on_map, "database is", "databases are")} not on the map`,
			"Add or dismiss",
		],
		[
			c.suggestions,
			`${count(c.suggestions, "new field looks", "new fields look")} personal`,
			"Say what a deletion does",
		],
		[
			c.fields_not_covered,
			`A deletion would miss ${count(c.fields_not_covered, "field")}`,
			"Choose a rule",
		],
		[
			c.systems_without_purpose,
			`${count(c.systems_without_purpose, "system has", "systems have")} no reason for holding data`,
			"Pick a purpose",
		],
	];
	return [
		...gaps
			.filter(([n]) => n > 0)
			.map(([, title, todo]) => ({ id: todo, icon: "map" as const, title, todo, to: "/map" })),
		...(c.notice_outdated
			? [
					{
						id: "notice",
						icon: "notice" as const,
						title: "Your privacy notice no longer matches the map",
						todo: "Read and publish",
						to: "/privacy-notice",
					},
				]
			: []),
		...(c.record_gaps
			? [
					{
						id: "records",
						icon: "records" as const,
						title: `Your GDPR records miss ${count(c.record_gaps, "answer")}`,
						todo: "Fill them in",
						to: "/records",
					},
				]
			: []),
		...(c.controls_open
			? [
					{
						id: "controls",
						icon: "controls" as const,
						title: `${count(c.controls_open, "SOC 2 control needs", "SOC 2 controls need")} someone`,
						todo: "Review or fix",
						to: "/controls",
					},
				]
			: []),
	];
}

function Jobs({ jobs }: { jobs: Job[] }) {
	return (
		<ul className="divide-y overflow-hidden rounded-box border bg-card">
			{jobs.map((j) => {
				const late = j.due && Date.parse(j.due) < Date.now();
				return (
					<li key={j.id}>
						<Link
							to={j.to}
							className="group grid grid-cols-[auto_minmax(0,1fr)_auto] items-center gap-x-4 px-4 py-3 transition hover:bg-soft focus-visible:-outline-offset-2 sm:px-5"
						>
							<span
								className={cx(
									"grid size-9 place-items-center rounded-full border",
									j.bad ? "border-bad/45 text-bad" : "bg-tint text-link"
								)}
							>
								<Icon name={j.icon} />
							</span>
							<span className="grid min-w-0 gap-x-4 sm:grid-cols-[minmax(0,1.3fr)_minmax(0,1fr)] sm:items-center">
								<span className="truncate font-semibold">{j.title}</span>
								<span className={cx("truncate", j.bad ? "text-bad" : "text-quiet")}>{j.todo}</span>
							</span>
							<span className="flex items-center justify-end gap-3 sm:w-36">
								{j.due && (
									<span className={cx("text-sm", late ? "font-semibold text-bad" : "text-quiet")}>
										<span className="max-sm:sr-only">{late ? "was due" : "due"} </span>
										{away(j.due)}
									</span>
								)}
								<Icon
									name="arrow"
									className="size-4 text-quiet transition group-hover:translate-x-0.5 group-hover:text-ink max-sm:hidden"
								/>
							</span>
						</Link>
					</li>
				);
			})}
		</ul>
	);
}

/** Only numbers that say something. When none does, one line says so. */
function Figures({ c, calm }: { c: Counts; calm: boolean }) {
	const all: [n: number, label: string, to: string, alarm?: boolean][] = [
		[c.overdue, "overdue", "/requests", true],
		[
			c.requests_waiting,
			c.requests_waiting === 1 ? "request waiting for you" : "requests waiting for you",
			"/requests",
		],
		[c.systems_failing, "not reachable", "/map", true],
		[c.watching, "watched for returns", "/requests"],
		[c.done_30_days, "finished in 30 days", "/requests?show=ended"],
	];
	const shown = all.filter(([n]) => n > 0);
	return (
		<>
			{calm && (
				<p className="flex items-center gap-3 rounded-box border bg-card px-5 py-4">
					<Icon name="consent" className="size-6 text-good" />
					<span>
						<span className="font-pixel text-xl">All is well.</span>{" "}
						<span className="text-quiet">
							Nothing is waiting, nothing is late
							{c.systems > 0 && " and every connected system answers"}.
						</span>
					</span>
				</p>
			)}
			{shown.length > 0 && (
				<ul className="flex flex-wrap gap-x-10 gap-y-3 border-y py-4">
					{shown.map(([n, label, to, alarm]) => (
						<li key={label}>
							<Link to={to} className="group flex items-baseline gap-2.5">
								<span
									className={cx(
										"font-pixel text-4xl leading-none",
										alarm ? "text-bad" : "text-ink"
									)}
								>
									{n}
								</span>
								<span className="text-quiet underline-offset-4 group-hover:text-ink group-hover:underline">
									{label}
								</span>
							</Link>
						</li>
					))}
				</ul>
			)}
		</>
	);
}

/** What a new installation still needs. It goes once the first request has come in. */
function FirstSteps({ c }: { c: Counts }) {
	const steps: [title: string, text: string, to: string, done: boolean][] = [
		["Say why", "Add your reasons for using personal data to the data map.", "/map", !!c.purposes],
		[
			"Connect",
			"Add the databases and tools that hold it, and test each one.",
			"/map",
			!!c.systems,
		],
		[
			"Get email",
			"So your team hears about requests, and people hear back.",
			"/settings?tab=email",
			!c.no_email,
		],
		[
			"Try it",
			"Open a request for yourself and follow it to the end.",
			"/requests?new=1",
			!!c.requests,
		],
	];
	return (
		<ol className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
			{steps.map(([title, text, to, done], i) => (
				<li key={title}>
					<Link
						to={to}
						className={cx(
							"block h-full rounded-box border p-5 transition hover:border-ink/40",
							done ? "bg-soft" : "bg-card"
						)}
					>
						<span className="flex h-10 items-center font-pixel text-4xl text-link">
							{done ? <Icon name="consent" className="size-8 text-good" /> : i + 1}
						</span>
						<span className="mt-3 block font-display text-lg font-extrabold">
							{title}
							{done && <span className="sr-only">, done</span>}
						</span>
						<span className="mt-1 block text-quiet">{text}</span>
					</Link>
				</li>
			))}
		</ol>
	);
}

function dues(requests: Request[], incidents: Incident[], vendors: Vendor[]): Due[] {
	return [
		...requests
			// The answer was given in time. Only the watching goes on.
			.filter((r) => r.status !== "monitoring")
			.map((r) => ({
				at: r.due_at,
				label: `${KIND[r.kind]} for ${r.person}`,
				to: `/requests/${r.id}`,
			})),
		...incidents.flatMap((i) =>
			stepsLeft(i).flatMap((s) =>
				s.due ? [{ at: s.due, label: `${s.label}: ${i.title}`, to: "/incidents" }] : []
			)
		),
		...vendors
			.filter((v) => v.renews_on)
			.map((v) => ({
				at: `${v.renews_on}T12:00:00Z`,
				label: `${v.name} contract renews`,
				to: "/vendors",
			})),
	].sort((a, b) => a.at.localeCompare(b.at));
}

const more = "text-sm font-semibold text-link underline-offset-4 hover:underline";

function Health({ systems }: { systems: System[] }) {
	const connected = systems.filter((s) => s.kind !== "manual");
	const failing = connected.filter((s) => s.health === "failing").length;
	const order = { failing: 0, unknown: 1, ok: 2 };
	const tone = { failing: "text-bad", unknown: "text-warn", ok: "text-good" };
	const byHand = systems.length - connected.length;
	return (
		<Card
			title="Your systems"
			action={
				<Link to="/map" className={more}>
					Open the map
				</Link>
			}
		>
			<p className="mb-2 text-quiet">
				{failing
					? `${failing} of ${count(connected.length, "connected system")} cannot be reached.`
					: `${count(connected.length, "connected system")}, none unreachable.`}
				{byHand > 0 && ` ${byHand} more handled by hand.`}
			</p>
			<ul className="-mx-2">
				{connected
					.sort((a, b) => order[a.health] - order[b.health])
					.slice(0, 6)
					.map((s) => (
						<li key={s.id}>
							<Link
								to={`/map?system=${s.id}`}
								className="flex min-h-9 items-center gap-2.5 rounded-control px-2 hover:bg-soft"
							>
								<span className={cx("size-2 shrink-0 rounded-full bg-current", tone[s.health])} />
								<span className="truncate font-semibold">{s.name}</span>
								<span className="ml-auto shrink-0 text-sm text-quiet">
									{s.health === "failing"
										? "Not reachable"
										: s.checked_at
											? `Checked ${away(s.checked_at)}`
											: "Not tested"}
								</span>
							</Link>
						</li>
					))}
			</ul>
		</Card>
	);
}

function Activity({ rows }: { rows: Evidence[] }) {
	return (
		<Card
			title="Lately"
			action={
				<Link to="/evidence" className={more}>
					All evidence
				</Link>
			}
		>
			<Timeline rows={rows} when={away} />
		</Card>
	);
}
