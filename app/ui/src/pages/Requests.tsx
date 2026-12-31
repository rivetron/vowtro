import { useState } from "react";
import { useNavigate, useSearchParams } from "react-router";
import { call, type Kind, type Purpose, type Request, type Subject, useLoad } from "../api.ts";
import { useCan, useCounts, useSession } from "../session.ts";
import { Table } from "../table.tsx";
import {
	Button,
	Choices,
	cx,
	Dialog,
	Empty,
	Form,
	Input,
	Loaded,
	Page,
	Select,
	StatusBadge,
	TextArea,
} from "../ui.tsx";
import { away, day, KIND, kindsFor, namesUses, SOURCE, STATUS } from "../words.ts";

const ended = (r: Request) => r.status === "completed" || r.status === "closed";
const waiting = (r: Request) =>
	!ended(r) && (r.attention || ["received", "awaiting_approval", "in_review"].includes(r.status));

export function Requests() {
	const [params, setParams] = useSearchParams();
	const latest = useLoad<Request[]>("/requests?open=false", 5000);
	// The latest 200 can leave out an old one that is still open.
	const open = useLoad<Request[]>("/requests?open=true", 5000);
	const list = {
		error: latest.error || open.error,
		data: latest.data &&
			open.data && [
				...latest.data,
				...open.data.filter((r) => !latest.data?.some((x) => x.id === r.id)),
			],
	};
	const { modules } = useSession();
	const can = useCan("approver");
	const adding = params.get("new") !== null;
	return (
		<Page
			title="Requests"
			intro={
				modules.public_form ? (
					<>
						People can send requests at{" "}
						<a className="text-link underline underline-offset-4" href="/request">
							{window.location.host}/request
						</a>
						.
					</>
				) : undefined
			}
			action={
				can && (
					<div className="flex flex-wrap items-center gap-3">
						<PauseDeletions />
						<Button onClick={() => setParams({ new: "1" })}>New request</Button>
					</div>
				)
			}
		>
			<Loaded from={list}>
				{(rows) => (
					<Table
						name="requests"
						rows={rows}
						to={(r) => `/requests/${r.id}`}
						text={(r) =>
							`${KIND[r.kind]} for ${r.person} ${r.ref} ${STATUS[r.status]} ${r.outcome}`
						}
						filters={{
							"Waiting for you": waiting,
							Open: (r) => !ended(r),
							Ended: ended,
						}}
						filter={params.get("show") === "ended" ? "Ended" : "Open"}
						empty={<Empty title="No requests yet" />}
						columns={[
							{
								label: "Request",
								sort: (r) => r.ref,
								cell: (r) => (
									<>
										<span className="block font-semibold">
											{KIND[r.kind]} for {r.person}
										</span>
										<span className="text-sm text-quiet">
											<span className="font-mono">{r.ref}</span>
											<span className="md:hidden"> · {when(r)}</span>
											{ended(r) && r.outcome && (
												<span className="max-md:hidden"> · {r.outcome}</span>
											)}
										</span>
									</>
								),
							},
							{
								label: "Status",
								sort: (r) => STATUS[r.status],
								className: "max-md:text-right",
								cell: (r) => (
									<span className="inline-flex flex-wrap items-center gap-x-3 gap-y-1 max-md:justify-end">
										<StatusBadge r={r} />
										{waiting(r) && r.attention && (
											<span className="text-sm font-semibold text-bad">Needs help</span>
										)}
									</span>
								),
							},
							{
								label: "Came from",
								wide: true,
								sort: (r) => r.source,
								className: "text-quiet",
								cell: (r) => SOURCE[r.source] ?? r.source,
							},
							{
								label: "Due",
								wide: true,
								// What is finished goes after everything that still has a deadline.
								sort: (r) => (ended(r) ? "~" : "") + r.due_at,
								className: "whitespace-nowrap",
								cell: (r) => (
									<span className={cx(late(r) ? "font-semibold text-bad" : "text-quiet")}>
										{when(r)}
									</span>
								),
							},
						]}
						start={["Due", false]}
					/>
				)}
			</Loaded>
			{adding && can && <NewRequest onClose={() => setParams({}, { replace: true })} />}
		</Page>
	);
}

