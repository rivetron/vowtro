import { type ReactNode, useEffect, useRef, useState } from "react";
import { NavLink, useLocation } from "react-router";
import type { Overview } from "../api.ts";
import { Icon } from "../icons.tsx";
import { NAV } from "../nav.ts";
import { useCounts, useSession } from "../session.ts";
import type { Look } from "../theme.ts";
import { BrandMark, Credit, cx, menuItem, Pop, Segments } from "../ui.tsx";
import { ROLE } from "../words.ts";

/** What waits on each page. */
export const WAITING: Record<string, (c: Overview) => number> = {
	"/requests": (c) => c.requests_waiting,
	"/incidents": (c) => c.incidents_open,
	"/map": (c) =>
		c.suggestions + c.databases_not_on_map + c.fields_not_covered + c.systems_without_purpose,
	"/vendors": (c) => c.vendors_without_contract,
	"/privacy-notice": (c) => Number(c.notice_outdated),
	"/records": (c) => c.record_gaps,
	"/controls": (c) => c.controls_open,
};

const shortcut = /Mac|iPhone|iPad/.test(navigator.userAgent) ? "⌘K" : "Ctrl K";

/** The main navigation. Without `onFold` it is the menu on a phone, inside a dialog with its own title. */
export function Sidebar({
	narrow = false,
	onFold,
	onSearch,
}: {
	narrow?: boolean;
	onFold?: () => void;
	onSearch?: () => void;
}) {
	const { theme, modules } = useSession();
	const { data: counts } = useCounts();
	const nav = useRef<HTMLElement>(null);
	const { pathname } = useLocation();
	useEffect(() => {
		nav.current?.querySelector('[aria-current="page"]')?.scrollIntoView({ block: "nearest" });
	}, [pathname]);
	const [tip, setTip] = useState<{ text: string; top: number } | null>(null);
	// The names are hidden while it is narrow, so they show beside the icon instead.
	const named = (text: string) => {
		if (!narrow) return {};
		const show = (e: { currentTarget: Element }) => {
			const box = e.currentTarget.getBoundingClientRect();
			setTip({ text, top: box.top + box.height / 2 });
		};
		const hide = () => setTip(null);
		return { onMouseEnter: show, onFocus: show, onMouseLeave: hide, onBlur: hide, onClick: hide };
	};
	const groups = NAV.map((g) => ({
		...g,
		items: g.items.filter((n) => !n.module || modules[n.module]),
	}));
	const desktop = !!onFold;
	return (
		<div
			className={cx(
				"flex flex-col gap-4",
				desktop && "h-full py-4",
				desktop && (narrow ? "px-3" : "px-4.5")
			)}
		>
			{desktop && (
				<div className={cx("flex items-center gap-2", narrow ? "flex-col" : "justify-between")}>
					<NavLink to="/" className="flex min-w-0 items-center gap-2.5 rounded-control p-1">
						<BrandMark logo={theme.logo} name={theme.name} className="size-8 shrink-0" />
						<span
							className={cx(
								"truncate font-display text-lg font-extrabold tracking-tight",
								narrow && "sr-only"
							)}
						>
							{theme.name}
						</span>
					</NavLink>
					<button
						type="button"
						aria-expanded={!narrow}
						aria-controls="nav"
						aria-label="Sidebar names"
						onClick={() => {
							setTip(null);
							onFold();
						}}
						className="grid size-9 shrink-0 place-items-center rounded-full text-quiet transition hover:bg-soft hover:text-ink"
					>
						<Icon name="sidebar" />
					</button>
				</div>
			)}
			{onSearch && (
				<button
					type="button"
					onClick={onSearch}
					{...named(`Search ${shortcut}`)}
					className={cx(
						"flex min-h-9 items-center gap-2.5 rounded-full border bg-paper text-quiet transition hover:border-ink/40 hover:text-ink",
						narrow ? "mx-auto size-10 justify-center" : "px-3"
					)}
				>
					<Icon name="search" className="size-4" />
					<span className={cx("text-sm", narrow && "sr-only")}>Search or jump to</span>
					{!narrow && <kbd className="ml-auto font-mono text-xs">{shortcut}</kbd>}
				</button>
			)}
			<nav
				ref={nav}
				id="nav"
				aria-label="Main"
				className={cx(
					"flex flex-col gap-3 short:gap-2",
					desktop && "scroll-area -ml-1 min-h-0 flex-1 py-1 pl-1 [--edge:1.125rem]"
				)}
			>
				{groups.map((g, i) => (
					<div
						key={g.name}
						className={cx(
							"grid grid-cols-1 gap-0.5",
							desktop && i === groups.length - 1 && "mt-auto pt-2"
						)}
					>
						<h2 className={cx("label mb-1 px-3 short:mb-0 tracking-[0.06em]", narrow && "sr-only")}>
							{g.name}
						</h2>
						{narrow && i > 0 && <span className="mx-auto mb-2 block w-5 border-t" />}
						{g.items.map((n) => {
							const waiting = counts ? (WAITING[n.to]?.(counts) ?? 0) : 0;
							return (
								<NavLink
									key={n.to}
									to={n.to}
									end={n.to === "/"}
									{...named(waiting ? `${n.label}, ${waiting} waiting` : n.label)}
									className={({ isActive }) =>
										cx(
											"relative flex min-h-9 scroll-my-1 items-center gap-2.5 rounded-control font-semibold transition short:min-h-7.5 pointer-coarse:min-h-12",
											narrow ? "mx-auto size-10 justify-center" : "px-3",
											isActive ? "bg-ink text-paper" : "text-ink/80 hover:bg-soft hover:text-ink"
										)
									}
								>
									{({ isActive }) => (
										<>
											<Icon name={n.page} />
											<span className={narrow ? "sr-only" : "truncate"}>{n.label}</span>
											{waiting > 0 && <Waiting n={waiting} narrow={narrow} active={isActive} />}
										</>
									)}
								</NavLink>
							);
						})}
					</div>
				))}
			</nav>
			<div className="grid gap-2 border-t pt-3">
				<Me narrow={narrow} above={desktop} named={named} />
				{!narrow && <Credit className="px-2" />}
			</div>
			{tip && (
				<span
					aria-hidden="true"
					className="pointer-events-none fixed left-[4.75rem] z-30 -translate-y-1/2 rounded-control bg-ink px-2.5 py-1.5 text-sm font-semibold whitespace-nowrap text-paper"
					style={{ top: tip.top }}
				>
					{tip.text}
				</span>
			)}
		</div>
	);
}

