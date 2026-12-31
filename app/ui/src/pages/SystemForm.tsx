import { useState } from "react";
import { call, type Purpose, type System, type SystemKind, useLoad } from "../api.ts";
import {
	Button,
	Check,
	Choices,
	Dialog,
	Form,
	Input,
	Loaded,
	Radio,
	Select,
	TextArea,
} from "../ui.tsx";
import { IDENTITY } from "../words.ts";
import { ChosenKind, KindPicker } from "./map/KindPicker.tsx";
import { Address, KeyFields, Secret, SeriesFields, TopicFields } from "./StoreFields.tsx";

type Endpoint = { method: string; path: string; body?: string };
type Rule = { action?: string; clear_columns?: string[]; mask_columns?: string[] };
type Related = Rule & { table: string; column: string; via?: string; key?: string };
// One flat shape for every kind keeps the form simple. toConfig picks the parts each kind needs.
export type Config = Rule & {
	dsn?: string;
	keys?: string[];
	members?: { key: string; member: string }[];
	stop_key?: string;
	topic?: string;
	keyed?: { topic: string; key: string }[];
	series?: { name: string; label: string; value: string }[];
	table?: string;
	match_column?: string;
	key_column?: string;
	id_column?: string;
	stop_column?: string;
	stop_value?: string;
	start_value?: string;
	related?: Related[];
	base_url?: string;
	headers?: Record<string, string>;
	find?: Endpoint;
	items_path?: string;
	id_field?: string;
	stop?: Endpoint;
	stop_field?: string;
	start?: Endpoint;
	delete?: Endpoint;
	read?: Endpoint;
	url?: string;
	secret?: string;
};

const list = (s: string) =>
	s
		.split(",")
		.map((x) => x.trim())
		.filter(Boolean);
const START: Record<SystemKind["form"], Config> = {
	tables: { table: "", match_column: "email", key_column: "id", action: "delete" },
	http: {
		base_url: "",
		headers: { Authorization: "" },
		find: { method: "GET", path: "/contacts?email={{email}}" },
		items_path: "results",
		id_field: "id",
		delete: { method: "DELETE", path: "/contacts/{{id}}" },
	},
	keys: { keys: [""] },
	topics: { topic: "", secret: "" },
	series: { series: [{ name: "", label: "", value: "" }] },
	webhook: { url: "", secret: "" },
	manual: {},
};

export type SystemInput = { config?: Config };

type Props = {
	system: System | null;
	systems: System[];
	purposes: Purpose[];
	onClose: () => void;
	onDone: () => void;
};

export function SystemForm(props: Props) {
	const { system } = props;
	const kinds = useLoad<SystemKind[]>("/kinds");
	const stored = useLoad<Config>(
		system && system.form !== "manual" ? `/systems/${system.id}/config` : null
	);
	// A system that a person takes care of can be connected later. Any other keeps its kind.
	const fixed = !!system && system.form !== "manual";
	const [picked, setPicked] = useState(system?.kind ?? "");
	return (
		<Dialog title={system ? `Edit ${system.name}` : "Add a system"} onClose={props.onClose}>
			<Loaded from={kinds}>
				{(all) => {
					const kind = all.find((k) => k.id === picked);
					if (!kind) return <KindPicker kinds={all} onPick={(k) => setPicked(k.id)} />;
					const fields = (start: Config) => (
						<Fields
							key={kind.id}
							{...props}
							kind={kind}
							start={start}
							onKind={fixed ? undefined : () => setPicked("")}
						/>
					);
					return fixed ? <Loaded from={stored}>{fields}</Loaded> : fields(START[kind.form]);
				}}
			</Loaded>
		</Dialog>
	);
}

