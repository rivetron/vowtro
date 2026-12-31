import { useEffect, useState } from "react";
import { call, message, type Purpose, type System } from "../../api.ts";
import { Badge, Button, Choices, Dialog, Form, Input, Problem, Radio } from "../../ui.tsx";
import { count, IDENTITY } from "../../words.ts";

type Server = { address: string } | { system_id: string };
type Found = {
	name: string;
	system: string;
	error: string;
	table: string;
	match_column: string;
	identity: System["identity"];
	fields: string[];
};
type Row = { name: string; area: string; state: "" | "adding" | "added"; error: string };

const title = (s: string) => {
	const words = s.replace(/[_-]+/g, " ").trim();
	return words.charAt(0).toUpperCase() + words.slice(1);
};

/** Adds many databases at once. A company with small services often has one for each. */
export function AddDatabases({
	systems,
	purposes,
	start,
	onClose,
	onDone,
}: {
	systems: System[];
	purposes: Purpose[];
	/** A database Vowtro found, with a system on the same server. */
	start?: { system_id: string; database: string };
	onClose: () => void;
	onDone: () => Promise<void>;
}) {
	const known = [...new Map(systems.filter((s) => s.server).map((s) => [s.server, s])).values()];
	const server = systems.find((s) => s.id === start?.system_id)?.server;
	const [via, setVia] = useState((known.find((s) => s.server === server) ?? known[0])?.id ?? "");
	const [reading, setReading] = useState(!!start);
	const [address, setAddress] = useState("");
	const [found, setFound] = useState<Found[] | null>(null);
	const [rows, setRows] = useState<Record<string, Row>>({});
	const [why, setWhy] = useState<string[]>([]);
	const [error, setError] = useState("");
	const [reached, setReached] = useState<Server>({ address: "" });

	const look = async () => {
		const from = via ? { system_id: via } : { address };
		const list = await call<Found[]>("POST", "/databases/look", from);
		setReached(from);
		setFound(list);
		const picked = list.filter(
			(d) => !d.system && !d.error && (!start || d.name === start.database)
		);
		setRows(Object.fromEntries(picked.map((d) => [d.name, blank(d.name)])));
	};
	const blank = (name: string): Row => ({
		name: title(name),
		area: title(name),
		state: "",
		error: "",
	});
	const set = (name: string, next: Partial<Row>) =>
		setRows((r) => ({ ...r, [name]: { ...(r[name] ?? blank(name)), ...next } }));

	const add = async () => {
		let failed = 0;
		for (const [database, row] of Object.entries(rows)) {
			if (row.state === "added") continue;
			set(database, { state: "adding", error: "" });
			try {
				await call("POST", "/databases", {
					...reached,
					database,
					name: row.name,
					area: row.area,
					purposes: why,
				});
				set(database, { state: "added" });
			} catch (e) {
				failed++;
				set(database, { state: "", error: message(e) });
			}
		}
		await onDone();
		if (!failed) onClose();
	};

	// Someone who chose a database that Vowtro found has already chosen its server.
	useEffect(() => {
		if (start)
			look()
				.catch((e) => setError(message(e)))
				.finally(() => setReading(false));
	}, []);

	const left = Object.values(rows).filter((r) => r.state !== "added").length;
	return (
		<Dialog title="Add databases" onClose={onClose}>
			{reading ? (
				<p role="status">Reading table and column names…</p>
			) : !found ? (
				<Form submit="Look for databases" onSubmit={look}>
					<p>
						Vowtro lists the databases on a server and reads their table and column names, never the
						data in them. You choose which ones go on the map.
					</p>
					<Problem text={error} />
					{known.length > 0 && (
						<div className="grid gap-2" role="radiogroup" aria-label="Which server?">
							{known.map((s) => (
								<Radio
									key={s.id}
									name="server"
									label={s.server}
									hint={`Signs in the way ${s.name} does`}
									checked={via === s.id}
									onChange={() => setVia(s.id)}
								/>
							))}
							<Radio
								name="server"
								label="Another server"
								hint="With an address and a user of its own"
								checked={via === ""}
								onChange={() => setVia("")}
							/>
						</div>
					)}
					{via === "" && (
						<Input
							label="Server address"
							hint="Start it with the kind of database, such as postgres://, mysql://, sqlserver:// or mongodb://. The user needs to connect to each database. The address is stored encrypted."
							type="password"
							autoComplete="off"
							placeholder="mysql://user:password@host:3306/"
							required
							value={address}
							onChange={setAddress}
						/>
					)}
				</Form>
			) : (
				<Form
					submit={left ? `Add ${count(left, "database")}` : "Done"}
					onSubmit={left ? add : async () => onClose()}
					extra={
						<Button look="text" onClick={() => setFound(null)}>
							Choose another server
						</Button>
					}
				>
					<p>
						Vowtro suggests what a deletion does in each one. Deletion stays off until you have
						checked that and allowed it.
					</p>
					<ul className="grid gap-3">
						{found.map((d) => (
							<Database
								key={d.name}
								d={d}
								row={rows[d.name]}
								onPick={(on) =>
									setRows((r) => {
										const { [d.name]: _, ...rest } = r;
										return on ? { ...rest, [d.name]: blank(d.name) } : rest;
									})
								}
								onChange={(next) => set(d.name, next)}
							/>
						))}
					</ul>
					{!found.length && (
						<p className="text-quiet">
							This server has no database with a table that looks like it holds people.
						</p>
					)}
					{purposes.length > 0 && left > 0 && (
						<Choices
							legend="Why do they hold personal data?"
							options={Object.fromEntries(purposes.map((p) => [p.key, p.name]))}
							value={why}
							onChange={setWhy}
						/>
					)}
				</Form>
			)}
		</Dialog>
	);
}

