import { useState } from "react";
import { useSearchParams } from "react-router";
import {
	type Controller,
	call,
	type Incident,
	type IncidentStep,
	type Records,
	type Risk,
	useLoad,
} from "../api.ts";
import { useCan, useSession } from "../session.ts";
import {
	Badge,
	Button,
	Card,
	Dialog,
	Empty,
	Form,
	Input,
	Loaded,
	Page,
	Radio,
	RadioFault,
	Secret,
	TextArea,
} from "../ui.tsx";
import { away, time } from "../words.ts";

export function Incidents() {
	const list = useLoad<Incident[]>("/incidents");
	const can = useCan("approver");
	const [params, setParams] = useSearchParams();
	const adding = can && params.get("new") !== null;
	const setAdding = (on: boolean) => setParams(on ? { new: "1" } : {}, { replace: !on });
	return (
		<Page
			title="Incidents"
			intro="The steps after a personal data breach, with their clocks. Vowtro never sends a report for you."
			action={can && <Button onClick={() => setAdding(true)}>Report an incident</Button>}
		>
			<Loaded from={list}>
				{(rows) =>
					rows.length ? (
						rows.map((i) => <One key={i.id} i={i} can={can} reload={list.reload} />)
					) : (
						<Empty title="No incidents">
							If personal data is lost or seen by the wrong person, report it here first. Vowtro
							then shows each step and how long is left.
						</Empty>
					)
				}
			</Loaded>
			{adding && (
				<Edit
					onClose={() => setAdding(false)}
					onDone={() => {
						setAdding(false);
						list.reload();
					}}
				/>
			)}
		</Page>
	);
}

const RISK: Record<Risk, [name: string, hint: string]> = {
	unlikely: ["Unlikely to harm anyone", "Such as a lost laptop with an encrypted disk."],
	risk: ["It could harm people", "Your authority has to know within 72 hours."],
	high: ["It could harm people badly", "The people affected have to know too, without delay."],
};

type Props = { i: Incident; can: boolean; reload: () => Promise<void> };

function One({ i, can, reload }: Props) {
	const { modules } = useSession();
	const [open, setOpen] = useState<"edit" | "draft" | null>(null);
	const facts = Object.entries({
		"What it could lead to": i.consequences,
		"What was done about it": i.measures,
		Risk: i.risk && `${RISK[i.risk][0]}. ${i.risk_reason}`,
		"Why the report was late": i.late_reason,
	}).filter(([, v]) => v);
	return (
		<Card
			title={i.title}
			action={i.resolved_at ? <Badge tone="good">Resolved</Badge> : <Badge tone="bad">Open</Badge>}
		>
			<p className="text-quiet">
				Discovered {time(i.discovered_at)}
				{i.people_affected && `. Affected: ${i.people_affected}`}
			</p>
			{i.description && <p className="mt-2 max-w-prose whitespace-pre-wrap">{i.description}</p>}
			{facts.length > 0 && (
				<dl className="mt-3 grid max-w-prose gap-2">
					{facts.map(([k, v]) => (
						<div key={k}>
							<dt className="text-sm text-quiet">{k}</dt>
							<dd className="whitespace-pre-wrap">{v}</dd>
						</div>
					))}
				</dl>
			)}
			<ol className="mt-4 divide-y border-y">
				{i.steps.map((s) => (
					<Step key={s.key} s={s} i={i} can={can} reload={reload} />
				))}
			</ol>
			{can && (
				<div className="mt-4 flex flex-wrap gap-2">
					<Button look="plain" onClick={() => setOpen("edit")}>
						Edit details
					</Button>
					{(modules.gdpr || modules.dpdp) && (
						<Button look="plain" onClick={() => setOpen("draft")}>
							Draft the report
						</Button>
					)}
				</div>
			)}
			{open === "edit" && (
				<Edit
					start={i}
					onClose={() => setOpen(null)}
					onDone={() => {
						setOpen(null);
						reload();
					}}
				/>
			)}
			{open === "draft" && <Draft i={i} onClose={() => setOpen(null)} />}
		</Card>
	);
}

function Step({ s, i, can, reload }: Props & { s: IncidentStep }) {
	const [open, setOpen] = useState(false);
	const late = !s.done && s.needed && !!s.due && Date.parse(s.due) < Date.now();
	const soon = s.when && s.needed ? `Due ${s.when}` : s.when;
	return (
		<li className="flex flex-wrap items-center justify-between gap-3 py-3">
			<div>
				<p className={s.needed || s.done ? "font-semibold" : "text-quiet"}>{s.label}</p>
				<p className={`text-sm ${late ? "font-semibold text-bad" : "text-quiet"}`}>
					{s.done ? `Done ${time(s.done)}` : s.due ? `${soon}: ${away(s.due)}` : soon}
				</p>
			</div>
			<div className="flex flex-wrap items-center gap-2">
				{s.done && <Badge tone="good">Done</Badge>}
				{can && s.key === "risk" && !i.resolved_at && (
					<Button look="plain" onClick={() => setOpen(true)}>
						{s.done ? "Change" : "Decide"}
					</Button>
				)}
				{can && s.key !== "risk" && !s.done && (
					<Button look="plain" onClick={() => setOpen(true)}>
						Mark as done
					</Button>
				)}
			</div>
			{open &&
				(s.key === "risk" ? (
					<Decide i={i} reload={reload} onClose={() => setOpen(false)} />
				) : (
					<Done s={s} i={i} late={late} reload={reload} onClose={() => setOpen(false)} />
				))}
		</li>
	);
}

