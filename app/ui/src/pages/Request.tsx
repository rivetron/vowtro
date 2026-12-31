import { useEffect, useState } from "react";
import { Link, useParams } from "react-router";
import {
	call,
	type Handed,
	type Part,
	type Proposal,
	type RequestDetail,
	type Status,
	type Task,
	useLoad,
} from "../api.ts";
import { useCan, useCounts, useSession } from "../session.ts";
import {
	Badge,
	Button,
	buttonClass,
	Card,
	Check,
	cx,
	Dialog,
	Form,
	Input,
	Loaded,
	Page,
	Problem,
	Radio,
	RadioFault,
	Select,
	StatusBadge,
	TaskBadge,
	TextArea,
	useAction,
} from "../ui.tsx";
import { away, clock, count, day, KIND, SOURCE, span, time } from "../words.ts";
import { CodeShown, FileCard, HandOver } from "./HandOver.tsx";
import { Timeline } from "./Timeline.tsx";

const STAGES: { label: string; at: Status[] }[] = [
	{ label: "Identity", at: ["received"] },
	{ label: "Check systems", at: ["working"] },
	{ label: "Approval", at: ["awaiting_approval"] },
	{ label: "Delete", at: ["deleting"] },
	{ label: "Watch", at: ["monitoring"] },
	{ label: "Done", at: ["completed"] },
];

/** Someone who asks to see their data gets a file. */
const COPIED: typeof STAGES = [
	{ label: "Identity", at: ["received"] },
	{ label: "Gather", at: ["working"] },
	{ label: "Check", at: ["in_review"] },
	{ label: "Done", at: ["completed"] },
];
const copied = (r: RequestDetail) => r.kind === "access" || r.kind === "portability";

type Props = { r: RequestDetail; reload: () => Promise<void> };

export function RequestPage() {
	const { id } = useParams();
	const loaded = useLoad<RequestDetail>(`/requests/${id}`, 2000);
	const can = useCan("approver");
	const { modules } = useSession();
	const [handed, setHanded] = useState<Handed | null>(null);
	return (
		<Loaded from={loaded}>
			{(r) => {
				// Once a request without systems has ended, its story is all there is to read.
				const alone = !r.tasks.length && !(can && !r.closed_at);
				const resumed = r.tasks.filter((t) => t.action === "recheck_use" && t.found).length;
				return (
					<Page
						title={`${KIND[r.kind]} for ${r.person}`}
						back={{
							to: r.closed_at ? "/requests?show=ended" : "/requests",
							label: "Back to requests",
						}}
						intro={
							<>
								<span className="font-mono">{r.ref}</span> · came from{" "}
								{(SOURCE[r.source] ?? r.source).toLowerCase()} on {day(r.created_at)}
							</>
						}
						action={
							<Link to={`/requests/${r.id}/report`} className={buttonClass("plain")}>
								Evidence report
							</Link>
						}
					>
						<div className="flex flex-wrap items-center gap-3">
							<StatusBadge r={r} />
							{r.round > 1 && <Badge tone="bad">Data came back {count(r.round - 1, "time")}</Badge>}
							{resumed > 0 && <Badge tone="bad">Use started again {count(resumed, "time")}</Badge>}
							{!r.closed_at && r.status !== "monitoring" && (
								<span className="text-quiet">
									Due {day(r.due_at)}, {away(r.due_at)}
									{r.extended_at && `. Moved because: ${r.extension_reason}`}
								</span>
							)}
							{can && modules.gdpr && canExtend(r) && <Extend r={r} reload={loaded.reload} />}
							{r.outcome && <span>{r.outcome}</span>}
						</div>
						{(r.kind === "erasure" || r.kind === "withdrawal") && r.status !== "closed" && (
							<Stages status={r.status} stages={STAGES} />
						)}
						{copied(r) && r.status !== "closed" && <Stages status={r.status} stages={COPIED} />}
						{handed && <CodeShown handed={handed} onClose={() => setHanded(null)} />}
						<div
							className={cx(
								"grid grid-cols-1 items-start gap-5",
								!alone && "xl:grid-cols-[minmax(0,1.9fr)_minmax(0,1fr)]"
							)}
						>
							{!alone && (
								<div className="grid min-w-0 grid-cols-1 gap-5">
									{can && <Action r={r} reload={loaded.reload} onSent={setHanded} />}
									<Steps r={r} reload={loaded.reload} can={can} />
								</div>
							)}
							<div className="grid min-w-0 grid-cols-1 gap-5">
								{can && r.file && (
									<FileCard r={r} file={r.file} reload={loaded.reload} onCode={setHanded} />
								)}
								{can && <Person r={r} />}
								<Card title="Evidence">
									<Timeline rows={r.evidence} when={time} />
								</Card>
							</div>
						</div>
					</Page>
				);
			}}
		</Loaded>
	);
}

