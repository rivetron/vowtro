import { useState } from "react";
import { call } from "../../api.ts";
import { Check, Dialog, Form, Input, Problem } from "../../ui.tsx";
import { count } from "../../words.ts";

type Result = {
	rows: number;
	added: number;
	already: number;
	refused: number;
	no_proof: number;
	notices: number;
	bad: number;
	problems: string[];
};

const EXAMPLE = `email,purpose,agreed_at,notice,how
ravi@example.com,marketing,2025-03-01,Notice 2025,Ticked the box at checkout`;

/** Takes over consents from before Vowtro. The first look saves nothing. */
export function ImportList({ onClose, onDone }: { onClose: () => void; onDone: () => void }) {
	const [csv, setCsv] = useState("");
	const [notice, setNotice] = useState(false);
	const [look, setLook] = useState<Result | null>(null);
	const [saved, setSaved] = useState(false);
	const send = (save: boolean) =>
		call<Result>("POST", "/consents/import", { csv, save, send_notice: notice });
	if (saved && look)
		return (
			<Dialog title="List imported" onClose={onClose}>
				<Numbers r={look} saved />
			</Dialog>
		);
	return (
		<Dialog title="Import a list" onClose={onClose}>
			<Form
				submit={look ? `Import ${count(look.added, "consent")}` : "Check the list"}
				onSubmit={async () => {
					setLook(await send(!!look));
					if (look) {
						setSaved(true);
						onDone();
					}
				}}
			>
				<p className="text-quiet">
					A CSV file from a spreadsheet, with up to 5,000 lines. It needs a purpose and an email,
					phone or external_id. Consent counts as proven only with the day, the notice and how they
					agreed.
				</p>
				<pre className="rounded-control border bg-card p-3 font-mono text-xs break-all whitespace-pre-wrap">
					{EXAMPLE}
				</pre>
				<Input
					label="Your list"
					type="file"
					accept=".csv,text/csv,text/plain"
					required
					onChange={async (_, field) => {
						setLook(null);
						setCsv((await field.files?.[0]?.text()) ?? "");
					}}
				/>
				<Check
					label="Send the privacy notice to people without proof"
					hint="India’s law asks for this when someone agreed before it applied. They do not have to do anything, and can say no."
					checked={notice}
					onChange={(on) => {
						setNotice(on);
						setLook(null);
					}}
				/>
				{look && <Numbers r={look} />}
			</Form>
		</Dialog>
	);
}

function Numbers({ r, saved }: { r: Result; saved?: boolean }) {
	const rows: [string, number][] = [
		[saved ? "Added" : "Will be added", r.added],
		["Of these, without proof", r.no_proof],
		["Emails with the notice", r.notices],
		["Already here", r.already],
		["Left out, because they said no here", r.refused],
		["Lines that cannot be used", r.bad],
	];
	return (
		<div role="status" className="grid gap-4">
			<dl className="divide-y rounded-box border bg-card px-4">
				{rows.map(([name, n]) => (
					<div key={name} className="flex justify-between gap-4 py-2.5">
						<dt>{name}</dt>
						<dd className="font-semibold tabular-nums">{n}</dd>
					</div>
				))}
			</dl>
			{r.problems.length > 0 && (
				<ul className="grid gap-1 text-sm text-quiet">
					{r.problems.map((p) => (
						<li key={p}>{p}</li>
					))}
				</ul>
			)}
			{!saved && r.added === 0 && <Problem text="Nothing in this list can be added." />}
		</div>
	);
}
