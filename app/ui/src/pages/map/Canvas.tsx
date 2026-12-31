import { type ReactNode, useCallback, useLayoutEffect, useMemo, useRef, useState } from "react";
import type { Purpose, Suggestion, System, SystemForm } from "../../api.ts";
import { count } from "../../words.ts";
import {
	type Box,
	type Group,
	lanes,
	links,
	MIDDLE,
	type Path,
	paths,
	purposeNode,
} from "./layout.ts";

/** More systems than this start folded into their groups. */
const CROWDED = 20;

type Props = {
	systems: System[];
	purposes: Purpose[];
	suggestions: Suggestion[];
	/** Vowtro is reading column names right now. */
	reading: boolean;
	/** A search shows only matches, so nothing stays folded. */
	searching: boolean;
	admin: boolean;
	onOpen: (s: System) => void;
	onPurpose: (p: Purpose) => void;
	onAdd: (s: Suggestion) => void;
};

export function Canvas(props: Props) {
	const { systems, purposes, suggestions, searching } = props;
	const [toggled, setToggled] = useState<string[]>([]);
	const [focus, setFocus] = useState("");
	const [first, second] = useMemo(() => lanes(systems), [systems]);
	const groups = useMemo(() => [...first, ...second], [first, second]);
	const crowded = systems.length > CROWDED;
	const folded = useMemo(
		() =>
			searching
				? []
				: groups
						.filter((g) => g.systems.length > 1 && toggled.includes(g.id) !== crowded)
						.map((g) => g.id),
		[groups, toggled, crowded, searching]
	);
	const all = useMemo(
		() => links(systems, purposes, groups, folded),
		[systems, purposes, groups, folded]
	);
	const { ref, node, lines } = useLines(all);

	const near = useMemo(() => {
		if (!focus) return null;
		const joined = all.filter((l) => l.from === focus || l.to === focus);
		return new Set([focus, ...joined.flatMap((l) => [l.from, l.to])]);
	}, [focus, all]);
	const at = (id: string) => ({
		ref: node(id),
		onMouseEnter: () => setFocus(id),
		onMouseLeave: () => setFocus(""),
		onFocus: () => setFocus(id),
		onBlur: () => setFocus(""),
	});
	const faded = (id: string) => (near && !near.has(id) ? "map-faded" : "");

	const lane = (list: Group[]) =>
		list.map((g) => (
			<GroupBox
				key={g.id}
				group={g}
				folded={folded.includes(g.id)}
				canFold={g.systems.length > 1 && !searching}
				onFold={() =>
					setToggled((t) => (t.includes(g.id) ? t.filter((x) => x !== g.id) : [...t, g.id]))
				}
				at={at}
				faded={faded}
				{...props}
			/>
		));
	const found = suggestions.filter((s) => s.kind === "database");
	return (
		<div ref={ref} className="@container relative isolate">
			<svg
				aria-hidden="true"
				className="pointer-events-none absolute inset-0 z-0 hidden size-full overflow-visible @3xl:block"
			>
				<defs>
					<marker
						id="map-arrow"
						viewBox="0 0 8 8"
						refX="6"
						refY="4"
						markerWidth="7"
						markerHeight="7"
						markerUnits="userSpaceOnUse"
						orient="auto"
					>
						<path d="M0 .5 7.5 4 0 7.5z" className="fill-ink" />
					</marker>
				</defs>
				{lines.map((l) => (
					<Line key={l.id} line={l} focus={focus} />
				))}
			</svg>
			<div
				className={`grid gap-6 @3xl:gap-x-[clamp(3rem,8cqw,6rem)] ${second.length ? "@3xl:grid-cols-[minmax(8.5rem,0.62fr)_1fr_1fr]" : "@3xl:grid-cols-[minmax(8.5rem,0.5fr)_1fr]"}`}
			>
				<Lane title="Why you hold it" className="grid grid-cols-2 @xl:grid-cols-3 @3xl:grid-cols-1">
					{purposes.map((p) => {
						const id = purposeNode(p.key);
						const Box = props.admin ? "button" : "div";
						const n = systems.filter((s) => s.purposes.includes(p.key)).length;
						return (
							<Box
								key={p.id}
								type={props.admin ? "button" : undefined}
								title={p.description || undefined}
								onClick={props.admin ? () => props.onPurpose(p) : undefined}
								className={`map-node relative z-10 grid w-full rounded-control px-3.5 py-2.5 text-left text-on-accent ${faded(id) ? "map-faded bg-accent/40" : "bg-accent"}`}
								{...at(id)}
							>
								<span className="font-display leading-tight font-bold break-words">{p.name}</span>
								<span className="text-sm">
									{searching
										? count(n, "match", "matches")
										: n
											? count(n, "system")
											: "Not used yet"}
								</span>
							</Box>
						);
					})}
				</Lane>
				<Lane title="Where it lives" inner={node(MIDDLE)}>
					{lane(first)}
					{found.length > 0 && <Found found={found} {...props} />}
				</Lane>
				{second.length > 0 && <Lane title="Where it goes next">{lane(second)}</Lane>}
			</div>
		</div>
	);
}