const canExtend = (r: RequestDetail) =>
	!r.closed_at &&
	!r.extended_at &&
	r.status !== "monitoring" &&
	!["withdrawal", "grievance", "nomination"].includes(r.kind) &&
	Date.parse(r.due_at) > Date.now();

/** GDPR lets a company take up to two months longer, once, if it tells the person why in time. */
function Extend({ r, reload }: Props) {
	const [open, setOpen] = useState(false);
	const [months, setMonths] = useState("1");
	const [reason, setReason] = useState("");
	const [told, setTold] = useState(false);
	return (
		<>
			<Button look="text" onClick={() => setOpen(true)}>
				Need more time?
			</Button>
			{open && (
				<Dialog title="Move the deadline" onClose={() => setOpen(false)}>
					<Form
						submit="Move the deadline"
						onSubmit={async () => {
							if (!told) throw new Error("Tell the person first. Vowtro does not do this for you.");
							await call("POST", `/requests/${r.id}/extend`, { months: Number(months), reason });
							setOpen(false);
							await reload();
						}}
					>
						<p className="max-w-prose">
							GDPR allows this once, for a request that is complex or one of many. The person has to
							hear about it, and why, within the first month.
						</p>
						<Select
							label="How much longer?"
							value={months}
							onChange={setMonths}
							options={{ 1: "One month", 2: "Two months" }}
						/>
						<Input
							label="Why?"
							hint="This stays in the evidence, so leave out personal details."
							required
							value={reason}
							onChange={setReason}
						/>
						<Check label="I told the person, and why" checked={told} onChange={setTold} />
					</Form>
				</Dialog>
			)}
		</>
	);
}

function Stages({ status, stages }: { status: Status; stages: typeof STAGES }) {
	const now = stages.findIndex((s) => s.at.includes(status));
	return (
		<ol
			className={cx(
				"grid gap-x-2 gap-y-4",
				stages.length === 4 ? "grid-cols-4" : "grid-cols-3 sm:grid-cols-6"
			)}
			aria-label="Progress"
		>
			{stages.map((s, i) => {
				const done = i < now || status === "completed";
				return (
					<li
						key={s.label}
						aria-current={i === now ? "step" : undefined}
						className={`border-t-2 pt-2 text-sm font-semibold ${done ? "border-good" : i === now ? "border-link" : "border-line text-quiet"}`}
					>
						{s.label}
						{done && <span className="sr-only"> finished</span>}
					</li>
				);
			})}
		</ol>
	);
}

function Person({ r }: { r: RequestDetail }) {
	if (!r.subject)
		return r.closed_at ? (
			<p className="text-quiet">The person’s details were wiped when this request ended.</p>
		) : null;
	return (
		<Card title="The person">
			<dl className="flex flex-wrap gap-x-10 gap-y-3">
				{Object.entries({
					Email: r.subject.email,
					Phone: r.subject.phone,
					"Your ID": r.subject.external_id,
					Uses: r.purposes.join(", "),
				})
					.filter(([, v]) => v)
					.map(([k, v]) => (
						<div key={k}>
							<dt className="text-sm text-quiet">{k}</dt>
							<dd className="font-semibold break-all">{v}</dd>
						</div>
					))}
			</dl>
			{r.message && (
				<blockquote className="mt-4 border-l-4 pl-4 whitespace-pre-wrap">{r.message}</blockquote>
			)}
			<p className="mt-4 text-sm text-quiet">
				These details are encrypted, and wiped when the request ends.
			</p>
		</Card>
	);
}

