import { useState } from "react";
import { useSearchParams } from "react-router";
import {
	type Control,
	type ControlList,
	type ControlState,
	call,
	type Review,
	useLoad,
} from "../api.ts";
import { useCan } from "../session.ts";
import { Table } from "../table.tsx";
import {
	Badge,
	Button,
	Choices,
	Dialog,
	Download,
	Empty,
	Form,
	Input,
	Loaded,
	Page,
	Problem,
	Radio,
	RadioFault,
	TextArea,
	useAction,
} from "../ui.tsx";
import { away, CONTROL, count, day, time } from "../words.ts";

const TONE: Record<ControlState, "good" | "warn" | "bad" | "quiet"> = {
	in_place: "good",
	gap: "bad",
	due: "warn",
	todo: "warn",
	not_used: "quiet",
	off: "quiet",
};
const needsYou = (c: Control) => ["gap", "due", "todo"].includes(c.state);

/** Security is part of every report, so it cannot be left out. */
const EXTRA = {
	availability: "Availability: the service stays up",
	confidentiality: "Confidentiality: secrets stay secret",
	privacy: "Privacy: personal data is handled well",
};

export function Controls() {
	const list = useLoad<ControlList>("/controls");
	const can = useCan("approver");
	const admin = useCan("admin");
	const [params, setParams] = useSearchParams();
	const [open, setOpen] = useState<"scope" | "export" | null>(null);
	const { busy, error, run } = useAction();
	return (
		<Page
			title="SOC 2 readiness"
			intro="What an auditor will look for, and what you can show today. Vowtro checks some of it every day and reminds you about the rest."
			action={
				<div className="flex flex-wrap gap-2">
					{can && (
						<Button
							look="plain"
							busy={busy}
							onClick={() =>
								run(async () => {
									await call("POST", "/controls/check");
									await list.reload();
								})
							}
						>
							Check now
						</Button>
					)}
					<Button onClick={() => setOpen("export")}>Export for an auditor</Button>
				</div>
			}
		>
			<Problem text={error} />
			<Loaded from={list}>
				{(l) => {
					const chosen = l.controls.find((c) => c.key === params.get("control"));
					return (
						<>
							<Progress l={l} onScope={admin ? () => setOpen("scope") : undefined} />
							<Table
								name="controls"
								rows={l.controls.map((c) => ({ ...c, id: c.key }))}
								to={(c) => `/controls?control=${c.key}`}
								text={(c) => `${c.name} ${c.key} ${c.group} ${c.criteria.join(" ")} ${c.detail}`}
								filters={{
									"Needs you": needsYou,
									"In place": (c) => c.state === "in_place",
									"Checked by Vowtro": (c) => !c.every,
								}}
								empty={<Empty title="No controls" />}
								columns={[
									{
										label: "Control",
										cell: (c) => (
											<>
												<span className="block font-semibold">{c.name}</span>
												<span className="text-sm text-quiet">
													<span className="font-mono">{c.key}</span> · {c.group} ·{" "}
													<span className="font-mono">{c.criteria.join(" ")}</span>
												</span>
											</>
										),
									},
									{
										label: "Now",
										sort: (c) => Object.keys(CONTROL).indexOf(c.state),
										cell: (c) => <Badge tone={TONE[c.state]}>{CONTROL[c.state]}</Badge>,
									},
									{
										label: "Last look",
										wide: true,
										className: "whitespace-nowrap text-quiet",
										sort: (c) => c.at ?? "",
										cell: (c) => (c.at ? away(c.at) : "Never"),
									},
									{
										label: "Next",
										wide: true,
										className: "whitespace-nowrap text-quiet",
										sort: (c) => c.next ?? "",
										cell: (c) => (!c.every ? "Daily" : c.next ? day(c.next) : "Now"),
									},
								]}
							/>
							<p className="max-w-prose text-sm text-quiet">
								This gets you ready. It is not a SOC 2 report: only an independent auditor, a CPA
								firm, can give you one, and it decides whether your controls are enough. The control
								names are ours. The codes such as CC6.1 point to the AICPA’s Trust Services
								Criteria. Processing integrity is not covered yet.
							</p>
							{chosen && (
								<Detail
									key={chosen.key}
									c={chosen}
									can={can}
									onClose={() => setParams({}, { replace: true })}
									reload={list.reload}
								/>
							)}
							{open === "scope" && (
								<Scope
									scope={l.scope}
									onClose={() => setOpen(null)}
									onDone={() => {
										setOpen(null);
										list.reload();
									}}
								/>
							)}
							{open === "export" && <Export onClose={() => setOpen(null)} />}
						</>
					);
				}}
			</Loaded>
		</Page>
	);
}