function Lane({
	title,
	className = "flex flex-col",
	inner,
	children,
}: {
	title: string;
	inner?: (el: HTMLElement | null) => void;
	className?: string;
	children: ReactNode;
}) {
	return (
		<section className="flex min-w-0 flex-col gap-4">
			<h2 className="label">{title}</h2>
			<div ref={inner} className={`my-auto gap-4 ${className}`}>
				{children}
			</div>
		</section>
	);
}

type At = (id: string) => {
	ref: (el: HTMLElement | null) => void;
	onMouseEnter: () => void;
	onMouseLeave: () => void;
	onFocus: () => void;
	onBlur: () => void;
};

function GroupBox({
	group,
	folded,
	canFold,
	onFold,
	at,
	faded,
	suggestions,
	purposes,
	reading,
	onOpen,
}: Props & {
	group: Group;
	folded: boolean;
	canFold: boolean;
	onFold: () => void;
	at: At;
	faded: (id: string) => string;
}) {
	const { id, name, systems } = group;
	const failing = systems.filter((s) => s.health === "failing").length;
	const asks = systems.reduce((n, s) => n + warnings(s, suggestions).length, 0);
	return (
		<div className="rounded-box border bg-paper p-2">
			<div className="flex min-h-8 items-center justify-between gap-2 px-1.5">
				<h3 className="min-w-0 truncate text-sm tracking-tight">{name}</h3>
				{canFold && (
					<button
						type="button"
						aria-expanded={!folded}
						onClick={onFold}
						className="flex min-h-8 shrink-0 items-center gap-1 rounded-control px-1.5 text-sm text-quiet hover:bg-soft"
					>
						<span>
							{!folded && <span className="sr-only">Fold </span>}
							{folded && "Show"}
							<span className="sr-only"> {name} </span>
							{!folded && systems.length}
						</span>
						<svg
							viewBox="0 0 12 12"
							className={`size-3 transition-transform ${folded ? "-rotate-90" : ""}`}
							aria-hidden="true"
						>
							<path
								d="m2.5 4.5 3.5 3.5 3.5-3.5"
								fill="none"
								stroke="currentColor"
								strokeWidth="1.8"
							/>
						</svg>
					</button>
				)}
			</div>
			{folded ? (
				<button
					type="button"
					onClick={onFold}
					className={`map-node relative z-10 mt-1 grid w-full gap-1 rounded-control border bg-card px-3 py-3 text-left ${faded(id)}`}
					{...at(id)}
				>
					<span className="font-semibold">{count(systems.length, "system")}</span>
					<span className="truncate text-sm">{systems.map((s) => s.name).join(", ")}</span>
					<span className="flex flex-wrap gap-x-3 text-sm text-quiet">
						{failing ? (
							<span className="font-semibold text-bad">{failing} not reachable</span>
						) : (
							"All reachable"
						)}
						{asks > 0 && <span className="font-semibold text-warn">{asks} to look at</span>}
					</span>
				</button>
			) : (
				<ul className="mt-1 grid gap-2">
					{systems.map((s) => (
						<li key={s.id}>
							<Node
								s={s}
								purposes={purposes}
								warnings={warnings(s, suggestions)}
								reading={reading && s.form === "tables"}
								onOpen={() => onOpen(s)}
								className={faded(s.id)}
								at={at(s.id)}
							/>
						</li>
					))}
				</ul>
			)}
		</div>
	);
}

/** What a person should look at in a system, in a few words each. */
function warnings(s: System, suggestions: Suggestion[]) {
	const fresh = suggestions.filter((x) => x.kind === "field" && x.system_id === s.id).length;
	const open = s.fields?.filter((f) => !f.handling).length ?? 0;
	return [
		fresh > 0 && count(fresh, "new field"),
		open > 0 && `${open} not covered`,
		!s.purposes.length && "No reason yet",
	].filter((w) => w !== false);
}