function Action({ r, reload, onSent }: Props & { onSent: (h: Handed) => void }) {
	switch (r.status) {
		case "received":
			return <Verify r={r} reload={reload} />;
		case "awaiting_approval":
			return <Approve key={r.round} r={r} reload={reload} />;
		case "deleting":
			return r.waits_until ? <Waiting r={r} until={r.waits_until} reload={reload} /> : null;
		case "in_review":
			return (
				<>
					{copied(r) && <HandOver r={r} reload={reload} onSent={onSent} />}
					<Answer r={r} reload={reload} />
				</>
			);
	}
	return null;
}

function Verify({ r, reload }: Props) {
	const [note, setNote] = useState("");
	const asked = r.evidence.some((e) => e.type === "person.told");
	return (
		<Card title="Check who they are">
			<Form
				submit="Identity confirmed, start"
				onSubmit={async () => {
					await call("POST", `/requests/${r.id}/verify`, { note });
					await reload();
				}}
				extra={<CloseRequest r={r} reload={reload} />}
			>
				<p className="max-w-prose">
					{r.confirmed_at
						? "They confirmed from their inbox that the email address is theirs. Check the other details before you start, such as the phone number."
						: asked && !r.subject?.phone
							? "Vowtro emailed them a link. Once they confirm, this starts by itself. If they do not, reach them through a contact you already have."
							: "Anyone can type someone else’s address into a form. Reach the person through a contact you already have before you start."}
				</p>
				<Input
					label="How did you check?"
					placeholder="Replied from the email address on their account"
					required
					value={note}
					onChange={setNote}
				/>
			</Form>
		</Card>
	);
}

const EXPLAIN: Partial<Record<RequestDetail["kind"], string>> = {
	access:
		"For when you gave them the file yourself, or answered in another way. Vowtro then ends the request and deletes the copy.",
	correction: "Fix the data in each system that holds it, and tell the person.",
	grievance: "Reply to the person, then note what you decided.",
	nomination:
		"Save the named person in your own customer record, and tell the person who asked that you did. Vowtro wipes the name when you close this.",
	portability:
		"For when you gave them the file yourself, or sent it to the company they named. Vowtro then ends the request and deletes the copy.",
	objection:
		"The uses are already stopped, and Vowtro keeps checking. If this is about marketing, it has to stay that way. For another use, you can only go on if your reasons weigh more than the person’s. Tell them what you decided.",
	restriction:
		"The uses are already stopped, and Vowtro keeps checking. Keep the data but do not use it, and tell the person before you start again.",
};

/** What the team writes to the person. Vowtro sends it. */
function Words({
	r,
	value,
	onChange,
	must,
}: {
	r: RequestDetail;
	value: string;
	onChange: (v: string) => void;
	/** Something is kept, and they may know why. */
	must?: boolean;
}) {
	if (!r.tells_person) return null;
	const deciding = r.status === "awaiting_approval";
	return (
		<TextArea
			label={must ? "Tell them what you keep, and why" : `Email to ${r.person}`}
			hint={
				deciding
					? "Vowtro emails them once this is done. Your words are added to it, exactly as you type them."
					: `Your words, exactly as you type them. Leave it empty if you answered them in another way.${["access", "portability"].includes(r.kind) ? " Do not put their data in it." : ""}`
			}
			maxLength={4000}
			required={must}
			value={value}
			onChange={onChange}
		/>
	);
}