function Progress({ l, onScope }: { l: ControlList; onScope?: () => void }) {
	return (
		<section
			aria-label="Progress"
			className="flex flex-wrap items-end justify-between gap-x-10 gap-y-4 rounded-box border bg-card p-4 sm:p-5"
		>
			<div className="min-w-0 flex-1 basis-80">
				<p className="flex flex-wrap items-baseline gap-x-3">
					<span className="font-pixel text-5xl leading-none">{l.in_place}</span>
					<span className="text-quiet">
						of {count(l.counted, "control")} in place. {l.open || "None"} need
						{l.open === 1 ? "s" : ""} you.
					</span>
				</p>
				{/* One block for each control, in the order of the list. */}
				<div aria-hidden="true" className="mt-4 flex flex-wrap gap-1">
					{l.controls
						.filter((c) => c.state !== "not_used" && c.state !== "off")
						.map((c) => (
							<span
								key={c.key}
								className={`size-3 rounded-[3px] ${{ good: "bg-good", bad: "bg-bad", warn: "border border-warn", quiet: "" }[TONE[c.state]]}`}
							/>
						))}
				</div>
			</div>
			<div className="grid gap-1.5">
				<p className="text-sm text-quiet">
					In scope: <span className="font-semibold text-ink capitalize">{l.scope.join(", ")}</span>
				</p>
				{onScope && (
					<Button look="plain" onClick={onScope}>
						Change the scope
					</Button>
				)}
			</div>
		</section>
	);
}

function Scope({
	scope,
	onClose,
	onDone,
}: {
	scope: string[];
	onClose: () => void;
	onDone: () => void;
}) {
	const [value, setValue] = useState(scope.filter((s) => s in EXTRA));
	return (
		<Dialog title="What should the audit cover?" onClose={onClose}>
			<Form
				submit="Save"
				onSubmit={async () => {
					await call("PUT", "/controls/scope", { scope: value });
					onDone();
				}}
			>
				<p className="max-w-prose">
					Security is part of every SOC 2 report. Add the others only if your customers ask for them
					or you promise them.
				</p>
				<Choices legend="Also cover" options={EXTRA} value={value} onChange={setValue} />
			</Form>
		</Dialog>
	);
}

const iso = (d: Date) => d.toISOString().slice(0, 10);

function Export({ onClose }: { onClose: () => void }) {
	const [from, setFrom] = useState(() => {
		const d = new Date();
		d.setMonth(d.getMonth() - 3);
		return iso(d);
	});
	const [to, setTo] = useState(iso(new Date()));
	return (
		<Dialog title="Export for an auditor" onClose={onClose}>
			<div className="grid gap-5">
				<p className="max-w-prose">
					A spreadsheet with every review and daily check in this period. A control with nothing in
					it says so. You can also add your auditor to the team as a viewer: they see everything
					here and change nothing.
				</p>
				<div className="grid gap-5 sm:grid-cols-2">
					<Input label="From" type="date" max={to} value={from} onChange={setFrom} />
					<Input label="To" type="date" min={from} value={to} onChange={setTo} />
				</div>
				<Download path={`/controls/export?from=${from}&to=${to}`}>Download</Download>
			</div>
		</Dialog>
	);
}

type History = {
	reviews: Review[];
	checks: { state: "pass" | "fail" | "off"; detail: string; checked_at: string }[];
};
const REVIEW: Record<Review["state"], [name: string, hint: string]> = {
	working: ["It is in place", "You saw it working, and can show it."],
	gap: ["There is a gap", "Something is missing. Say what will happen next."],
	not_used: ["It does not apply", "Say why. An auditor will ask."],
};
const CHECKED = { pass: "Works", fail: "Gap", off: "Not checked" };

