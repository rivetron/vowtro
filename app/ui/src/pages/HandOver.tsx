import { useState } from "react";
import {
	call,
	type FileState,
	type Handed,
	type PersonCopy,
	type RequestDetail,
	save,
} from "../api.ts";
import {
	Badge,
	Button,
	Card,
	Check,
	cx,
	Dialog,
	Fold,
	Form,
	Input,
	Problem,
	Secret,
	TextArea,
	useAction,
} from "../ui.tsx";
import { away, count, day } from "../words.ts";

type Props = {
	r: RequestDetail;
	reload: () => Promise<void>;
	onSent: (h: Handed) => void;
};

const ABOUT = {
	access:
		"One file with what your systems hold about this person, what you use it for and who else gets it. Check it before it goes out. Leave out anything about other people, and business secrets.",
	portability:
		"One file with what your systems hold about this person. They have a right to what they gave you, for uses that rest on their consent or on a contract. You can leave out the rest.",
};

/** One key for each thing that can be left out: a system, a table or a column. */
const place = (...parts: string[]) => JSON.stringify(parts);

/** Someone asked to see their data. The team checks the copy and hands it over. */
export function HandOver({ r, reload, onSent }: Props) {
	const [copy, setCopy] = useState<PersonCopy | null>(null);
	const [out, setOut] = useState<string[]>([]);
	const [check, setCheck] = useState("");
	const [answer, setAnswer] = useState("");
	const [format, setFormat] = useState("");
	const { busy, error, run } = useAction();
	const steps = r.tasks.filter((t) => t.action === "copy");
	const open = steps.filter((t) => t.status !== "done");
	const again = async () => {
		await call("POST", `/requests/${r.id}/copy/again`);
		await reload();
	};
	if (!steps.length)
		return (
			<Card title="Gather their data">
				<p className="mb-4 max-w-prose">
					Vowtro can copy what your systems hold about this person into one file, for you to check.
				</p>
				<Button busy={busy} onClick={() => run(again)}>
					Gather it
				</Button>
				<Problem text={error} />
			</Card>
		);
	const leave_out = out.map((key) => {
		const [system_id, table = "", column = ""] = JSON.parse(key) as string[];
		return { system_id, table, column };
	});
	const flip = (key: string) =>
		setOut(out.includes(key) ? out.filter((k) => k !== key) : [...out, key]);
	return (
		<Card title="Check the copy, then hand it over" className="border-2 border-link">
			<p className="max-w-prose">{ABOUT[r.kind as keyof typeof ABOUT]}</p>
			{open.length > 0 && (
				<p className="mt-4 rounded-control bg-tint p-4">
					{open.map((t) => t.system).join(", ")} {open.length === 1 ? "is" : "are"} still missing.
					Finish {open.length === 1 ? "that step" : "those steps"} below first.
				</p>
			)}
			{!copy && (
				<div className="mt-4 grid justify-items-start gap-3">
					<div className="flex flex-wrap items-center gap-3">
						<Button
							busy={busy}
							disabled={open.length > 0}
							onClick={() => run(async () => setCopy(await call("POST", `/requests/${r.id}/copy`)))}
						>
							Look at the copy
						</Button>
						<Button look="text" onClick={() => run(again)}>
							Gather it again
						</Button>
					</div>
					<p className="text-sm text-quiet">
						The evidence notes who looked. Vowtro deletes the copy when this request ends.
					</p>
					<Problem text={error} />
				</div>
			)}
			{copy && (
				<>
					<Review copy={copy} out={out} flip={flip} />
					<Form
						submit={r.tells_person ? `Send it to ${r.person}` : "Download the file"}
						onSubmit={async () => {
							if (r.tells_person && !format) {
								onSent(
									await call<Handed>("POST", `/requests/${r.id}/copy/send`, {
										check,
										leave_out,
										answer,
									})
								);
								await reload();
								return;
							}
							await save(`/requests/${r.id}/copy/file`, {
								check,
								leave_out,
								format: format === "json" ? "json" : "",
							});
							await reload();
						}}
					>
						<Input
							label="How did you check a second time that it is them?"
							hint="Call the number on their account, or ask while they are signed in. Someone who only got into their inbox must not get the rest."
							placeholder="Called the number on their account"
							required
							value={check}
							onChange={setCheck}
						/>
						<HowToSend tells={r.tells_person} format={format} onChange={setFormat} />
						{r.tells_person && !format && (
							<TextArea
								label="A note to go with it"
								hint="Optional. It goes into the email, exactly as you type it, so leave their data out."
								maxLength={4000}
								value={answer}
								onChange={setAnswer}
							/>
						)}
					</Form>
				</>
			)}
		</Card>
	);
}