const HEALTH = {
	ok: ["Connected", "text-good"],
	failing: ["Not reachable", "text-bad"],
	unknown: ["Not tested", "text-quiet"],
	manual: ["By hand", "text-quiet"],
} as const;

function Node({
	s,
	purposes,
	warnings,
	reading,
	onOpen,
	className,
	at,
}: {
	s: System;
	purposes: Purpose[];
	warnings: string[];
	reading: boolean;
	onOpen: () => void;
	className: string;
	at: ReturnType<At>;
}) {
	const [health, tone] = HEALTH[s.kind === "manual" ? "manual" : s.health];
	const why = s.purposes.map((k) => purposes.find((p) => p.key === k)?.name ?? k);
	return (
		<button
			type="button"
			onClick={onOpen}
			className={`map-node relative z-10 grid w-full grid-cols-[auto_1fr] gap-x-3 rounded-control border bg-card p-3 text-left hover:border-link hover:shadow-[0_4px_16px_-6px_color-mix(in_oklab,var(--vt-ink)_35%,transparent)] ${s.health === "failing" ? "border-bad" : ""} ${reading ? "map-read" : ""} ${className}`}
			{...at}
		>
			<span className="grid size-9 place-items-center rounded-lg bg-tint text-link">
				<KindIcon form={s.form} className="size-5" />
			</span>
			<span className="min-w-0">
				<span className="block leading-snug font-semibold break-words">{s.name}</span>
				<span className="flex items-center gap-1.5 text-sm text-quiet">
					<span
						aria-hidden="true"
						className={`size-2 shrink-0 rounded-full ${tone} ${s.kind === "manual" ? "border border-current" : "bg-current"} ${s.working ? "map-pulse" : ""}`}
					/>
					<span className="truncate">
						{reading ? "Reading column names" : s.working ? "Working on a request" : health}
						{s.kind !== "manual" && !reading && !s.working && ` · ${s.product}`}
						{s.database && !reading && !s.working && (
							<>
								{" · "}
								<span className="font-mono text-[0.8125rem]">{s.database}</span>
							</>
						)}
					</span>
				</span>
			</span>
			<span
				className={`col-span-2 mt-2 flex flex-wrap gap-1.5 text-[0.8125rem] ${warnings.length || s.hold_reason || s.watching ? "" : "@3xl:hidden"}`}
			>
				{warnings.map((w) => (
					<Tag key={w} className="border-warn text-warn">
						{w}
					</Tag>
				))}
				{s.hold_reason && <Tag>On hold</Tag>}
				{s.watching > 0 && <Tag>Watching</Tag>}
				{why.length > 0 && <Tag className="@3xl:hidden">{why.join(", ")}</Tag>}
			</span>
		</button>
	);
}

const Tag = ({
	className = "text-quiet",
	children,
}: {
	className?: string;
	children: ReactNode;
}) => (
	<span className={`rounded-full border px-2 py-px font-semibold ${className}`}>{children}</span>
);

/** Databases that sit next to a connected one and are not on the map. */
function Found({ found, admin, onAdd }: Props & { found: Suggestion[] }) {
	return (
		<div className="map-node rounded-box border-2 border-dashed border-warn bg-paper p-2">
			<h3 className="flex min-h-8 items-center px-1.5 text-sm tracking-tight text-warn">
				Found, not on the map
			</h3>
			<ul className="mt-1 grid gap-2">
				{found.slice(0, 4).map((s) => (
					<li
						key={s.id}
						className="map-node relative z-10 grid grid-cols-[auto_1fr_auto] items-center gap-3 rounded-control bg-card p-3"
					>
						<span className="grid size-9 place-items-center rounded-lg border border-dashed border-warn text-warn">
							<KindIcon form="tables" className="size-5" />
						</span>
						<span className="min-w-0">
							<span className="block truncate font-mono font-semibold">{s.field}</span>
							<span className="block text-sm text-quiet">Next to {s.system}</span>
						</span>
						{admin && (
							<button
								type="button"
								aria-label={`Add ${s.field} to the map`}
								onClick={() => onAdd(s)}
								className="min-h-9 rounded-control border bg-card px-3 text-sm font-semibold hover:bg-soft"
							>
								Add
							</button>
						)}
					</li>
				))}
			</ul>
			{found.length > 4 && (
				<p className="px-1.5 pt-2 text-sm text-quiet">And {found.length - 4} more, listed below.</p>
			)}
		</div>
	);
}