function Waiting({ n, narrow, active }: { n: number; narrow: boolean; active: boolean }) {
	if (narrow)
		return (
			<span className="absolute top-1.5 right-1.5 size-2 rounded-full bg-link ring-2 ring-card">
				<span className="sr-only">{n} waiting</span>
			</span>
		);
	return (
		<span
			className={cx(
				"ml-auto min-w-6 rounded-full px-1.5 py-px text-center font-mono text-xs",
				active ? "bg-paper/20 text-paper" : "bg-tint text-link"
			)}
		>
			{n}
			<span className="sr-only"> waiting</span>
		</span>
	);
}

const LOOKS: Record<Look, ReactNode> = {
	light: (
		<>
			<Icon name="light" className="size-4" /> Light
		</>
	),
	dark: (
		<>
			<Icon name="dark" className="size-4" /> Dark
		</>
	),
	device: (
		<>
			<Icon name="device" className="size-4" /> Device
		</>
	),
};

export function LookPicker() {
	const { look, setLook } = useSession();
	return <Segments label="Light or dark" value={look} options={LOOKS} onChange={setLook} />;
}

function Me({
	narrow,
	above,
	named,
}: {
	narrow: boolean;
	above: boolean;
	named: (text: string) => object;
}) {
	const { user, signOut } = useSession();
	return (
		<Pop
			above={above}
			className="w-80"
			button={(p) => (
				<button
					type="button"
					{...p}
					{...named(user.name)}
					className={cx(
						"flex min-w-0 items-center gap-2.5 rounded-control text-left transition hover:bg-soft",
						narrow ? "mx-auto size-10 justify-center" : "p-2"
					)}
				>
					<span
						aria-hidden="true"
						className="grid size-8 shrink-0 place-items-center rounded-full bg-tint text-sm font-bold text-link"
					>
						{user.name
							.split(/\s+/)
							.slice(0, 2)
							.map((w) => w.charAt(0).toUpperCase())
							.join("")}
					</span>
					<span className={narrow ? "sr-only" : "min-w-0 flex-1"}>
						<span className="block truncate leading-tight font-semibold">{user.name}</span>
						<span className="block truncate text-sm text-quiet">{ROLE[user.role]}</span>
					</span>
					{!narrow && <Icon name="sort" className="size-4 text-quiet" />}
				</button>
			)}
		>
			{(close) => (
				<div className="grid gap-1">
					<p className="truncate px-3 pt-2 text-sm text-quiet">{user.email}</p>
					<div className="px-1.5 py-2">
						<LookPicker />
					</div>
					<NavLink to="/settings?tab=account" className={menuItem} onClick={close}>
						<Icon name="user" /> Your account
					</NavLink>
					<button type="button" className={menuItem} onClick={signOut}>
						<Icon name="leave" /> Sign out
					</button>
				</div>
			)}
		</Pop>
	);
}