function HowToSend({
	tells,
	format,
	onChange,
}: {
	tells: boolean;
	format: string;
	onChange: (format: string) => void;
}) {
	const ways = {
		...(tells && {
			"": "Vowtro emails them a link, and you tell them the code that opens it",
		}),
		page: "I hand it over myself, as a page to read",
		json: "I hand it over myself, as JSON for another service",
	};
	const chosen = tells ? format : format || "page";
	return (
		<fieldset className="grid gap-1">
			<legend className="mb-1 font-semibold">How do they get it?</legend>
			{Object.entries(ways).map(([value, text]) => (
				<label key={value} className="flex min-h-9 items-start gap-3 py-1">
					<input
						type="radio"
						name="way"
						className="mt-0.5 size-5 shrink-0"
						checked={chosen === value}
						onChange={() => onChange(value)}
					/>
					{text}
				</label>
			))}
		</fieldset>
	);
}

const FEW = 10;

/** What is in the copy. Everything goes out unless someone unticks it. */
function Review({
	copy,
	out,
	flip,
}: {
	copy: PersonCopy;
	out: string[];
	flip: (key: string) => void;
}) {
	const lists: [string, string[]][] = [
		["What you use it for", copy.uses.map((u) => u.name)],
		["Who else gets it", copy.shared_with.map((v) => v.name)],
		["What they agreed to", [...new Set(copy.agreed.map((a) => a.use))]],
		["Never copied, because it looks like a secret", copy.left_out],
	];
	return (
		<div className="my-5 grid grid-cols-1 gap-5 border-y py-5">
			<p className="text-sm text-quiet">
				Everything that is ticked goes into the file. Untick a column, a table or a system to leave
				it out. The file then names what is missing.
			</p>
			{copy.systems.length === 0 && <p>None of your systems holds anything about them.</p>}
			{copy.systems.map((s) => {
				const all = place(s.id);
				const kept = !out.includes(all);
				const rows = s.tables.reduce((n, t) => n + t.rows.length, 0);
				return (
					<Fold
						key={s.id}
						open
						summary={
							<span>
								<span className="font-semibold">{s.name}</span>{" "}
								<span className={kept ? "text-quiet" : "text-warn"}>
									{kept ? count(rows, "record") : "left out"}
								</span>
							</span>
						}
					>
						<div className="grid grid-cols-1 gap-4 pt-1 sm:pl-6">
							<Check label={`Include ${s.name}`} checked={kept} onChange={() => flip(all)} />
							{kept &&
								s.tables.map((t) => (
									<Rows
										key={t.table}
										system={s.id}
										name={t.table}
										only={s.tables.length === 1}
										rows={t.rows}
										out={out}
										flip={flip}
									/>
								))}
						</div>
					</Fold>
				);
			})}
			<dl className="grid gap-4 sm:grid-cols-2">
				{lists
					.filter(([, all]) => all.length)
					.map(([title, all]) => (
						<div key={title}>
							<dt className="text-sm text-quiet">{title}</dt>
							<dd className="wrap-anywhere">{all.join(", ")}</dd>
						</div>
					))}
			</dl>
		</div>
	);
}

const isObject = (v: unknown): v is Record<string, unknown> =>
	typeof v === "object" && v !== null && !Array.isArray(v);
const text = (v: unknown) =>
	v === null || v === undefined ? "" : typeof v === "object" ? JSON.stringify(v) : String(v);