function Fields({
	system,
	systems,
	purposes,
	onDone,
	start,
	kind,
	onKind,
}: Props & { start: Config; kind: SystemKind; onKind?: () => void }) {
	const [s, setS] = useState({
		name: system?.name ?? "",
		kind: kind.id,
		description: system?.description ?? "",
		identity: system?.identity ?? "email",
		data_fields: system?.data_fields.join(", ") ?? "",
		retention: system?.retention ?? "",
		hold_reason: system?.hold_reason ?? "",
		allow_delete: system?.allow_delete ?? false,
		purposes: system?.purposes ?? [],
		links_to: system?.links_to ?? [],
		area: system?.area ?? "",
		backup_days: system?.backup_days?.toString() ?? "",
		look_inside: system?.look_inside ?? false,
	});
	const [config, setConfig] = useState(start);
	const set = (next: Partial<typeof s>) => setS({ ...s, ...next });
	const conf = (next: Partial<Config>) => setConfig({ ...config, ...next });
	const others = systems.filter((x) => x.id !== system?.id);
	return (
		<Form
			submit={system ? "Save" : "Add system"}
			onSubmit={async () => {
				const body = {
					...s,
					data_fields: list(s.data_fields),
					backup_days: s.backup_days ? Number(s.backup_days) : null,
					...(kind.form !== "manual" && { config }),
				};
				const saved = await call<System>(
					system ? "PUT" : "POST",
					system ? `/systems/${system.id}` : "/systems",
					body
				);
				if (kind.form !== "manual") await call("POST", `/systems/${saved.id}/test`);
				onDone();
			}}
		>
			<ChosenKind kind={kind} onChange={onKind} />
			<Input
				label="Name"
				placeholder="Shop database"
				required
				value={s.name}
				onChange={(name) => set({ name })}
			/>
			<Input
				label="Service or team"
				hint="Optional. Systems with the same one are drawn together on the map."
				placeholder="Shop"
				maxLength={60}
				list="areas"
				value={s.area}
				onChange={(area) => set({ area })}
			/>
			<datalist id="areas">
				{[...new Set(systems.map((x) => x.area))].filter(Boolean).map((a) => (
					<option key={a} value={a} />
				))}
			</datalist>
			<Select
				label="Finds people by"
				hint={
					s.identity === "external_id" && !systems.some((x) => x.gives_id)
						? "Requests usually come with an email address. Name the column with your own ID in the database that holds both, such as the one with your customers."
						: undefined
				}
				value={s.identity}
				onChange={(v) => set({ identity: v as System["identity"] })}
				options={IDENTITY}
			/>
			{kind.form === "tables" && <TableFields c={config} set={conf} kind={kind} />}
			{kind.form === "keys" && (
				<KeyFields c={config} set={conf} kind={kind} identity={s.identity} />
			)}
			{kind.form === "topics" && (
				<TopicFields c={config} set={conf} kind={kind} identity={s.identity} />
			)}
			{kind.form === "series" && (
				<SeriesFields c={config} set={conf} kind={kind} identity={s.identity} />
			)}
			{kind.form === "http" && <HttpFields c={config} set={conf} />}
			{kind.form === "webhook" && (
				<>
					<Input
						label="Address Vowtro calls"
						type="url"
						placeholder="https://api.example.com/privacy"
						required
						value={config.url ?? ""}
						onChange={(url) => conf({ url })}
					/>
					<Secret value={config.secret} onChange={(secret) => conf({ secret })} />
				</>
			)}
			{kind.form !== "manual" && (
				<fieldset>
					<legend className="mb-2 font-semibold">
						Who deletes here, once a person approved it?
					</legend>
					<div className="grid gap-3">
						<Radio
							name="deletes"
							label="Our team"
							hint={
								kind.form === "topics"
									? "Vowtro says what to delete, and someone confirms it."
									: "Vowtro says what to delete, and looks again before it counts. A good way to start: its login only needs to read."
							}
							checked={!s.allow_delete}
							onChange={() => set({ allow_delete: false })}
						/>
						<Radio
							name="deletes"
							label="Vowtro"
							hint={
								kind.form === "topics"
									? "Vowtro sends the message that asks for it."
									: "It deletes, and looks again. Its login needs the right to change these tables."
							}
							checked={s.allow_delete}
							onChange={() => set({ allow_delete: true })}
						/>
					</div>
				</fieldset>
			)}
			{purposes.length > 0 && (
				<Choices
					legend="Why does it hold personal data?"
					options={Object.fromEntries(purposes.map((p) => [p.key, p.name]))}
					value={s.purposes}
					onChange={(v) => set({ purposes: v })}
				/>
			)}
			{others.length > 0 && (
				<Choices
					legend="Which systems does it send data to?"
					options={Object.fromEntries(others.map((o) => [o.id, o.name]))}
					value={s.links_to}
					onChange={(v) => set({ links_to: v })}
				/>
			)}
			<Input
				label="Personal data it holds"
				hint={
					kind.form === "tables"
						? "Separate with commas. Write table.column, so Vowtro can check that a deletion covers it."
						: "Separate with commas."
				}
				placeholder={
					kind.form === "tables" ? "customers.email, orders.address" : "name, email, address"
				}
				value={s.data_fields}
				onChange={(data_fields) => set({ data_fields })}
			/>
			{kind.looks && (
				<Check
					label="Look at rows to find personal data"
					hint="Names of columns do not say everything. Once a day Vowtro reads up to 200 rows of each table and suggests columns that hold email addresses, phone numbers, Aadhaar numbers and the like. It keeps none of the values. Off, it only reads the names."
					checked={s.look_inside}
					onChange={(look_inside) => set({ look_inside })}
				/>
			)}
			<Input
				label="How long is it kept?"
				placeholder="While the account is open"
				value={s.retention}
				onChange={(retention) => set({ retention })}
			/>
			<Input
				label="Days until its own backups are gone"
				hint="Optional. Vowtro then says from which day no backup holds a deleted person, and up to 100 days it looks once more on that day."
				type="number"
				min={1}
				max={3650}
				placeholder="30"
				value={s.backup_days}
				onChange={(backup_days) => set({ backup_days })}
			/>
			<Input
				label="Must some of it be kept? Why?"
				hint="This puts the system on hold. Approvers have to give a reason to delete from it."
				placeholder="Invoices are kept for tax records"
				value={s.hold_reason}
				onChange={(hold_reason) => set({ hold_reason })}
			/>
			<Input label="Notes" value={s.description} onChange={(description) => set({ description })} />
		</Form>
	);
}