function Detail({
	c,
	can,
	onClose,
	reload,
}: {
	c: Control;
	can: boolean;
	onClose: () => void;
	reload: () => Promise<void>;
}) {
	const history = useLoad<History>(`/controls/${c.key}`);
	return (
		<Dialog side="right" title={c.name} onClose={onClose}>
			<div className="grid gap-6">
				<div className="grid gap-3">
					<p className="flex flex-wrap items-center gap-2">
						<Badge tone={TONE[c.state]}>{CONTROL[c.state]}</Badge>
						<span className="font-mono text-sm text-quiet">
							{c.key} · {c.criteria.join(" ")}
						</span>
					</p>
					{c.detail && <p className="whitespace-pre-wrap">{c.detail}.</p>}
					<div>
						<p className="text-sm text-quiet">What an auditor may ask for</p>
						<p>{c.proof}.</p>
					</div>
				</div>
				{c.every ? (
					can && (
						<ReviewForm
							c={c}
							onDone={async () => {
								await Promise.all([reload(), history.reload()]);
							}}
						/>
					)
				) : (
					<p className="text-quiet">
						Vowtro checks this every day. Fix the cause, then check again.
					</p>
				)}
				<section>
					<h3 className="mb-2 text-lg">History</h3>
					<Loaded from={history}>
						{(h) => {
							const rows = [
								...h.reviews.map((r) => ({
									at: r.reviewed_at,
									what: `${REVIEW[r.state][0]}. ${r.note}`,
									who: r.reviewed_by,
									link: r.link,
								})),
								...h.checks.map((r) => ({
									at: r.checked_at,
									what: `${CHECKED[r.state]}. ${r.detail}`,
									who: "Vowtro",
									link: "",
								})),
							];
							return rows.length ? (
								<ol className="divide-y border-y text-sm">
									{rows.map((r) => (
										<li key={r.at + r.what} className="py-2">
											<p className="break-words">{r.what}</p>
											<p className="text-quiet">
												{time(r.at)} · {r.who}
												{r.link && (
													<>
														{" · "}
														<a
															href={r.link}
															target="_blank"
															rel="noreferrer"
															className="text-link underline underline-offset-4"
														>
															Proof
														</a>
													</>
												)}
											</p>
										</li>
									))}
								</ol>
							) : (
								<p className="text-quiet">Nobody has looked at this yet.</p>
							);
						}}
					</Loaded>
				</section>
			</div>
		</Dialog>
	);
}

function ReviewForm({ c, onDone }: { c: Control; onDone: () => Promise<void> }) {
	const blank = { state: "" as Review["state"] | "", note: "", link: c.review?.link ?? "" };
	const [v, setV] = useState({ ...blank, owner: c.review?.owner ?? "" });
	const set = (next: Partial<typeof v>) => setV({ ...v, ...next });
	return (
		<Form
			submit="Save review"
			onSubmit={async () => {
				await call("POST", `/controls/${c.key}/review`, v);
				await onDone();
				setV({ ...v, state: "", note: "" });
			}}
		>
			<fieldset className="grid gap-2">
				<legend className="mb-2 font-semibold">
					Look at it every {c.every === 12 ? "year" : `${c.every} months`}
				</legend>
				{(Object.entries(REVIEW) as [Review["state"], [string, string]][]).map(
					([key, [label, hint]]) => (
						<Radio
							key={key}
							name="state"
							label={label}
							hint={hint}
							checked={v.state === key}
							onChange={() => set({ state: key })}
						/>
					)
				)}
				<RadioFault name="state" />
			</fieldset>
			<TextArea
				label="What did you see?"
				hint="It stays in the evidence, so leave out personal details and passwords."
				required
				value={v.note}
				onChange={(note) => set({ note })}
			/>
			<Input
				label="Link to the proof"
				type="url"
				placeholder="https://"
				value={v.link}
				onChange={(link) => set({ link })}
			/>
			<Input label="Who looks after it?" value={v.owner} onChange={(owner) => set({ owner })} />
		</Form>
	);
}