function Rows({
	system,
	name,
	only,
	rows,
	out,
	flip,
}: {
	system: string;
	name: string;
	/** The system has no other table, so its own tick is enough. */
	only: boolean;
	rows: unknown[];
	out: string[];
	flip: (key: string) => void;
}) {
	const [all, setAll] = useState(false);
	const columns = [...new Set(rows.flatMap((r) => (isObject(r) ? Object.keys(r) : [])))];
	const table = place(system, name);
	const kept = !out.includes(table);
	const shown = all ? rows : rows.slice(0, FEW);
	return (
		<div className="grid grid-cols-1 gap-2">
			{only ? (
				<p className="font-mono text-sm wrap-anywhere">{name}</p>
			) : (
				<label className="flex min-h-9 items-center gap-3">
					<input
						type="checkbox"
						className="size-4 shrink-0"
						checked={kept}
						onChange={() => flip(table)}
					/>
					<span className={cx("font-mono text-sm wrap-anywhere", !kept && "line-through")}>
						{name}
					</span>
				</label>
			)}
			{kept && (
				<div className="scroll-area overflow-x-auto rounded-control border">
					<table className="w-full text-left text-sm">
						{columns.length > 0 && (
							<thead>
								<tr className="border-b">
									{columns.map((c) => {
										const key = place(system, name, c);
										return (
											<th key={c} scope="col" className="px-3 py-2 font-normal">
												<label className="flex min-h-9 items-center gap-2 whitespace-nowrap">
													<input
														type="checkbox"
														className="size-4 shrink-0"
														checked={!out.includes(key)}
														onChange={() => flip(key)}
													/>
													<span className="font-mono">{c}</span>
												</label>
											</th>
										);
									})}
								</tr>
							</thead>
						)}
						<tbody>
							{shown.map((row, i) => (
								// biome-ignore lint/suspicious/noArrayIndexKey: the rows never change their order
								<tr key={i} className="border-b last:border-0">
									{isObject(row) ? (
										columns.map((c) => (
											<td
												key={c}
												className={cx(
													"max-w-72 px-3 py-2 align-top wrap-anywhere",
													out.includes(place(system, name, c)) && "text-quiet line-through"
												)}
											>
												{text(row[c])}
											</td>
										))
									) : (
										<td colSpan={columns.length || 1} className="px-3 py-2 whitespace-pre-wrap">
											{text(row)}
										</td>
									)}
								</tr>
							))}
						</tbody>
					</table>
				</div>
			)}
			{kept && rows.length > FEW && !all && (
				<div>
					<Button look="text" onClick={() => setAll(true)}>
						Show all {rows.length}
					</Button>
				</div>
			)}
		</div>
	);
}

/** The code is shown once, right after the file was sent. */
export function CodeShown({ handed, onClose }: { handed: Handed; onClose: () => void }) {
	return (
		<Dialog title="Now tell them the code" onClose={onClose}>
			<div className="grid grid-cols-1 gap-5">
				<p className="max-w-prose">
					The link alone does not open the file. Read this code to them on the phone, or show it
					while they are signed in. Do not email it. Vowtro shows it only now.
				</p>
				<Secret label="The code" value={handed.code} big />
				<Fold summary="They cannot find the email">
					<div className="grid gap-3 pt-2">
						<p>You can also give them the link yourself. It works until {day(handed.until)}.</p>
						<Secret label="The link" value={handed.link} />
					</div>
				</Fold>
			</div>
		</Dialog>
	);
}

/** How the file is doing after it was sent. */
export function FileCard({
	r,
	file,
	reload,
	onCode,
}: {
	r: RequestDetail;
	file: FileState;
	reload: () => Promise<void>;
	onCode: (h: Handed) => void;
}) {
	const { busy, error, run } = useAction();
	return (
		<Card title="Their file">
			<div className="grid justify-items-start gap-3">
				{file.locked ? (
					<Badge tone="bad">Locked after too many wrong codes</Badge>
				) : file.opened_at ? (
					<Badge tone="good">Opened on {day(file.opened_at)}</Badge>
				) : (
					<Badge tone="warn">Not opened yet</Badge>
				)}
				<p className="text-quiet">
					Vowtro deletes it on {day(file.expires_at)}, {away(file.expires_at)}.
				</p>
				<Button
					look="plain"
					busy={busy}
					onClick={() =>
						run(async () => {
							onCode(await call<Handed>("POST", `/requests/${r.id}/copy/code`));
							await reload();
						})
					}
				>
					Make a new code
				</Button>
				<Problem text={error} />
			</div>
		</Card>
	);
}