export type Part = { c: Config; set: (next: Partial<Config>) => void };
const ACTIONS = { delete: "Delete the row", clear: "Keep the row, empty or mask some columns" };

function ColumnsToChange({
	rule,
	set,
	hint = "Separate with commas.",
}: {
	rule: Rule;
	set: (next: Rule) => void;
	hint?: string;
}) {
	if (rule.action !== "clear") return null;
	return (
		<div className="grid gap-5 sm:col-span-2 sm:grid-cols-2">
			<Input
				label="Columns to empty"
				hint={hint}
				required={!rule.mask_columns?.length}
				defaultValue={rule.clear_columns?.join(", ")}
				onChange={(v) => set({ clear_columns: list(v) })}
			/>
			<Input
				label="Columns to mask"
				hint="Text only. The value becomes meaningless text, for columns that cannot be blank."
				defaultValue={rule.mask_columns?.join(", ")}
				onChange={(v) => set({ mask_columns: list(v) })}
			/>
		</div>
	);
}

function TableFields({ c, set, kind }: Part & { kind: SystemKind }) {
	const related = c.related ?? [];
	const change = (i: number, next: Partial<Related>) =>
		set({ related: related.map((r, n) => (n === i ? { ...r, ...next } : r)) });
	return (
		<>
			<Address c={c} set={set} kind={kind} reach="the tables below" />
			<div className="grid gap-5 sm:grid-cols-3">
				<Input
					label="Table"
					placeholder="customers"
					required
					value={c.table ?? ""}
					onChange={(table) => set({ table })}
				/>
				<Input
					label="Match column"
					required
					value={c.match_column ?? ""}
					onChange={(match_column) => set({ match_column })}
				/>
				<Input
					label="Key column"
					required
					value={c.key_column ?? ""}
					onChange={(key_column) => set({ key_column })}
				/>
			</div>
			<p className="-mt-2 text-sm text-quiet">
				Vowtro finds the person by the match column. The key column is what your other tables use to
				point at them. If one person has many rows here, as in a table of events, use the match
				column for both.
			</p>
			<Input
				label="Column with your own ID"
				hint="Optional. Your other databases may know this person only by an ID. Vowtro looks it up here, so they can be checked too."
				placeholder="id"
				value={c.id_column ?? ""}
				onChange={(id_column) => set({ id_column })}
			/>
			<Select
				label="When deleting"
				value={c.action}
				onChange={(action) => set({ action })}
				options={ACTIONS}
			/>
			<ColumnsToChange
				rule={c}
				set={set}
				hint="Separate with commas. The match column has to be in one of these."
			/>
			<div className="grid gap-5 sm:grid-cols-2">
				<Input
					label="Column that stops use"
					hint="Optional. Set when consent is withdrawn."
					placeholder="marketing_ok"
					value={c.stop_column ?? ""}
					onChange={(stop_column) => set({ stop_column })}
				/>
				<Input
					label="Value that stops use"
					hint="A fixed value. Vowtro later checks that it is still there."
					placeholder="false"
					value={c.stop_value ?? ""}
					onChange={(stop_value) => set({ stop_value })}
				/>
			</div>
			<Input
				label="Value that allows use"
				hint="Optional. Goes into the same column when someone agrees here. Without it, a yes has to be entered by hand."
				placeholder="true"
				value={c.start_value ?? ""}
				onChange={(start_value) => set({ start_value })}
			/>
			<fieldset className="grid gap-4 rounded-box border p-4">
				<legend className="px-1 font-semibold">Related tables</legend>
				{related.map((r, i) => (
					// biome-ignore lint/suspicious/noArrayIndexKey: rows have no other identity
					<div key={i} className="grid gap-3 border-b pb-4 sm:grid-cols-2">
						<Input
							label="Table"
							placeholder="orders"
							required
							value={r.table}
							onChange={(table) => change(i, { table })}
						/>
						<Input
							label="Column that leads to the person"
							placeholder={r.via ? "order_id" : "customer_id"}
							required
							value={r.column}
							onChange={(column) => change(i, { column })}
						/>
						<Select
							label="It points at"
							value={r.via ?? ""}
							onChange={(via) => change(i, { via, key: via ? (r.key ?? "id") : "" })}
							options={{
								"": "The person’s key",
								...Object.fromEntries(
									[
										c.table ?? "",
										...related.filter((_, n) => n !== i).map((x) => x.table),
										r.via ?? "",
									]
										.filter(Boolean)
										.map((t) => [t, `A row in ${t}`])
								),
							}}
						/>
						{r.via ? (
							<Input
								label={`Column in ${r.via}`}
								hint="Which of its columns the first one points at."
								placeholder="id"
								required
								value={r.key ?? ""}
								onChange={(key) => change(i, { key })}
							/>
						) : null}
						<Select
							label="When deleting"
							value={r.action}
							onChange={(action) => change(i, { action })}
							options={{ ...ACTIONS, keep: "Leave the rows as they are" }}
						/>
						<ColumnsToChange rule={r} set={(next) => change(i, next)} />
						<div>
							<Button
								look="plain"
								onClick={() => set({ related: related.filter((_, n) => n !== i) })}
							>
								Remove table
							</Button>
						</div>
					</div>
				))}
				<p className="text-sm text-quiet">
					A table can also hang from another one here, as the lines of an order do. Leave the rows
					of the table in between as they are if they hold nothing personal.
				</p>
				<div>
					<Button
						look="plain"
						onClick={() =>
							set({ related: [...related, { table: "", column: "", action: "delete" }] })
						}
					>
						Add a related table
					</Button>
				</div>
			</fieldset>
		</>
	);
}

