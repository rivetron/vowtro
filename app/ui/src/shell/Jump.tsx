import { useEffect, useId, useMemo, useRef, useState } from "react";
import { useNavigate } from "react-router";
import { type Request, type System, useLoad } from "../api.ts";
import { Icon, type IconName } from "../icons.tsx";
import { NAV } from "../nav.ts";
import { useCan, useSession } from "../session.ts";
import { cx } from "../ui.tsx";
import { KIND, STATUS } from "../words.ts";

type Item = { group: string; label: string; more?: string; icon: IconName; go: () => void };

/** How many of each group show before anything is typed, and after. */
const LIMIT = { quiet: 4, typing: 8 };

/** Goes to any page, request or system by typing a few letters of it. */
export function Jump({ onClose }: { onClose: () => void }) {
	const { modules, look, setLook } = useSession();
	const can = useCan("approver");
	const nav = useNavigate();
	const requests = useLoad<Request[]>("/requests?open=false");
	const systems = useLoad<System[]>("/systems");
	const [query, setQuery] = useState("");
	const [at, setAt] = useState(0);
	const box = useRef<HTMLDialogElement>(null);
	const id = useId();
	useEffect(() => {
		box.current?.showModal();
	}, []);

	const items = useMemo(() => {
		const to = (path: string) => () => nav(path);
		const all: Item[] = [
			...NAV.flatMap((g) => g.items)
				.filter((n) => !n.module || modules[n.module])
				.map((n) => ({ group: "Pages", label: n.label, icon: n.page, go: to(n.to) })),
			...(can
				? [
						{
							group: "Do",
							label: "New request",
							icon: "plus" as const,
							go: to("/requests?new=1"),
						},
					]
				: []),
			...(can && modules.incidents
				? [
						{
							group: "Do",
							label: "Report an incident",
							icon: "plus" as const,
							go: to("/incidents?new=1"),
						},
					]
				: []),
			...(["light", "dark", "device"] as const)
				.filter((l) => l !== look)
				.map((l) => ({
					group: "Do",
					label: l === "device" ? "Match this device’s light or dark" : `Switch to ${l}`,
					icon: l,
					go: () => setLook(l),
				})),
			...(requests.data ?? []).map((r) => ({
				group: "Requests",
				label: `${KIND[r.kind]} for ${r.person}`,
				more: `${r.ref} · ${STATUS[r.status]}`,
				icon: "requests" as const,
				go: to(`/requests/${r.id}`),
			})),
			...(systems.data ?? []).map((s) => ({
				group: "Systems",
				label: s.name,
				more: s.area,
				icon: "system" as const,
				go: to(`/map?system=${s.id}`),
			})),
		];
		const words = query.toLowerCase().split(/\s+/).filter(Boolean);
		const left: Record<string, number> = {};
		return all.filter((i) => {
			const text = `${i.label} ${i.more ?? ""} ${i.group}`.toLowerCase();
			if (!words.every((w) => text.includes(w))) return false;
			const n =
				left[i.group] ?? (words.length ? LIMIT.typing : i.group === "Pages" ? 99 : LIMIT.quiet);
			left[i.group] = n - 1;
			return n > 0;
		});
	}, [nav, modules, can, look, setLook, requests.data, systems.data, query]);
	const current = Math.min(at, items.length - 1);
	const option = (i: number) => `${id}-${i}`;
	const choose = (i: Item | undefined) => {
		if (!i) return;
		box.current?.close();
		i.go();
	};
	const move = (to: number) => {
		const next = (to + items.length) % Math.max(1, items.length);
		setAt(next);
		document.getElementById(option(next))?.scrollIntoView({ block: "nearest" });
	};

	return (
		<dialog
			ref={box}
			aria-label="Search or jump to"
			closedby="any"
			onClose={onClose}
			className="mx-auto mt-[12vh] mb-auto max-h-[70dvh] w-[min(38rem,calc(100vw-1.5rem))] flex-col overflow-hidden rounded-box border bg-card text-ink open:flex"
		>
			<div className="flex items-center gap-3 border-b px-4">
				<Icon name="search" className="size-5 text-quiet" />
				<input
					type="text"
					role="combobox"
					aria-label="Search"
					aria-expanded="true"
					aria-controls={`${id}-list`}
					aria-activedescendant={items.length ? option(current) : undefined}
					autoComplete="off"
					spellCheck={false}
					placeholder="A page, a request or a system"
					className="h-13 w-full bg-transparent text-lg outline-none placeholder:text-quiet"
					value={query}
					onChange={(e) => {
						setQuery(e.target.value);
						setAt(0);
					}}
					onKeyDown={(e) => {
						if (e.key === "ArrowDown") move(current + 1);
						else if (e.key === "ArrowUp") move(current - 1);
						else if (e.key === "Enter") choose(items[current]);
						else return;
						e.preventDefault();
					}}
				/>
				<button
					type="button"
					onClick={() => box.current?.close()}
					className="label rounded-md border px-2 py-1 hover:text-ink pointer-coarse:py-3"
				>
					Close
				</button>
			</div>
			<div
				id={`${id}-list`}
				role="listbox"
				aria-label="Results"
				tabIndex={-1}
				className="min-h-0 flex-1 overflow-y-auto overscroll-contain p-2"
			>
				{items.map((i, n) => (
					<div key={`${i.group}${i.label}${i.more}`} role="presentation">
						{items[n - 1]?.group !== i.group && (
							<p role="presentation" className="label px-3 pt-3 pb-1.5">
								{i.group}
							</p>
						)}
						{/* biome-ignore lint/a11y/useKeyWithClickEvents: the search box above handles the keys */}
						<div
							id={option(n)}
							role="option"
							aria-selected={n === current}
							tabIndex={-1}
							onMouseMove={() => n !== current && setAt(n)}
							onClick={() => choose(i)}
							className={cx(
								"flex min-h-10 cursor-pointer items-center gap-3 rounded-control px-3 pointer-coarse:min-h-12",
								n === current && "bg-ink text-paper"
							)}
						>
							<Icon name={i.icon} className="size-4.5 opacity-75" />
							<span className="truncate font-semibold">{i.label}</span>
							{i.more && (
								<span
									className={cx("ml-auto shrink-0 truncate text-sm", n !== current && "text-quiet")}
								>
									{i.more}
								</span>
							)}
						</div>
					</div>
				))}
				{!items.length && (
					<p className="px-3 py-8 text-center font-pixel text-xl">Nothing by that name</p>
				)}
			</div>
		</dialog>
	);
}