function Answer({ r, reload }: Props) {
	const [outcome, setOutcome] = useState("");
	const [answer, setAnswer] = useState("");
	return (
		<Card title={copied(r) ? "Already answered?" : "Answer the person"}>
			<Form
				submit="Mark as answered"
				look={copied(r) ? "plain" : "main"}
				onSubmit={async () => {
					await call("POST", `/requests/${r.id}/finish`, {
						outcome,
						answer,
						answered: true,
						new_signup: false,
					});
					await reload();
				}}
				extra={<CloseRequest r={r} reload={reload} />}
			>
				<p className="max-w-prose">{EXPLAIN[r.kind]}</p>
				<Input
					label="What did you do?"
					hint="This stays in the evidence, so leave out personal details."
					required
					value={outcome}
					onChange={setOutcome}
				/>
				<Words r={r} value={answer} onChange={setAnswer} />
			</Form>
		</Card>
	);
}

type Choice = { delete: boolean; reason: string };

function firstChoice(p: Proposal): Choice {
	return {
		delete: !p.hold_reason && p.other_uses.length === 0,
		reason:
			p.hold_reason || (p.other_uses.length ? `Still used for ${p.other_uses.join(", ")}` : ""),
	};
}

function Approve({ r, reload }: Props) {
	const rows = r.proposal ?? [];
	const [changed, setChanged] = useState<Record<string, Choice>>({});
	const choice = (p: Proposal) => changed[p.system_id] ?? firstChoice(p);
	const decide = rows.filter((p) => !(p.status === "done" && p.found === 0));
	const clear = rows.filter((p) => p.status === "done" && p.found === 0);
	const deleting = decide.filter((p) => choice(p).delete);
	const [answer, setAnswer] = useState("");
	return (
		<Card
			title={r.round > 1 ? "Deleted data came back" : "Decide what is deleted"}
			className="border-2 border-link"
		>
			{r.agreed_again && r.agreed_again.length > 0 && (
				<p className="mb-4 rounded-control bg-tint p-4">
					This person agreed to {r.agreed_again.join(", ")} after sending this request. They may
					have signed up again.
				</p>
			)}
			<Form
				submit={
					deleting.length
						? `Approve deletion from ${count(deleting.length, "system")}`
						: "Keep everything"
				}
				onSubmit={async () => {
					await call("POST", `/requests/${r.id}/approve`, {
						round: r.round,
						choices: decide.map((p) => ({ system_id: p.system_id, ...choice(p) })),
						answer,
					});
					await reload();
				}}
				extra={<CloseRequest r={r} reload={reload} />}
			>
				<ul className="divide-y">
					{decide.map((p) => {
						const c = choice(p);
						const ours = p.kind !== "manual" && !p.allow_delete;
						const set = (next: Partial<Choice>) =>
							setChanged({ ...changed, [p.system_id]: { ...c, ...next } });
						return (
							<li key={p.system_id} className="grid gap-3 py-4 md:grid-cols-2">
								<div>
									<Check
										label={`Delete from ${p.system}`}
										hint={<Found p={p} />}
										checked={c.delete}
										onChange={(on) => set({ delete: on, reason: on ? "" : firstChoice(p).reason })}
									/>
									<ul className="ml-8 text-sm text-warn">
										{ours && c.delete && (
											<li className="text-quiet">
												Your team deletes here{p.looks && ", and Vowtro looks again afterwards"}.
											</li>
										)}
										{p.hold_reason && <li>On hold: {p.hold_reason}</li>}
										{p.other_uses.length > 0 && <li>Still used for: {p.other_uses.join(", ")}</li>}
										{p.uncovered.length > 0 && (
											<li>
												Not covered: <span className="font-mono">{p.uncovered.join(", ")}</span>. A
												deletion leaves {p.uncovered.length === 1 ? "it" : "them"} behind until an
												admin decides in the{" "}
												<Link to="/map" className="underline underline-offset-4">
													data map
												</Link>
												.
											</li>
										)}
										{p.kept?.map((f) => (
											<li key={f.field} className="text-quiet">
												Kept: <span className="font-mono">{f.field}</span>. {f.reason}
											</li>
										))}
									</ul>
								</div>
								{(!c.delete || p.hold_reason) && (
									<Input
										label={c.delete ? "Why can it be deleted despite the hold?" : "Why is it kept?"}
										aria-label={`${c.delete ? "Why delete from" : "Why keep in"} ${p.system}`}
										required
										value={c.reason}
										onChange={(reason) => set({ reason })}
									/>
								)}
							</li>
						);
					})}
				</ul>
				{clear.length > 0 && (
					<p className="text-quiet">
						Nothing was found in {clear.map((p) => p.system).join(", ")}.
					</p>
				)}
				{r.not_included && r.not_included.length > 0 && (
					<p className="text-quiet">Not part of this request: {r.not_included.join(", ")}.</p>
				)}
				<Words
					r={r}
					value={answer}
					onChange={setAnswer}
					must={r.round === 1 && deleting.length < decide.length}
				/>
				<p className="max-w-prose text-sm text-quiet">
					{r.cancel_seconds > 0
						? `Nothing is deleted for ${span(r.cancel_seconds)} after you approve, and you can cancel until then. After that it cannot be undone.`
						: "Deletion cannot be undone here."}{" "}
					Reasons stay in the evidence, so leave out personal details.
				</p>
			</Form>
		</Card>
	);
}

