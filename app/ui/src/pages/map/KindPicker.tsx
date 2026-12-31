import { useState } from "react";
import type { SystemKind } from "../../api.ts";
import { Badge, Button } from "../../ui.tsx";
import { KindIcon } from "./Canvas.tsx";

const plain = (s: string) => s.toLowerCase().replace(/[^a-z0-9]+/g, " ");

/** Every product Vowtro can work with. People look for a name, so the search also knows other names for it. */
export function KindPicker({
	kinds,
	onPick,
}: {
	kinds: SystemKind[];
	onPick: (k: SystemKind) => void;
}) {
	const [query, setQuery] = useState("");
	const words = plain(query).split(" ").filter(Boolean);
	const found = kinds.filter((k) => {
		const text = plain(`${k.id} ${k.name} ${k.words}`);
		return words.every((w) => text.includes(w));
	});
	// Whatever the product is called, one of these can still take care of it.
	const shown = found.length
		? found
		: kinds.filter((k) => k.form === "http" || k.form === "webhook" || k.form === "manual");
	const groups = [...new Set(shown.map((k) => k.group))];
	return (
		<div className="grid gap-5">
			<div className="grid gap-1.5">
				<label htmlFor="kind-search" className="font-semibold">
					What is it?
				</label>
				<input
					id="kind-search"
					type="search"
					className="field"
					placeholder="Postgres, Redis, Kafka, a web API…"
					value={query}
					onChange={(e) => setQuery(e.target.value)}
				/>
				<p className="text-sm text-quiet" role="status">
					{found.length
						? `${found.length} of ${kinds.length} kinds of system`
						: `Nothing is called “${query.trim()}”. One of these still works:`}
				</p>
			</div>
			{groups.map((g) => (
				<section key={g} aria-label={g}>
					<h3 className="text-lg">{g}</h3>
					<ul className="mt-2 grid gap-2 sm:grid-cols-2">
						{shown
							.filter((k) => k.group === g)
							.map((k) => (
								<li key={k.id}>
									<button
										type="button"
										onClick={() => onPick(k)}
										className="flex min-h-11 w-full items-center gap-2.5 rounded-control border bg-card px-3 py-2 text-left font-semibold transition hover:border-link hover:bg-tint"
									>
										<KindIcon form={k.form} className="size-5 shrink-0 text-link" />
										<span className="min-w-0 break-words">{k.name}</span>
									</button>
								</li>
							))}
					</ul>
				</section>
			))}
		</div>
	);
}

const HOW: Record<SystemKind["form"], string> = {
	tables: "Vowtro signs in with a user you create for it, and changes the rows itself.",
	keys: "Vowtro signs in with a user you create for it, and removes the person’s keys itself.",
	topics: "",
	series: "Vowtro signs in with a user you create for it, and removes the person’s series itself.",
	http: "For tools with a web API, without writing code.",
	webhook: "For your own services: Vowtro calls an address you build.",
	manual: "A person does the work and confirms it here.",
};

export function ChosenKind({ kind, onChange }: { kind: SystemKind; onChange?: () => void }) {
	return (
		<div className="flex items-start gap-3 rounded-control border bg-soft p-3.5">
			<span className="grid size-9 shrink-0 place-items-center rounded-lg bg-tint text-link">
				<KindIcon form={kind.form} className="size-5" />
			</span>
			<div className="grid min-w-0 flex-1 gap-1">
				<p className="flex flex-wrap items-center gap-2 font-semibold">
					{kind.name}
					{kind.untried && <Badge tone="warn">Not tried yet</Badge>}
				</p>
				<p className="text-sm text-quiet">
					{[HOW[kind.form], kind.note].filter(Boolean).join(" ")}
				</p>
				{kind.untried && (
					<p className="text-sm text-quiet">
						Vowtro was built for it from its documentation, and has not run against a real one. Try
						it on a copy first.
					</p>
				)}
			</div>
			{onChange && (
				<Button look="text" onClick={onChange}>
					Change
				</Button>
			)}
		</div>
	);
}