function HttpFields({ c, set }: Part) {
	const [name = "Authorization", value = ""] = Object.entries(c.headers ?? {})[0] ?? [];
	return (
		<>
			<Input
				label="Base address"
				type="url"
				placeholder="https://api.example.com"
				required
				value={c.base_url ?? ""}
				onChange={(base_url) => set({ base_url })}
			/>
			<div className="grid gap-5 sm:grid-cols-2">
				<Input
					label="Sign-in header"
					value={name}
					onChange={(n) => set({ headers: { [n]: value } })}
				/>
				<Input
					label="Header value"
					hint="Stored encrypted."
					type="password"
					autoComplete="off"
					placeholder="Bearer …"
					value={value}
					onChange={(v) => set({ headers: { [name]: v } })}
				/>
			</div>
			<p className="text-sm text-quiet">
				Paths and bodies can use {"{{email}}"}, {"{{phone}}"}, {"{{external_id}}"} and, once a
				record is found, {"{{id}}"}.
			</p>
			<EndpointFields label="Find" required e={c.find} set={(find) => set({ find })} />
			<div className="grid gap-5 sm:grid-cols-2">
				<Input
					label="Where the matches are"
					hint="The list’s name in the answer. Empty if the answer is the list or a single record."
					value={c.items_path ?? ""}
					onChange={(items_path) => set({ items_path })}
				/>
				<Input
					label="ID field"
					value={c.id_field ?? ""}
					onChange={(id_field) => set({ id_field })}
				/>
			</div>
			<EndpointFields label="Stop use" e={c.stop} set={(stop) => set({ stop })} />
			<div className="grid gap-5 sm:grid-cols-2">
				<Input
					label="Field that shows use has stopped"
					hint="Optional. Lets Vowtro check that use has not started again. Without it, Vowtro stops use again each time."
					placeholder="subscribed"
					value={c.stop_field ?? ""}
					onChange={(stop_field) => set({ stop_field })}
				/>
				<Input
					label="Its value once stopped"
					placeholder="false"
					value={c.stop_value ?? ""}
					onChange={(stop_value) => set({ stop_value })}
				/>
			</div>
			<EndpointFields
				label="Allow use"
				hint="Called when someone agrees here. If it cannot, the evidence says so."
				e={c.start}
				set={(start) => set({ start })}
			/>
			<EndpointFields label="Delete" e={c.delete} set={(del) => set({ delete: del })} />
			<EndpointFields
				label="Read"
				hint="Returns one whole record, for people who ask to see their data. If not, they get what Find returns."
				e={c.read}
				set={(read) => set({ read })}
			/>
		</>
	);
}