/** The time between an approval and the deletion. Someone can still change their mind. */
function Waiting({ r, reload, until }: Props & { until: string }) {
	const { busy, error, run } = useAction();
	const paused = useCounts().data?.deletions_paused;
	const [now, setNow] = useState(Date.now);
	useEffect(() => {
		const tick = setInterval(() => setNow(Date.now()), 1000);
		return () => clearInterval(tick);
	}, []);
	const steps = r.tasks.filter((t) => t.action === "delete" && t.status === "pending");
	const left = Math.max(0, Math.ceil((Date.parse(until) - now) / 1000));
	return (
		<Card title="Approved, and not started yet" className="border-2 border-link">
			{paused && left === 0 ? (
				<p>
					Deletion from {count(steps.length, "system")} starts once {paused.by} or someone else lets
					deletions go on.
				</p>
			) : (
				<p className="flex flex-wrap items-baseline gap-x-3">
					<span className="font-pixel text-4xl leading-none tabular-nums" aria-hidden>
						{clock(left)}
					</span>
					<span>
						Deletion from {count(steps.length, "system")} starts at {time(until)}.
					</span>
				</p>
			)}
			<p className="mt-3 max-w-prose text-quiet">
				Until then nothing has changed in {steps.map((t) => t.system).join(", ")}. If you cancel,
				someone decides again.
			</p>
			<div className="mt-4 flex flex-wrap items-center gap-4">
				<Button
					look="plain"
					busy={busy}
					onClick={() =>
						run(async () => {
							await call("POST", `/requests/${r.id}/approve/cancel`);
							await reload();
						})
					}
				>
					Cancel the deletion
				</Button>
				<Problem text={error} />
			</div>
		</Card>
	);
}

function Found({ p }: { p: Proposal }) {
	if (p.status === "failed")
		return <span className="text-bad">Could not be checked: {p.error}</span>;
	if (p.found === null) return p.detail;
	return (
		<>
			{`${count(p.found, "record")} found. ${p.detail}`}
			<Parts parts={p.parts} />
		</>
	);
}

const DOES: Record<Part["action"], string> = { delete: "deleted", clear: "changed", keep: "left" };

/** What a deletion does in each table, so that nobody approves a number they did not see. */
function Parts({ parts }: { parts: Part[] | null }) {
	const rows = (parts ?? []).filter((p) => p.table && p.rows > 0 && p.action !== "keep");
	if (!rows.length) return null;
	return (
		<span className="mt-1 flex flex-wrap gap-x-4 gap-y-1">
			{rows.map((p) => (
				<span key={p.table + p.action}>
					<span className="font-mono break-all">{p.table}</span> {count(p.rows, "row")}{" "}
					{DOES[p.action]}
				</span>
			))}
		</span>
	);
}