function Database({
	d,
	row,
	onPick,
	onChange,
}: {
	d: Found;
	row?: Row;
	onPick: (on: boolean) => void;
	onChange: (next: Partial<Row>) => void;
}) {
	const free = !d.system && !d.error;
	return (
		<li className={`rounded-control border bg-card p-3.5 ${row ? "border-link" : ""}`}>
			<label className="flex items-start gap-3">
				<input
					type="checkbox"
					className="mt-0.5 size-5 shrink-0"
					checked={!!row}
					disabled={!free || row?.state === "added"}
					onChange={(e) => onPick(e.target.checked)}
				/>
				<span className="min-w-0 flex-1">
					<span className="flex flex-wrap items-center justify-between gap-2">
						<span className="font-mono font-semibold break-all">{d.name}</span>
						{(d.system || row?.state === "added") && <Badge tone="good">On the map</Badge>}
						{row?.state === "adding" && <Badge tone="accent">Adding</Badge>}
					</span>
					<span className="block text-sm text-quiet">
						{d.system ? (
							`As ${d.system}`
						) : d.error ? (
							d.error.charAt(0).toUpperCase() + d.error.slice(1)
						) : (
							<>
								Finds people in <span className="font-mono">{d.table}</span> by{" "}
								{IDENTITY[d.identity].toLowerCase()} (
								<span className="font-mono">{d.match_column}</span>).{" "}
								{count(d.fields.length, "personal field")}
								{d.fields.length > 0 && ": "}
								<span className="font-mono break-words">{d.fields.slice(0, 4).join(", ")}</span>
								{d.fields.length > 4 && ` and ${d.fields.length - 4} more`}
							</>
						)}
					</span>
				</span>
			</label>
			{row && row.state !== "added" && (
				<div className="mt-3 grid gap-3 pl-8 sm:grid-cols-2">
					<Input
						label="Name on the map"
						required
						maxLength={100}
						value={row.name}
						onChange={(name) => onChange({ name })}
					/>
					<Input
						label="Service or team"
						maxLength={60}
						value={row.area}
						onChange={(area) => onChange({ area })}
					/>
				</div>
			)}
			{row?.error && (
				<div className="mt-3">
					<Problem text={row.error} />
				</div>
			)}
		</li>
	);
}
