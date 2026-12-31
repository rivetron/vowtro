"use client";

import { type ReactNode, useEffect, useLayoutEffect, useRef, useState } from "react";
import { Spinner } from "@/components/icons/Spinner";
import { LiveSwap } from "@/components/Swap";
import { WorkButton } from "@/components/WorkButton";
import { cx } from "@/utils/tailwind";

type System = { id: string; name: string; kind: string; why: string[]; from?: string };

const PURPOSES = ["Orders", "Marketing", "Support"];
const LIVES: System[] = [
	{ id: "shop", name: "Shop database", kind: "Postgres", why: PURPOSES },
	{ id: "payments", name: "Payments", kind: "Postgres", why: ["Orders"] },
];
const REVIEWS: System = { id: "reviews", name: "Reviews", kind: "Postgres", why: ["Marketing"] };
const NEXT: System[] = [
	{ id: "email", name: "Email tool", kind: "Web API", why: [], from: "shop" },
	{ id: "bot", name: "AI support bot", kind: "By hand", why: [], from: "shop" },
	{ id: "books", name: "Invoices", kind: "On hold for tax", why: [], from: "payments" },
];

// Each step says what happened and what a person can do about it. Without a button it moves on by itself.
const STEPS: { status: string; button?: string }[] = [
	{ status: "Watching 2 databases", button: "Ship a new service" },
	{ status: "Reading table and column names" },
	{ status: "Found a database that is not on the map", button: "Yes, add it" },
	{ status: "Watching 3 databases", button: "Add a column to the shop" },
	{ status: "Reading table and column names" },
	{ status: "Found a field that looks like a phone number", button: "Mask it when deleting" },
	{ status: "The map is up to date again", button: "Start again" },
];

const label = (s: (typeof STEPS)[number]) => s.button ?? "Looking";

type Line = { id: string; d: string; from: string; to: string; flow: boolean };

/** A working miniature of the product's data map. */
export function MapDemo() {
	const [step, setStep] = useState(0);
	const [near, setNear] = useState("");
	const now = STEPS[step] as (typeof STEPS)[number];
	const reading = !now.button;
	const lives = step >= 3 ? [...LIVES, REVIEWS] : LIVES;
	const { ref, lines } = useLines([...lives, ...NEXT], step);

	useEffect(() => {
		if (!reading) return;
		const timer = setTimeout(() => setStep((s) => s + 1), 1500);
		return () => clearTimeout(timer);
	}, [reading]);

	const joined = new Set([
		near,
		...lines.filter((l) => l.from === near || l.to === near).flatMap((l) => [l.from, l.to]),
	]);
	const box = (id: string) => ({
		"data-node": id,
		onPointerEnter: () => setNear(id),
		onPointerLeave: () => setNear(""),
		className: cx(
			"map-box relative z-10 rounded-inner border border-border bg-background px-3.5 py-2.5 text-sm",
			near && !joined.has(id) && "map-dim"
		),
	});
	const tag = (s: System) => {
		if (s.id === "shop" && step === 5) return <Tag loud>gift_phone is new</Tag>;
		if (s.id === "shop" && step === 6) return <Tag>gift_phone masked</Tag>;
		if (s.id === "reviews" && step === 3) return <Tag>Deletion off until you allow it</Tag>;
	};

	return (
		<div className="fig shadow-[0_30px_60px_-40px_hsl(262_60%_20%/0.5)]">
			<div className="flex flex-wrap items-center justify-between gap-x-4 gap-y-3 border-b border-border bg-background p-4 sm:px-5">
				<div className="flex min-w-0 items-center gap-2.5 text-sm font-medium">
					{reading ? (
						<Spinner className="size-2.5 flex-none text-accent" />
					) : (
						<span className="size-2.5 flex-none rounded-full bg-accent" />
					)}
					<LiveSwap all={STEPS.map((s) => s.status)} shown={now.status} />
				</div>
				<WorkButton
					labels={STEPS.map(label)}
					label={label(now)}
					working={reading}
					onClick={() => setStep((step + 1) % STEPS.length)}
				/>
			</div>
			<div ref={ref} className="relative isolate p-4 sm:p-6">
				<svg
					aria-hidden="true"
					className="pointer-events-none absolute inset-0 hidden size-full md:block"
				>
					{lines.map((l) => {
						const on = near && (l.from === near || l.to === near);
						return (
							<path
								key={l.id}
								d={l.d}
								fill="none"
								strokeWidth={on ? 2.25 : 1.5}
								strokeDasharray={l.flow ? "6 6" : undefined}
								style={{ opacity: on ? 1 : near ? 0.15 : 0.6 }}
								className={cx(
									"transition-opacity duration-200",
									l.flow ? "stroke-foreground" : "stroke-accent",
									l.flow && on && "map-run"
								)}
							/>
						);
					})}
				</svg>
				<div className="grid gap-6 md:min-h-[18.5rem] md:grid-cols-[minmax(0,.6fr)_minmax(0,1fr)_minmax(0,1fr)] md:gap-x-[clamp(3rem,7vw,6rem)]">
					<Lane title="Why you hold it">
						{PURPOSES.map((p) => (
							<li
								key={p}
								{...box(p)}
								className={cx(
									box(p).className,
									"border-accent bg-accent font-display font-bold text-[hsl(var(--on-accent))]"
								)}
							>
								{p}
							</li>
						))}
					</Lane>
					<Lane title="Where it lives">
						{lives.map((s) => (
							<li key={s.id} {...box(s.id)}>
								<Name s={s} reading={reading} />
								{tag(s)}
							</li>
						))}
						{step === 2 && (
							<li className="map-box relative z-10 rounded-inner border-2 border-dashed border-accent bg-background px-3.5 py-2.5 text-sm">
								<span className="block font-mono font-semibold">reviews</span>
								<span className="text-muted-foreground">Next to Shop database</span>
							</li>
						)}
					</Lane>
					<Lane title="Where it goes next">
						{NEXT.map((s) => (
							<li key={s.id} {...box(s.id)}>
								<Name s={s} />
							</li>
						))}
					</Lane>
				</div>
			</div>
		</div>
	);
}

