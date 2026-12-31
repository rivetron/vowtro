import { useState } from "react";
import { call, useLoad } from "../api.ts";
import { useCan } from "../session.ts";
import { Table } from "../table.tsx";
import {
	Badge,
	Button,
	Check,
	Dialog,
	Empty,
	Form,
	Input,
	Loaded,
	Menu,
	Page,
	Problem,
	Select,
	useAction,
} from "../ui.tsx";

type Rule = { attribute: string; op: string; values: string[] };
type Flag = {
	id: string;
	key: string;
	description: string;
	enabled: boolean;
	rollout: number;
	rules: Rule[];
};
const BLANK: Flag = { id: "", key: "", description: "", enabled: false, rollout: 100, rules: [] };

const save = (f: Flag) =>
	call("PUT", "/flags", {
		key: f.key,
		description: f.description,
		enabled: f.enabled,
		rollout: f.rollout,
		rules: f.rules,
	});
const audience = (f: Flag) =>
	[
		`${f.rollout}% of users`,
		...f.rules.map(
			(r) => `${r.attribute} ${r.op === "is" ? "is" : "is not"} ${r.values.join(" or ")}`
		),
	]
		.join(", where ")
		.replace(/, where (?=.*, where )/g, " and ");

export function Flags() {
	const list = useLoad<Flag[]>("/flags");
	const can = useCan("approver");
	const [editing, setEditing] = useState<Flag | null>(null);
	const { busy, error, run } = useAction();
	return (
		<Page
			title="Feature flags"
			intro="Switch features on in your own product, for everyone or for some."
			action={can && <Button onClick={() => setEditing(BLANK)}>New flag</Button>}
		>
			<Problem text={error} />
			<Loaded from={list}>
				{(rows) => (
					<Table
						name="flags"
						rows={rows}
						text={(f) => `${f.key} ${f.description}`}
						filters={{ On: (f) => f.enabled, Off: (f) => !f.enabled }}
						empty={
							<Empty title="No flags yet">
								Your product asks the API which flags are on for a user. The user’s details are not
								stored.
							</Empty>
						}
						columns={[
							{
								label: "Flag",
								sort: (f) => f.key,
								cell: (f) => (
									<>
										<span className="block font-mono font-semibold">{f.key}</span>
										<span className="text-sm text-quiet">{f.description}</span>
									</>
								),
							},
							{
								label: "Who gets it",
								wide: true,
								className: "text-quiet",
								sort: (f) => f.rollout,
								cell: audience,
							},
							{
								label: "On",
								className: "w-24",
								sort: (f) => (f.enabled ? 0 : 1),
								cell: (f) =>
									can ? (
										<button
											type="button"
											disabled={busy}
											aria-label={`Turn ${f.enabled ? "off" : "on"} ${f.key}`}
											onClick={() =>
												run(async () => {
													await save({ ...f, enabled: !f.enabled });
													await list.reload();
												})
											}
											className={`flex h-7 w-12 items-center rounded-full border-2 p-0.5 transition ${f.enabled ? "justify-end border-link bg-link" : "border-quiet"}`}
										>
											<span
												className={`size-4.5 rounded-full ${f.enabled ? "bg-card" : "bg-quiet"}`}
											/>
										</button>
									) : (
										<Badge tone={f.enabled ? "good" : "quiet"}>{f.enabled ? "On" : "Off"}</Badge>
									),
							},
						]}
						start={["Flag", false]}
						menu={
							can
								? (f) => (
										<Menu
											label={`Actions for ${f.key}`}
											items={[
												{ label: "Edit", run: () => setEditing(f) },
												{
													label: "Remove",
													danger: true,
													ask: `Remove ${f.key}?`,
													run: async () => {
														await call("DELETE", `/flags/${f.id}`);
														await list.reload();
													},
												},
											]}
										/>
									)
								: undefined
						}
					/>
				)}
			</Loaded>
			{editing && (
				<Edit
					start={editing}
					onClose={() => setEditing(null)}
					onDone={() => {
						setEditing(null);
						list.reload();
					}}
				/>
			)}
		</Page>
	);
}

function Edit({
	start,
	onClose,
	onDone,
}: {
	start: Flag;
	onClose: () => void;
	onDone: () => void;
}) {
	const [f, setF] = useState(start);
	const set = (next: Partial<Flag>) => setF({ ...f, ...next });
	const rule = (i: number, next: Partial<Rule>) =>
		set({ rules: f.rules.map((r, n) => (n === i ? { ...r, ...next } : r)) });
	return (
		<Dialog title={start.id ? `Edit ${start.key}` : "New flag"} onClose={onClose}>
			<Form
				submit="Save"
				onSubmit={async () => {
					await save(f);
					onDone();
				}}
			>
				<Input
					label="Key"
					hint="Your code uses this name."
					placeholder="new-checkout"
					pattern="[a-z0-9][a-z0-9_\-]*"
					disabled={!!start.id}
					required
					value={f.key}
					onChange={(key) => set({ key })}
				/>
				<Input
					label="What does it do?"
					value={f.description}
					onChange={(description) => set({ description })}
				/>
				<Check label="On" checked={f.enabled} onChange={(enabled) => set({ enabled })} />
				<Input
					label="Share of users, in percent"
					hint="The same user always gets the same answer."
					type="number"
					min={0}
					max={100}
					required
					value={f.rollout}
					onChange={(v) => set({ rollout: Number(v) })}
				/>
				<fieldset className="grid gap-4 rounded-box border p-4">
					<legend className="px-1 font-semibold">Only for users where</legend>
					{f.rules.map((r, i) => (
						// biome-ignore lint/suspicious/noArrayIndexKey: rules have no other identity
						<div key={i} className="grid items-end gap-3 sm:grid-cols-[1fr_7rem_1fr_auto]">
							<Input
								label="Attribute"
								placeholder="country"
								required
								value={r.attribute}
								onChange={(attribute) => rule(i, { attribute })}
							/>
							<Select
								label="Match"
								value={r.op}
								onChange={(op) => rule(i, { op })}
								options={{ is: "is", is_not: "is not" }}
							/>
							<Input
								label="Values"
								placeholder="IN, LK"
								required
								defaultValue={r.values.join(", ")}
								onChange={(v) =>
									rule(i, {
										values: v
											.split(",")
											.map((x) => x.trim())
											.filter(Boolean),
									})
								}
							/>
							<Button
								look="plain"
								onClick={() => set({ rules: f.rules.filter((_, n) => n !== i) })}
							>
								Remove
							</Button>
						</div>
					))}
					<div>
						<Button
							look="plain"
							onClick={() => set({ rules: [...f.rules, { attribute: "", op: "is", values: [] }] })}
						>
							Add a rule
						</Button>
					</div>
				</fieldset>
			</Form>
		</Dialog>
	);
}
