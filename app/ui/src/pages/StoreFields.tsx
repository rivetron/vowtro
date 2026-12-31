import type { ReactNode } from "react";
import type { System, SystemKind } from "../api.ts";
import { Button, Input } from "../ui.tsx";
import type { Config, Part } from "./SystemForm.tsx";

export function Address({ c, set, kind, reach }: Part & { kind: SystemKind; reach: string }) {
	return (
		<Input
			label="Connection address"
			hint={
				<>
					Like <span className="font-mono break-all">{kind.address}</span>. Create a user that can
					only reach {reach}. The address is stored encrypted. To keep the password in your own
					secret store, write <span className="font-mono">$(name)</span> in its place.
				</>
			}
			type="password"
			autoComplete="off"
			required
			value={c.dsn ?? ""}
			onChange={(dsn) => set({ dsn })}
		/>
	);
}

export function Secret({ value, onChange }: { value?: string; onChange: (v: string) => void }) {
	return (
		<Input
			label="Signing secret"
			hint="At least 16 characters. Your service uses it to check that a call or message is really from here."
			type="password"
			autoComplete="off"
			required
			value={value ?? ""}
			onChange={onChange}
		/>
	);
}

type Store = Part & { kind: SystemKind; identity: System["identity"] };
const STAND_IN = { email: "{email}", phone: "{phone}", external_id: "{id}" };

/** A list of small groups of fields that can grow. */
function Rows<T>({
	title,
	hint,
	rows,
	blank,
	add,
	least = 0,
	onChange,
	children,
}: {
	title: string;
	hint: ReactNode;
	rows: T[];
	blank: T;
	add: string;
	/** How many have to stay. */
	least?: number;
	onChange: (rows: T[]) => void;
	children: (row: T, set: (next: T) => void) => ReactNode;
}) {
	return (
		<fieldset className="grid gap-4 rounded-box border p-4">
			<legend className="px-1 font-semibold">{title}</legend>
			<p className="text-sm text-quiet">{hint}</p>
			{rows.map((row, i) => (
				// biome-ignore lint/suspicious/noArrayIndexKey: rows have no other identity
				<div key={i} className="grid gap-3 border-b pb-4">
					{children(row, (next) => onChange(rows.map((r, n) => (n === i ? next : r))))}
					{rows.length > least && (
						<div>
							<Button look="plain" onClick={() => onChange(rows.filter((_, n) => n !== i))}>
								Remove
							</Button>
						</div>
					)}
				</div>
			))}
			<div>
				<Button look="plain" onClick={() => onChange([...rows, blank])}>
					{add}
				</Button>
			</div>
		</fieldset>
	);
}

export function KeyFields({ c, set, kind, identity }: Store) {
	const who = STAND_IN[identity];
	const example = {
		zookeeper: `/users/${who}/*`,
		iotdb: `root.shop.${who}.**`,
		memcached: `session:${who}`,
	}[kind.id];
	return (
		<>
			<Address c={c} set={set} kind={kind} reach="the keys below" />
			<Rows
				title="Keys that belong to one person"
				hint={
					<>
						Write <span className="font-mono">{who}</span> where the person’s value goes
						{kind.id !== "memcached" &&
							kind.id !== "iotdb" &&
							", and * for a part that can be anything"}
						. A deletion removes these keys.
					</>
				}
				rows={c.keys ?? []}
				blank=""
				least={kind.lists ? 0 : 1}
				add="Add a key"
				onChange={(keys) => set({ keys })}
			>
				{(key, change) => (
					<Input
						label="Key"
						placeholder={example ?? `session:${who}:*`}
						required
						value={key}
						onChange={change}
					/>
				)}
			</Rows>
			{kind.lists && (
				<Rows
					title="Lists about many people"
					hint="Sets, sorted sets, lists and hashes in which one entry is the person. A deletion takes out that entry."
					rows={c.members ?? []}
					blank={{ key: "", member: who }}
					add="Add a list"
					onChange={(members) => set({ members })}
				>
					{(m, change) => (
						<div className="grid gap-3 sm:grid-cols-2">
							<Input
								label="Key of the list"
								placeholder="newsletter"
								required
								value={m.key}
								onChange={(key) => change({ ...m, key })}
							/>
							<Input
								label="Entry"
								placeholder={who}
								required
								value={m.member}
								onChange={(member) => change({ ...m, member })}
							/>
						</div>
					)}
				</Rows>
			)}
			<Input
				label="Key that stops use"
				hint="Optional. Holds whether this person’s data may be used."
				placeholder={`consent:${who}`}
				value={c.stop_key ?? ""}
				onChange={(stop_key) => set({ stop_key })}
			/>
			{c.stop_key && (
				<div className="grid gap-5 sm:grid-cols-2">
					{kind.lists && (
						<Input
							label="Field in it"
							hint="Only if the key is a hash."
							placeholder="marketing"
							value={c.stop_field ?? ""}
							onChange={(stop_field) => set({ stop_field })}
						/>
					)}
					<Input
						label="Value that stops use"
						placeholder="false"
						required
						value={c.stop_value ?? ""}
						onChange={(stop_value) => set({ stop_value })}
					/>
					<Input
						label="Value that allows use"
						hint="Optional. Without it, a yes has to be entered by hand."
						placeholder="true"
						value={c.start_value ?? ""}
						onChange={(start_value) => set({ start_value })}
					/>
				</div>
			)}
		</>
	);
}