function Lane({ title, children }: { title: string; children: ReactNode }) {
	return (
		<section className="flex min-w-0 flex-col gap-3">
			<h3 className="label">{title}</h3>
			<ul className="my-auto grid gap-3">{children}</ul>
		</section>
	);
}

const Name = ({ s, reading }: { s: System; reading?: boolean }) => (
	<>
		<span className="block font-semibold">{s.name}</span>
		<span className="text-muted-foreground">
			{reading && s.kind === "Postgres" ? "Reading names, not data" : s.kind}
		</span>
	</>
);

const Tag = ({ loud, children }: { loud?: boolean; children: ReactNode }) => (
	<span
		className={cx(
			"mt-2 block w-fit rounded-full border border-border px-2.5 py-0.5 text-xs font-medium",
			loud && "border-accent text-accent"
		)}
	>
		{children}
	</span>
);

/** Draws a line for each reason and each place data goes, from where the boxes really are. */
function useLines(systems: System[], step: number) {
	const ref = useRef<HTMLDivElement>(null);
	const [lines, setLines] = useState<Line[]>([]);
	const links = systems.flatMap((s) => [
		...s.why.map((w) => ({ from: w, to: s.id, flow: false })),
		...(s.from ? [{ from: s.from, to: s.id, flow: true }] : []),
	]);
	const key = links.map((l) => `${l.from}>${l.to}`).join();
	// key stands for links, and a step can move the boxes.
	useLayoutEffect(() => {
		const root = ref.current;
		if (!root) return;
		const draw = () => {
			const o = root.getBoundingClientRect();
			const at = (id: string) => {
				const el = root.querySelector<HTMLElement>(`[data-node="${id}"]`);
				const r = el?.getBoundingClientRect();
				return (
					r && { left: r.left - o.left, right: r.right - o.left, y: r.top - o.top + r.height / 2 }
				);
			};
			setLines(
				links.flatMap((l) => {
					const [a, b] = [at(l.from), at(l.to)];
					if (!a || !b) return [];
					const bend = (b.left - a.right) / 2;
					return {
						...l,
						id: `${l.from}>${l.to}`,
						d: `M${a.right} ${a.y}C${a.right + bend} ${a.y} ${b.left - bend} ${b.y} ${b.left} ${b.y}`,
					};
				})
			);
		};
		draw();
		const watch = new ResizeObserver(draw);
		watch.observe(root);
		return () => watch.disconnect();
	}, [key, step]);
	return { ref, lines };
}