/** Holds back every deletion that has not begun, such as during an incident or a migration. */
function PauseDeletions() {
	const { data, reload } = useCounts();
	const [open, setOpen] = useState(false);
	const [reason, setReason] = useState("");
	if (!data || data.deletions_paused) return null;
	return (
		<>
			<Button look="plain" onClick={() => setOpen(true)}>
				Pause deletions
			</Button>
			{open && (
				<Dialog title="Pause every deletion" onClose={() => setOpen(false)}>
					<Form
						submit="Pause deletions"
						onSubmit={async () => {
							await call("PUT", "/deletions/pause", { reason });
							await reload();
							setOpen(false);
						}}
					>
						<p className="max-w-prose">
							Vowtro deletes nothing in any system until someone lets it go on. Requests still come
							in, use still stops, and people can still approve. Deadlines keep running.
						</p>
						<Input
							label="Why?"
							hint="Everyone who signs in sees this. It stays in the evidence, so leave out personal details."
							placeholder="Moving the shop database"
							required
							value={reason}
							onChange={setReason}
						/>
					</Form>
				</Dialog>
			)}
		</>
	);
}

const late = (r: Request) =>
	!ended(r) && r.status !== "monitoring" && Date.parse(r.due_at) < Date.now();
const when = (r: Request) =>
	r.closed_at
		? `Ended ${day(r.closed_at)}`
		: r.status === "monitoring"
			? "Answered"
			: `${late(r) ? "Was due" : "Due"} ${away(r.due_at)}`;

export function PersonFields({
	value,
	onChange,
}: {
	value: Subject;
	onChange: (s: Subject) => void;
}) {
	return (
		<div className="grid gap-5 sm:grid-cols-2">
			<Input
				label="Email address"
				type="email"
				hint="Or a phone number."
				required={!value.phone?.trim() && !value.external_id?.trim()}
				value={value.email ?? ""}
				onChange={(email) => onChange({ ...value, email })}
			/>
			<Input
				label="Phone number"
				type="tel"
				hint="Include the country code."
				value={value.phone ?? ""}
				onChange={(phone) => onChange({ ...value, phone })}
			/>
		</div>
	);
}

function NewRequest({ onClose }: { onClose: () => void }) {
	const go = useNavigate();
	const { modules } = useSession();
	const purposes = useLoad<Purpose[]>("/purposes");
	const [kind, setKind] = useState<Kind>("erasure");
	const [subject, setSubject] = useState<Subject>({});
	const [chosen, setChosen] = useState<string[]>([]);
	const [message, setMessage] = useState("");
	const [note, setNote] = useState("");
	return (
		<Dialog title="New request" onClose={onClose}>
			<Form
				submit="Open request"
				onSubmit={async () => {
					const r = await call<Request>("POST", "/requests", {
						kind,
						subject,
						message,
						verified_note: note,
						purposes: namesUses(kind) ? chosen : [],
					});
					go(`/requests/${r.id}`);
				}}
			>
				<Select
					label="What does the person want?"
					value={kind}
					onChange={(v) => setKind(v as Kind)}
					options={kindsFor(KIND, modules)}
				/>
				<PersonFields value={subject} onChange={setSubject} />
				<Input
					label="Your own ID for them"
					hint="Optional. Use it if a system finds people by customer number."
					value={subject.external_id ?? ""}
					onChange={(external_id) => setSubject({ ...subject, external_id })}
				/>
				{namesUses(kind) && purposes.data && purposes.data.length > 0 && (
					<Choices
						legend={
							kind === "objection"
								? "Which uses? Leave empty for all that rest on your own interests."
								: "Which uses? Leave empty for all."
						}
						options={Object.fromEntries(purposes.data.map((p) => [p.key, p.name]))}
						value={chosen}
						onChange={setChosen}
					/>
				)}
				<TextArea label="What they wrote" value={message} onChange={setMessage} />
				<Input
					label="How did you check who they are?"
					hint="Work starts once this is filled in. Leave it empty to check later."
					value={note}
					onChange={setNote}
				/>
			</Form>
		</Dialog>
	);
}
