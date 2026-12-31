import { useState } from "react";
import { call, change, message, type Purpose, type System } from "../../api.ts";
import { Button, Choices, Dialog, Form, Input, Problem, Select } from "../../ui.tsx";
import { count } from "../../words.ts";
import { TOOLS, type Tool } from "./tools.ts";

/** Puts several tools on the map in one go, because most companies use more than they can list from memory. */
export function AddTools({
	systems,
	purposes,
	onClose,
	onDone,
}: {
	systems: System[];
	purposes: Purpose[];
	onClose: () => void;
	onDone: () => Promise<void>;
}) {
	const [picked, setPicked] = useState<string[]>([]);
	const [keys, setKeys] = useState<Record<string, string>>({});
	const [own, setOwn] = useState("");
	const [query, setQuery] = useState("");
	const [from, setFrom] = useState("");
	const [why, setWhy] = useState<string[]>([]);
	const [error, setError] = useState("");
	const on = (name: string) => systems.some((s) => s.name.toLowerCase() === name.toLowerCase());
	const all = Object.entries(TOOLS).flatMap(([area, list]) => list.map((t) => ({ ...t, area })));
	const chosen = picked.map(
		(name): Tool & { area: string } =>
			all.find((t) => t.name === name) ?? { name, data: [], area: "Other tools" }
	);
	const shown = (t: Tool) => t.name.toLowerCase().includes(query.trim().toLowerCase());
	const toggle = (name: string) =>
		setPicked((p) => (p.includes(name) ? p.filter((x) => x !== name) : [...p, name]));

	const add = async () => {
		setError("");
		const ids: string[] = [];
		const failed: string[] = [];
		for (const t of chosen) {
			const key = keys[t.name]?.trim();
			try {
				const s = await call<System>("POST", "/systems", {
					name: t.name,
					kind: t.recipe && key ? "http" : "manual",
					identity: "email",
					area: t.area,
					data_fields: t.data,
					purposes: why,
					...(t.recipe && key && { config: t.recipe.config(key) }),
				});
				ids.push(s.id);
				setPicked((p) => p.filter((x) => x !== t.name));
				if (key) await call("POST", `/systems/${s.id}/test`);
			} catch (e) {
				failed.push(`${t.name}: ${message(e)}`);
			}
		}
		const sender = systems.find((s) => s.id === from);
		if (sender && ids.length) {
			await change(sender, { links_to: [...sender.links_to, ...ids] });
			if (sender.kind !== "manual") await call("POST", `/systems/${sender.id}/test`);
		}
		await onDone();
		if (failed.length) setError(failed.join(" "));
		else onClose();
	};

	return (
		<Dialog title="Add the tools you use" onClose={onClose}>
			<Form
				submit={picked.length ? `Add ${count(picked.length, "tool")}` : "Add tools"}
				onSubmit={async () => {
					if (!picked.length) throw new Error("Choose at least one tool.");
					await add();
				}}
			>
				<p>
					Tick everything that sees personal data. AI tools count too, because people paste customer
					details into them.
				</p>
				<Input label="Find a tool" type="search" value={query} onChange={setQuery} />
				<div className="grid gap-4">
					{Object.entries(TOOLS).map(([area, list]) => {
						const visible = list.filter(shown);
						if (!visible.length) return null;
						return (
							<fieldset key={area}>
								<legend className="mb-2 font-semibold">{area}</legend>
								<div className="flex flex-wrap gap-2">
									{visible.map((t) => (
										<ToolChip
											key={t.name}
											name={t.name}
											checked={picked.includes(t.name)}
											there={on(t.name)}
											onChange={() => toggle(t.name)}
										/>
									))}
								</div>
							</fieldset>
						);
					})}
					{picked.some((p) => !all.some((t) => t.name === p)) && (
						<fieldset>
							<legend className="mb-2 font-semibold">Added by you</legend>
							<div className="flex flex-wrap gap-2">
								{picked
									.filter((p) => !all.some((t) => t.name === p))
									.map((name) => (
										<ToolChip key={name} name={name} checked onChange={() => toggle(name)} />
									))}
							</div>
						</fieldset>
					)}
				</div>
				<div className="grid grid-cols-[1fr_auto] items-end gap-2">
					<Input
						label="Something else?"
						placeholder="Its name"
						maxLength={100}
						value={own}
						onChange={setOwn}
					/>
					<Button
						look="plain"
						disabled={!own.trim() || on(own.trim())}
						onClick={() => {
							if (!picked.includes(own.trim())) toggle(own.trim());
							setOwn("");
						}}
					>
						Add to the list
					</Button>
				</div>
				{chosen.some((t) => t.recipe) && (
					<fieldset className="grid gap-4 rounded-box border bg-card p-4">
						<legend className="px-1 font-semibold">Connect now, or later</legend>
						<p className="text-sm text-quiet">
							Vowtro can look people up and delete them in these. Leave a key empty to do it by hand
							for now. The settings follow each tool’s documentation and have not been tried on a
							live account, so test with an invented person first.
						</p>
						{chosen.map(
							(t) =>
								t.recipe && (
									<Input
										key={t.name}
										label={`${t.name} key`}
										hint={`${t.recipe.ask}. Stored encrypted. ${t.recipe.note ?? ""}`}
										type="password"
										autoComplete="off"
										value={keys[t.name] ?? ""}
										onChange={(v) => setKeys({ ...keys, [t.name]: v })}
									/>
								)
						)}
					</fieldset>
				)}
				{systems.length > 0 && (
					<Select
						label="Where do they get the data from?"
						hint="Draws an arrow on the map. You can add more later."
						value={from}
						onChange={setFrom}
						options={{
							"": "Not sure yet",
							...Object.fromEntries(systems.map((s) => [s.id, s.name])),
						}}
					/>
				)}
				{purposes.length > 0 && (
					<Choices
						legend="Why do you use them?"
						options={Object.fromEntries(purposes.map((p) => [p.key, p.name]))}
						value={why}
						onChange={setWhy}
					/>
				)}
				<Problem text={error} />
			</Form>
		</Dialog>
	);
}

function ToolChip({
	name,
	checked,
	there,
	onChange,
}: {
	name: string;
	checked: boolean;
	there?: boolean;
	onChange: () => void;
}) {
	return (
		<label
			className={`inline-flex min-h-10 items-center gap-2 rounded-full border bg-card px-3.5 font-semibold has-checked:border-link has-checked:bg-tint has-focus-visible:outline-2 has-focus-visible:outline-offset-2 has-focus-visible:outline-link ${there ? "text-quiet" : "cursor-pointer hover:bg-soft"}`}
		>
			<input
				type="checkbox"
				className="size-4"
				checked={checked || !!there}
				disabled={there}
				onChange={onChange}
			/>
			{name}
			{there && <span className="text-sm font-normal">on the map</span>}
		</label>
	);
}