const METHODS = Object.fromEntries(["GET", "POST", "PUT", "PATCH", "DELETE"].map((m) => [m, m]));

function EndpointFields({
	label,
	e,
	set,
	required,
	hint = "If not, Vowtro asks a person.",
}: {
	label: string;
	hint?: string;
	e?: Endpoint;
	set: (e?: Endpoint) => void;
	required?: boolean;
}) {
	return (
		<fieldset className="grid gap-4 rounded-box border p-4">
			<legend className="px-1 font-semibold">{label}</legend>
			{!required && (
				<Check
					label={`The API can do this`}
					hint={hint}
					checked={!!e}
					onChange={(on) => set(on ? { method: "POST", path: "/" } : undefined)}
				/>
			)}
			{e && (
				<>
					<div className="grid gap-4 sm:grid-cols-[9rem_1fr]">
						<Select
							label="Method"
							value={e.method}
							onChange={(method) => set({ ...e, method })}
							options={METHODS}
						/>
						<Input label="Path" required value={e.path} onChange={(path) => set({ ...e, path })} />
					</div>
					{e.method !== "GET" && (
						<TextArea
							label="JSON body"
							className="field font-mono text-sm"
							value={e.body ?? ""}
							onChange={(body) => set({ ...e, body })}
						/>
					)}
				</>
			)}
		</fieldset>
	);
}