export function TopicFields({ c, set, kind, identity }: Store) {
	const who = STAND_IN[identity];
	const messages = !kind.keyed || !c.keyed?.length || !!c.topic;
	return (
		<>
			<Address c={c} set={set} kind={kind} reach="the topics below" />
			<Input
				label="Queue or topic for Vowtro’s messages"
				hint={
					kind.keyed
						? "The services that hold personal data read it. Leave it empty if Vowtro only cleans the topics below."
						: "The services that hold personal data read it."
				}
				placeholder="privacy-requests"
				required={!c.keyed?.length}
				value={c.topic ?? ""}
				onChange={(topic) => set({ topic })}
			/>
			{messages && <Secret value={c.secret} onChange={(secret) => set({ secret })} />}
			{kind.keyed && (
				<Rows
					title="Compacted topics with one record for each person"
					hint="Vowtro removes the person’s record itself and checks that it is gone. Kafka clears the old one from the disk at its next compaction."
					rows={c.keyed ?? []}
					blank={{ topic: "", key: who }}
					add="Add a topic"
					onChange={(keyed) => set({ keyed })}
				>
					{(k, change) => (
						<div className="grid gap-3 sm:grid-cols-2">
							<Input
								label="Topic"
								placeholder="customers"
								required
								value={k.topic}
								onChange={(topic) => change({ ...k, topic })}
							/>
							<Input
								label="Key of the record"
								placeholder={who}
								required
								value={k.key}
								onChange={(key) => change({ ...k, key })}
							/>
						</div>
					)}
				</Rows>
			)}
		</>
	);
}

export function SeriesFields({ c, set, kind, identity }: Store) {
	const who = STAND_IN[identity];
	const blank: NonNullable<Config["series"]>[number] = { name: "", label: "", value: who };
	return (
		<>
			<Address c={c} set={set} kind={kind} reach="the series below" />
			<Rows
				title="Series about people"
				hint={
					<>
						The label says whose series it is. Write <span className="font-mono">{who}</span> where
						the person’s value goes.
					</>
				}
				rows={c.series ?? []}
				blank={blank}
				least={1}
				add="Add a series"
				onChange={(series) => set({ series })}
			>
				{(s, change) => (
					<div className="grid gap-3 sm:grid-cols-3">
						<Input
							label="Name"
							placeholder="page_views"
							required
							value={s.name}
							onChange={(name) => change({ ...s, name })}
						/>
						<Input
							label="Label"
							placeholder="customer"
							required
							value={s.label}
							onChange={(label) => change({ ...s, label })}
						/>
						<Input
							label="Value"
							placeholder={who}
							required
							value={s.value}
							onChange={(value) => change({ ...s, value })}
						/>
					</div>
				)}
			</Rows>
		</>
	);
}