function CloseRequest({ r, reload }: Props) {
	const [open, setOpen] = useState(false);
	const [outcome, setOutcome] = useState("");
	const [signup, setSignup] = useState(false);
	const [answer, setAnswer] = useState("");
	return (
		<>
			<Button look="text" onClick={() => setOpen(true)}>
				Close without {r.status === "in_review" ? "answering" : "deleting"}
			</Button>
			{open && (
				<Dialog title="Close this request" onClose={() => setOpen(false)}>
					{(r.kind === "objection" || r.kind === "restriction") && r.status === "in_review" && (
						<p className="mb-5">
							Vowtro stops checking, and you can use the data again. Tell the person your reasons
							within a month, and that they can complain to a data protection authority.
						</p>
					)}
					{r.kind === "withdrawal" && r.status === "awaiting_approval" && (
						<p className="mb-5">
							Nothing is deleted. The request stays open until the last check that use is still
							stopped.
						</p>
					)}
					<Form
						submit="Close request"
						onSubmit={async () => {
							await call("POST", `/requests/${r.id}/finish`, {
								outcome,
								answer,
								answered: false,
								new_signup: signup,
							});
							setOpen(false);
							await reload();
						}}
					>
						<Input
							label="Why?"
							hint="This stays in the evidence, so leave out personal details."
							required
							value={outcome}
							onChange={setOutcome}
						/>
						<Words r={{ ...r, status: "in_review" }} value={answer} onChange={setAnswer} />
						{r.status === "awaiting_approval" && (
							<Check
								label="They signed up again"
								hint="Vowtro stops checking on them, now and after a restore."
								checked={signup}
								onChange={setSignup}
							/>
						)}
					</Form>
				</Dialog>
			)}
		</>
	);
}

const ACTION: Record<Task["action"], string> = {
	stop: "Stop use",
	preview: "Count records",
	delete: "Delete",
	recheck: "Check again",
	recheck_use: "Check use",
	copy: "Copy their data",
};

const looked = (n: number) => (n === 0 ? "Nothing found" : `${count(n, "record")} found`);
const FOUND: Record<Task["action"], (n: number) => string> = {
	stop: looked,
	preview: looked,
	delete: (n) => (n === 0 ? "Nothing was there" : `${count(n, "record")} removed`),
	recheck: looked,
	copy: (n) => (n === 0 ? "Nothing found" : `${count(n, "record")} copied`),
	recheck_use: (n) => (n === 0 ? "Not in use" : `${count(n, "record")} in use again, and stopped`),
};

function Steps({ r, reload, can }: Props & { can: boolean }) {
	if (!r.tasks.length) return null;
	const open = !r.closed_at;
	return (
		<Card title="Steps">
			<ul className="divide-y">
				{r.tasks.map((t) => (
					<li key={t.id} className="grid gap-2 py-3 sm:grid-cols-[1fr_auto] sm:items-center">
						<div>
							<p>
								<span className="font-semibold">{t.system}</span> · {ACTION[t.action]}
								{t.label && ` after ${t.label}`}
								{r.round > 1 && <span className="text-quiet"> · round {t.round}</span>}
							</p>
							<p className="text-sm text-quiet">
								{t.status === "pending" && Date.parse(t.run_at) > Date.now()
									? `Runs ${time(t.run_at)}`
									: null}
								{t.status === "done" && t.found !== null && FOUND[t.action](t.found)}
								{t.status === "done" && t.found !== null && t.detail && "."}
								{t.detail && <span> {t.detail}</span>}
							</p>
							{t.error && <p className="text-sm break-words text-bad">{t.error}</p>}
							{t.error && t.action === "delete" && t.parts && (
								<div className="text-sm">
									<Parts parts={t.parts} />
								</div>
							)}
						</div>
						<div className="flex flex-wrap items-center gap-2">
							{t.status === "kept" && t.found === 0 ? (
								<Badge tone="quiet">Not needed</Badge>
							) : (
								<TaskBadge status={t.status} />
							)}
							{can && open && (
								<Help
									t={t}
									reload={reload}
									seen={r.tasks.some(
										(p) =>
											p.action === "preview" &&
											p.system_id === t.system_id &&
											p.round === t.round &&
											!!p.found
									)}
								/>
							)}
						</div>
					</li>
				))}
			</ul>
		</Card>
	);
}

