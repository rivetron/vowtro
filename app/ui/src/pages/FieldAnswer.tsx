import { useState } from "react";
import { call, type FieldRule, type Handling } from "../api.ts";
import { Dialog, Form, Input, Radio, RadioFault } from "../ui.tsx";

export type Asked = Pick<FieldRule, "field" | "table" | "handling"> & {
	system_id: string;
	system: string;
	reason?: string;
	link_column?: string;
};

const LABEL: Record<Handling, string> = {
	delete: "Delete the whole row",
	empty: "Empty it",
	mask: "Mask it",
	keep: "Keep it",
};

/** Asks what a deletion does to one field. */
export function FieldAnswer({
	asked,
	onClose,
	onDone,
}: {
	asked: Asked;
	onClose: () => void;
	onDone: () => Promise<unknown> | undefined;
}) {
	const { field, table } = asked;
	const rowGoes = table === "delete";
	const [handling, setHandling] = useState<Handling | "">(rowGoes ? "delete" : asked.handling);
	// A suggestion's reason says why the field looks personal, not why it is kept.
	const [reason, setReason] = useState(asked.handling === "keep" ? (asked.reason ?? "") : "");
	const [link, setLink] = useState(asked.link_column ?? "");
	const name = field.slice(0, field.lastIndexOf("."));
	const gone = `Rows in ${name} are deleted, so this field goes too.`;
	const hints: Record<Handling, string> = {
		delete: rowGoes
			? gone
			: table === "clear"
				? `Rows in ${name} are kept. Edit the system to change that.`
				: `The person’s rows in ${name} are deleted.`,
		empty: rowGoes ? gone : "The row stays, and this field becomes blank.",
		mask: rowGoes
			? gone
			: "The row stays, and the value becomes meaningless text. For text that cannot be blank.",
		keep: rowGoes ? gone : "Needs a reason. It is shown before each deletion.",
	};
	return (
		<Dialog title="What should a deletion do?" onClose={onClose}>
			<Form
				submit="Save rule"
				onSubmit={async () => {
					await call("POST", `/systems/${asked.system_id}/fields`, {
						field,
						handling,
						reason,
						link_column: link,
					});
					await onDone();
					onClose();
				}}
			>
				<p>
					When a person is deleted from {asked.system}, what happens to{" "}
					<span className="font-mono font-semibold break-words">{field}</span>?
				</p>
				<div className="grid gap-2" role="radiogroup" aria-label="What happens to the field">
					{(Object.keys(LABEL) as Handling[]).map((h) => (
						<Radio
							key={h}
							name="handling"
							label={LABEL[h]}
							hint={hints[h]}
							checked={handling === h}
							disabled={rowGoes ? h !== "delete" : table === "clear" && h === "delete"}
							onChange={() => setHandling(h)}
						/>
					))}
					<RadioFault name="handling" />
				</div>
				{handling === "keep" && (
					<Input
						label="Why is it kept?"
						placeholder="Couriers need it for returns"
						required
						value={reason}
						onChange={setReason}
					/>
				)}
				{table === "" && handling && handling !== "keep" && (
					<Input
						label={`Column in ${name} that leads to the person`}
						hint="No rule reaches this table yet, so Vowtro needs to know whose rows these are. It can lead there through another table, as order_id does."
						placeholder="customer_id"
						required
						value={link}
						onChange={setLink}
					/>
				)}
			</Form>
		</Dialog>
	);
}