function Done({
	s,
	i,
	late,
	reload,
	onClose,
}: {
	s: IncidentStep;
	i: Incident;
	late: boolean;
	reload: () => Promise<void>;
	onClose: () => void;
}) {
	const [note, setNote] = useState("");
	const why = late && s.key === "authority_informed";
	return (
		<Dialog title={`${s.label}: is this done?`} onClose={onClose}>
			<Form
				submit="Yes, it is done"
				onSubmit={async () => {
					await call("POST", `/incidents/${i.id}/${s.key}`, { note });
					onClose();
					await reload();
				}}
			>
				<Input
					label={why ? "Why is it late?" : "Note"}
					hint={
						why
							? "The authority has to hear this too. It stays in the evidence."
							: "Optional, such as a reference number. It stays in the evidence."
					}
					required={why}
					value={note}
					onChange={setNote}
				/>
			</Form>
		</Dialog>
	);
}

function Decide({ i, reload, onClose }: Omit<Props, "can"> & { onClose: () => void }) {
	const [risk, setRisk] = useState(i.risk);
	const [reason, setReason] = useState(i.risk_reason);
	return (
		<Dialog title="How risky is it for the people affected?" onClose={onClose}>
			<Form
				submit="Save"
				onSubmit={async () => {
					await call("POST", `/incidents/${i.id}/risk`, { risk, reason });
					onClose();
					await reload();
				}}
			>
				<p className="max-w-prose">
					Think of what the data shows, who may have it now, and what they could do with it. This
					decides who has to be told under GDPR (Articles 33 and 34).
				</p>
				<div className="grid gap-2">
					{(Object.entries(RISK) as [Risk, [string, string]][]).map(([key, [label, hint]]) => (
						<Radio
							key={key}
							name="risk"
							label={label}
							hint={hint}
							checked={risk === key}
							onChange={() => setRisk(key)}
						/>
					))}
					<RadioFault name="risk" />
				</div>
				<TextArea
					label="Why?"
					hint="Your authority can ask for this, even when nobody has to be told."
					required
					value={reason}
					onChange={setReason}
				/>
			</Form>
		</Dialog>
	);
}

/** What both laws ask a report to say, from what is filled in. A person checks it and sends it. */
function draft(i: Incident, us?: Controller) {
	const say = (title: string, text: string, missing: string) =>
		`${title}\n${text.trim() || `[To add: ${missing}]`}`;
	return [
		`Report of a personal data breach\n${us?.name || "[To add: your company’s registered name]"}`,
		say("When we became aware of it", time(i.discovered_at), ""),
		say(
			"What happened",
			[i.title, i.description].filter(Boolean).join("\n"),
			"what kind of breach it is"
		),
		say(
			"Who and what is affected",
			i.people_affected,
			"the kinds and rough number of people and records"
		),
		say("What it could lead to", i.consequences, "the likely consequences for those people"),
		say("What we did and will do", i.measures, "steps to fix it and to limit the harm"),
		say(
			"Who to contact",
			[us?.officer, us?.contact].filter(Boolean).join("\n"),
			"your data protection officer or another contact"
		),
		...(i.late_reason ? [say("Why this report is late", i.late_reason, "")] : []),
	].join("\n\n");
}

function Draft({ i, onClose }: { i: Incident; onClose: () => void }) {
	const { modules } = useSession();
	const records = useLoad<Records>(modules.gdpr ? "/records" : null);
	return (
		<Dialog title="Draft the report" onClose={onClose}>
			<p className="mb-5 max-w-prose">
				Check it, add what is missing, and send it yourself. Most authorities have their own online
				form. You can send what you know now and the rest later.
			</p>
			{(records.data || records.error || !modules.gdpr) && (
				<Secret label="Your report" value={draft(i, records.data?.controller)} />
			)}
		</Dialog>
	);
}

const local = (d: Date) =>
	new Date(d.getTime() - d.getTimezoneOffset() * 60_000).toISOString().slice(0, 16);

function Edit({
	start,
	onClose,
	onDone,
}: {
	start?: Incident;
	onClose: () => void;
	onDone: () => void;
}) {
	const [v, setV] = useState({
		title: start?.title ?? "",
		description: start?.description ?? "",
		people_affected: start?.people_affected ?? "",
		consequences: start?.consequences ?? "",
		measures: start?.measures ?? "",
	});
	const set = (next: Partial<typeof v>) => setV({ ...v, ...next });
	const [at, setAt] = useState(local(new Date(start?.discovered_at ?? Date.now())));
	return (
		<Dialog title={start ? "Edit the details" : "Report an incident"} onClose={onClose}>
			<Form
				submit="Save"
				onSubmit={async () => {
					await call("PUT", "/incidents", {
						...v,
						id: start?.id ?? "",
						discovered_at: start?.discovered_at ?? new Date(at).toISOString(),
					});
					onDone();
				}}
			>
				<Input
					label="What happened?"
					placeholder="Laptop with customer list lost"
					required
					value={v.title}
					onChange={(title) => set({ title })}
				/>
				{!start && (
					<Input
						label="When did you find out?"
						type="datetime-local"
						max={local(new Date())}
						required
						value={at}
						onChange={setAt}
					/>
				)}
				<Input
					label="Who is affected?"
					placeholder="About 200 customers, their names and addresses"
					value={v.people_affected}
					onChange={(people_affected) => set({ people_affected })}
				/>
				<TextArea
					label="Details"
					value={v.description}
					onChange={(description) => set({ description })}
				/>
				<TextArea
					label="What could it lead to?"
					hint="You can fill this in later."
					value={v.consequences}
					onChange={(consequences) => set({ consequences })}
				/>
				<TextArea
					label="What are you doing about it?"
					hint="You can fill this in later."
					value={v.measures}
					onChange={(measures) => set({ measures })}
				/>
			</Form>
		</Dialog>
	);
}