function Line({ line, focus }: { line: Path; focus: string }) {
	const on = focus !== "" && (line.from === focus || line.to === focus);
	const shown = on ? 1 : line.quiet ? 0 : focus ? 0.12 : line.kind === "why" ? 0.5 : 0.75;
	return (
		<path
			d={line.d}
			fill="none"
			strokeWidth={on ? 2.25 : 1.5}
			strokeDasharray={line.kind === "flow" ? "6 6" : undefined}
			markerEnd={line.kind === "flow" ? "url(#map-arrow)" : undefined}
			style={{ opacity: shown }}
			className={`transition-opacity duration-200 ${line.kind === "flow" ? "stroke-ink" : "stroke-link"} ${on && line.kind === "flow" ? "map-flow" : ""}`}
		/>
	);
}

/** Measures the boxes and draws the lines between them again whenever one moves or changes size. */
function useLines(all: ReturnType<typeof links>) {
	const ref = useRef<HTMLDivElement>(null);
	const nodes = useRef(new Map<string, HTMLElement>());
	const refs = useRef(new Map<string, (el: HTMLElement | null) => void>());
	const [lines, setLines] = useState<Path[]>([]);
	const node = useCallback((id: string) => {
		// The same function each time, or React would detach and attach every box on every render.
		let set = refs.current.get(id);
		if (!set) {
			set = (el) => {
				if (el) nodes.current.set(id, el);
				else nodes.current.delete(id);
			};
			refs.current.set(id, set);
		}
		return set;
	}, []);
	useLayoutEffect(() => {
		const root = ref.current;
		if (!root) return;
		const draw = () => {
			const o = root.getBoundingClientRect();
			const boxes = new Map<string, Box>();
			for (const [id, el] of nodes.current) {
				// offsetWidth ignores the entrance movement, which getBoundingClientRect would include.
				let [x, y] = [0, 0];
				for (
					let e: HTMLElement | null = el;
					e && e !== root;
					e = e.offsetParent as HTMLElement | null
				) {
					x += e.offsetLeft;
					y += e.offsetTop;
				}
				boxes.set(id, { x, y, w: el.offsetWidth, h: el.offsetHeight });
			}
			setLines(o.width ? paths(all, boxes) : []);
		};
		draw();
		const watch = new ResizeObserver(draw);
		watch.observe(root);
		for (const el of nodes.current.values()) watch.observe(el);
		return () => watch.disconnect();
	}, [all]);
	return { ref, node, lines };
}

const ICON: Record<SystemForm, ReactNode> = {
	tables: (
		<>
			<ellipse cx="10" cy="5" rx="6" ry="2.5" />
			<path d="M4 5v10c0 1.4 2.7 2.5 6 2.5s6-1.1 6-2.5V5M4 10c0 1.4 2.7 2.5 6 2.5s6-1.1 6-2.5" />
		</>
	),
	keys: (
		<>
			<circle cx="6.500" cy="10" r="3.200" />
			<path d="M9.700 10H17v3M13.500 10v2.200" />
		</>
	),
	topics: (
		<>
			<rect x="2.500" y="7" width="4" height="6" rx="1" />
			<path d="M9.500 7v6M12.500 7v6M15 10h3m-1.500-1.800L18.200 10l-1.700 1.800" />
		</>
	),
	series: <path d="M3 3v14h14M5.500 13l3-4 2.500 2.500L16 6" />,
	http: (
		<path d="M7.5 3.5C5 3.5 6.500 9 3.500 10c3 1 1.500 6.500 4 6.500m5-13c2.500 0 1 5.500 4 6.500-3 1-1.500 6.500-4 6.500" />
	),
	webhook: <path d="M7 3v4M13 3v4M5 7h10v3a5 5 0 0 1-10 0zM10 15v3" />,
	manual: (
		<>
			<circle cx="10" cy="6.500" r="3" />
			<path d="M4 17c.5-3.500 2.800-5 6-5s5.500 1.500 6 5" />
		</>
	),
};

export const KindIcon = ({ form, className }: { form: SystemForm; className?: string }) => (
	<svg
		viewBox="0 0 20 20"
		className={className}
		fill="none"
		stroke="currentColor"
		strokeWidth="1.6"
		strokeLinecap="round"
		strokeLinejoin="round"
		aria-hidden="true"
	>
		{ICON[form]}
	</svg>
);
