import { createContext, type ReactNode, useContext, useState } from "react";
import { Link, useLocation, useNavigationType } from "react-router";
import { Icon } from "./icons.tsx";
import { Button, cx, Empty, Segments } from "./ui.tsx";

export type Column<T> = {
	label: string;
	cell: (row: T) => ReactNode;
	/** Makes the column sortable. */
	sort?: (row: T) => string | number;
	/** Left out on small screens, so the first column has to say enough by itself. */
	wide?: boolean;
	className?: string;
};

const PAGE = 50;

type View = { query: string; filter: string; by: string; down: boolean; limit: number };

/**
 * How someone left each list, for when they come back to it. A search can hold a name, so this only lives in memory, and
 * is gone when they sign out.
 */
const KeptViews = createContext(new Map<string, View>());
export function KeepViews({ children }: { children: ReactNode }) {
	const [views] = useState(() => new Map<string, View>());
	return <KeptViews value={views}>{children}</KeptViews>;
}

/** Only going back brings a view back. A link to a list, such as "3 overdue", has to show what it says. */
function useView(name: string, first: View) {
	const views = useContext(KeptViews);
	const how = useNavigationType();
	const { state } = useLocation();
	const back = how === "POP" || state?.back === true;
	const [view, setView] = useState((back && views.get(name)) || first);
	const change = (to: Partial<View>) => {
		const next = { ...view, ...to };
		views.set(name, next);
		setView(next);
	};
	return [view, change] as const;
}

/** A list people can search, filter and sort. The first column names the row. */
export function Table<T extends { id: string }>({
	name,
	rows,
	columns,
	text,
	to,
	filters,
	filter: first = "All",
	menu,
	empty,
	start,
}: {
	name: string;
	rows: T[];
	columns: Column<T>[];
	/** What a search looks in. */
	text: (row: T) => string;
	/** Where a click on the row goes. */
	to?: (row: T) => string;
	filters?: Record<string, (row: T) => boolean>;
	/** The filter it starts with. Otherwise it shows everything. */
	filter?: string;
	menu?: (row: T) => ReactNode;
	empty: ReactNode;
	/** The column it is sorted by at first, and whether that runs backwards. */
	start?: [label: string, down: boolean];
}) {
	const [column = "", backwards = false] = start ?? [];
	const [{ query, filter, by, down, limit }, change] = useView(name, {
		query: "",
		filter: first,
		by: column,
		down: backwards,
		limit: PAGE,
	});
	if (!rows.length) return empty;
	const all: Record<string, (row: T) => boolean> = { All: () => true, ...filters };
	const words = query.toLowerCase().split(/\s+/).filter(Boolean);
	const matching = rows.filter((r) => words.every((w) => text(r).toLowerCase().includes(w)));
	const shown = matching.filter(all[filter] ?? (() => true));
	const key = columns.find((c) => c.label === by)?.sort;
	if (key)
		shown.sort((a, b) => {
			const [x, y] = [key(a), key(b)];
			return (x < y ? -1 : x > y ? 1 : 0) * (down ? -1 : 1);
		});
	return (
		<div className="grid gap-3">
			<div className="flex flex-wrap items-center justify-between gap-3">
				{filters && (
					<Segments
						label={`Show ${name}`}
						value={filter}
						onChange={(filter) => change({ filter })}
						options={Object.fromEntries(
							Object.entries(all).map(([k, test]) => [
								k,
								<span key={k}>
									{k} <span className="font-mono text-xs">{matching.filter(test).length}</span>
								</span>,
							])
						)}
					/>
				)}
				<label className="relative w-full sm:w-64">
					<span className="sr-only">Search {name}</span>
					<Icon
						name="search"
						className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-quiet"
					/>
					<input
						type="search"
						placeholder="Search"
						className="field rounded-button! pl-9!"
						value={query}
						onChange={(e) => change({ query: e.target.value })}
					/>
				</label>
			</div>
			{shown.length ? (
				<div className="overflow-hidden rounded-box border bg-card">
					<table className="w-full text-left">
						<caption className="sr-only">{name}</caption>
						{/* On a phone each row becomes a small block, so nothing is cut off at the side. */}
						<thead className="max-md:sr-only">
							<tr className="border-b">
								{columns.map((c) => (
									<th
										key={c.label}
										scope="col"
										aria-sort={
											c.sort && c.label === by ? (down ? "descending" : "ascending") : undefined
										}
										className={cx("h-10 px-4 first:pl-5", c.wide && "hidden md:table-cell")}
									>
										{c.sort ? (
											<button
												type="button"
												className="label -mx-1.5 inline-flex min-h-8 items-center gap-1 rounded-md px-1.5 hover:text-ink"
												onClick={() => change({ by: c.label, down: c.label === by && !down })}
											>
												{c.label}
												<Icon
													name={c.label === by ? "up" : "sort"}
													className={cx(
														"size-3.5 transition-transform",
														c.label !== by && "opacity-60",
														c.label === by && down && "rotate-180"
													)}
												/>
											</button>
										) : (
											<span className="label inline-flex min-h-8 items-center">{c.label}</span>
										)}
									</th>
								))}
								{menu && (
									<th className="w-14">
										<span className="sr-only">Actions</span>
									</th>
								)}
							</tr>
						</thead>
						<tbody className="divide-y">
							{shown.slice(0, limit).map((r) => (
								<tr
									key={r.id}
									className={cx(
										"relative transition max-md:flex max-md:flex-wrap max-md:items-center max-md:gap-x-3 max-md:gap-y-2 max-md:px-4 max-md:py-3",
										to && "hover:bg-soft"
									)}
								>
									{columns.map((c, i) => (
										<td
											key={c.label}
											className={cx(
												"align-middle max-md:order-2 max-md:first:order-none max-md:first:min-w-0 max-md:first:flex-1 md:px-4 md:py-3 md:first:pl-5",
												// Only the menu fits next to the first cell, so every row breaks at the same place.
												menu ? "max-md:first:basis-[calc(100%-6rem)]" : "max-md:first:basis-3/4",
												c.wide && "hidden md:table-cell",
												c.className
											)}
										>
											{i === 0 && to ? (
												// The link covers the whole row.
												<Link
													to={to(r)}
													className="block outline-none after:absolute after:inset-0 after:rounded-control focus-visible:after:outline-2 focus-visible:after:-outline-offset-2 focus-visible:after:outline-link"
												>
													{c.cell(r)}
												</Link>
											) : (
												c.cell(r)
											)}
										</td>
									))}
									{menu && (
										<td className="text-right max-md:order-1 max-md:-mr-2 md:py-1 md:pr-2">
											{menu(r)}
										</td>
									)}
								</tr>
							))}
						</tbody>
					</table>
				</div>
			) : (
				<Empty title="Nothing matches">
					<Button look="text" onClick={() => change({ query: "", filter: "All" })}>
						Show everything
					</Button>
				</Empty>
			)}
			{shown.length > limit && (
				<Button
					look="plain"
					className="justify-self-center"
					onClick={() => change({ limit: limit + PAGE })}
				>
					Show {Math.min(PAGE, shown.length - limit)} more
				</Button>
			)}
		</div>
	);
}