function Help({
	t,
	seen,
	reload,
}: {
	t: Task;
	/** Vowtro found something there itself, so there is no question of whether there was anything. */
	seen: boolean;
	reload: () => Promise<void>;
}) {
	const { busy, error, run } = useAction();
	const [open, setOpen] = useState(false);
	const [note, setNote] = useState("");
	const [holds, setHolds] = useState("");
	const [held, setHeld] = useState<"" | "yes" | "no">("");
	const asks = t.action === "delete" && !seen;
	const searched = asks && held === "no";
	const copying = t.action === "copy";
	const checks = t.action === "delete" && t.looks;
	const more = t.status === "failed" && t.action === "delete" && t.parts;
	const rows = (t.parts ?? []).reduce((n, p) => n + (p.action === "keep" ? 0 : p.rows), 0);
	const confirmable =
		t.action !== "preview" && (t.status === "failed" || t.status === "needs_person");
	return (
		<>
			{more && (
				<Button
					look="plain"
					busy={busy}
					onClick={() =>
						run(async () => {
							await call("POST", `/tasks/${t.id}/approve`, { rows });
							await reload();
						})
					}
				>
					Approve all {rows}
				</Button>
			)}
			{t.status === "failed" && (
				<Button
					look="plain"
					busy={busy}
					onClick={() =>
						run(async () => {
							await call("POST", `/tasks/${t.id}/retry`);
							await reload();
						})
					}
				>
					Try again
				</Button>
			)}
			{confirmable && (
				<Button look="plain" onClick={() => setOpen(true)}>
					{copying ? "Add what it holds" : "I did this by hand"}
				</Button>
			)}
			<Problem text={error} />
			{open && (
				<Dialog title={`${ACTION[t.action]}: ${t.system}`} onClose={() => setOpen(false)}>
					<Form
						submit={checks ? "Check and confirm" : "Confirm"}
						onSubmit={async () => {
							await call("POST", `/tasks/${t.id}/confirm`, {
								note,
								...(copying && { holds }),
								...(searched && { nothing: true }),
							});
							setOpen(false);
							await reload();
						}}
					>
						{checks && (
							<p className="max-w-prose">
								Vowtro looks in {t.system} first. If it still finds this person, the step stays
								open.
							</p>
						)}
						{copying && (
							<TextArea
								label="What it holds about them"
								hint="Text, or JSON from an export. It goes into their file, encrypted until then. Leave it empty if there is nothing."
								rows={6}
								value={holds}
								onChange={setHolds}
							/>
						)}
						{asks && (
							<fieldset className="grid gap-2">
								<legend className="mb-2 font-semibold">What was there?</legend>
								<Radio
									name="held"
									label="I deleted what was there"
									hint={`${t.system} held data about this person.`}
									checked={held === "yes"}
									onChange={() => setHeld("yes")}
								/>
								<Radio
									name="held"
									label="There was nothing"
									hint="You looked, and it holds nothing about them."
									checked={held === "no"}
									onChange={() => setHeld("no")}
								/>
								<RadioFault name="held" />
							</fieldset>
						)}
						<Input
							label={
								copying || searched
									? "Where did you look?"
									: "What did you do, and where is the proof?"
							}
							hint="This note is the only proof of the step, and your name is recorded with it. Leave out personal details."
							placeholder={
								copying || searched
									? "Searched the ledger by email"
									: "Removed from the ledger, ticket 12"
							}
							required
							minLength={8}
							value={note}
							onChange={setNote}
						/>
					</Form>
				</Dialog>
			)}
		</>
	);
}
