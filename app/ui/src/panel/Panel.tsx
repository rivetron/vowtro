import { useEffect, useLayoutEffect, useMemo, useState } from "react";
import { MemoryRouter, NavLink, Route, Routes, useLocation, useNavigate } from "react-router";
import {
	type Overview as Counts,
	call,
	message,
	panel,
	type Session,
	sentence,
	useLoad,
} from "../api.ts";
import { Icon, IconsContext } from "../icons.tsx";
import { NAV } from "../nav.ts";
import { Controls } from "../pages/Controls.tsx";
import { Consents } from "../pages/consent/Consents.tsx";
import { DataMap } from "../pages/DataMap.tsx";
import { EvidencePage } from "../pages/Evidence.tsx";
import { Incidents } from "../pages/Incidents.tsx";
import { Overview } from "../pages/Overview.tsx";
import { RecordsPage } from "../pages/Records.tsx";
import { Report } from "../pages/Report.tsx";
import { RequestPage } from "../pages/Request.tsx";
import { Requests } from "../pages/Requests.tsx";
import { Vendors } from "../pages/Vendors.tsx";
import { CountsContext, SessionContext, useSession } from "../session.ts";
import { Paused } from "../shell/Paused.tsx";
import { WAITING } from "../shell/Sidebar.tsx";
import { KeepViews } from "../table.tsx";
import { applyPanelLook } from "../theme.ts";
import {
	Badge,
	Button,
	buttonClass,
	cx,
	Empty,
	Fault,
	Problem,
	useAction,
	useFaults,
} from "../ui.tsx";
import type { FromPanel, PanelLook, ToPanel } from "./messages.ts";
import { PersonCard } from "./PersonCard.tsx";

/** Setting Vowtro up stays in Vowtro itself. These are for the daily work. */
const PAGES = {
	overview: Overview,
	requests: Requests,
	incidents: Incidents,
	map: DataMap,
	consent: Consents,
	vendors: Vendors,
	evidence: EvidencePage,
	records: RecordsPage,
	controls: Controls,
};
const ITEMS = NAV.flatMap((g) => g.items).filter((n) => n.page in PAGES);

const tell = (vowtro: "ready" | "renew") =>
	window.parent.postMessage({ vowtro } satisfies FromPanel, "*");

/** Vowtro inside a customer's own platform. The page around it says who is there and how it looks. */
export function Panel() {
	const [session, setSession] = useState<Session | null>(null);
	const [look, setLook] = useState<PanelLook | null>(null);
	const [error, setError] = useState("");
	const outside = window.parent === window;

	useEffect(() => {
		if (outside) return;
		let waiting: (() => void)[] = [];
		const done = () => {
			for (const go of waiting) go();
			waiting = [];
		};
		const load = async () => {
			try {
				setSession(await call<Session>("GET", "/session"));
				setError("");
			} catch (e) {
				setError(message(e));
			}
		};
		const hear = (e: MessageEvent<ToPanel>) => {
			// Only listed sites can show this page at all, so whoever is around it may speak.
			if (e.source !== window.parent) return;
			switch (e.data?.vowtro) {
				case "look":
					setLook(e.data.look);
					break;
				case "font":
					new FontFace(e.data.name, e.data.data, { weight: "100 900" })
						.load()
						.then((f) => document.fonts.add(f), console.warn);
					break;
				case "failed":
					setError(sentence(e.data.error || "Your platform could not sign you in to Vowtro"));
					done();
					break;
				case "token":
					panel.token = e.data.token;
					done();
					load();
			}
		};
		panel.renew = () => {
			if (!waiting.length) tell("renew");
			return new Promise((go) => waiting.push(go));
		};
		window.addEventListener("message", hear);
		tell("ready");
		return () => window.removeEventListener("message", hear);
	}, [outside]);

	const accent = look?.accent || session?.theme.accent;
	useLayoutEffect(() => {
		if (look && accent) applyPanelLook(look, accent);
	}, [look, accent]);

	if (outside)
		return (
			<main className="p-6">
				<Empty title="This page lives inside your own platform">
					<a className="text-link underline" href="/">
						Open Vowtro itself
					</a>
				</Empty>
			</main>
		);
	if (!session?.user || !look)
		return <div className="p-4">{error && <Problem text={error} />}</div>;
	const { user } = session;
	if (session.panel?.about_person)
		return (
			<IconsContext value={look.icons}>
				<PersonCard error={error} />
			</IconsContext>
		);
	return (
		<IconsContext value={look.icons}>
			<SessionContext
				value={{
					...session,
					user,
					refresh: async () => setSession(await call<Session>("GET", "/session")),
					look: "device",
					setLook: () => {},
					signOut: () => {},
				}}
			>
				<MemoryRouter>
					<KeepViews>
						<Inside pages={look.pages} error={error} />
					</KeepViews>
				</MemoryRouter>
			</SessionContext>
		</IconsContext>
	);
}

function Inside({ pages, error }: { pages: string[]; error: string }) {
	const { modules } = useSession();
	const counts = useLoad<Counts>("/overview", 5000);
	const { pathname } = useLocation();
	const go = useNavigate();
	const wanted = pages.join(" ");
	const items = useMemo(() => {
		const names = wanted.split(" ").filter(Boolean);
		const on = ITEMS.filter((n) => !n.module || modules[n.module]);
		if (!names.length) return on;
		return names.flatMap((name) => on.filter((n) => n.page === name));
	}, [wanted, modules]);
	const first = items[0]?.to;
	// The platform can have its own menu and change `pages` from there.
	useEffect(() => {
		if (first && !items.some((n) => n.to === pathname)) go(first, { replace: true });
	}, [wanted]);
	const { reload } = counts;
	useEffect(() => {
		window.scrollTo(0, 0);
		reload();
	}, [pathname]);

	return (
		<CountsContext value={counts}>
			<div className="grid min-h-dvh grid-cols-1 content-start gap-5 p-4 sm:p-5">
				<div className="flex flex-wrap items-center justify-between gap-x-6 gap-y-2 empty:hidden print:hidden">
					{items.length > 1 && (
						<nav aria-label="Vowtro" className="flex min-w-0 flex-wrap gap-1">
							{items.map((n) => {
								const waiting = counts.data ? (WAITING[n.to]?.(counts.data) ?? 0) : 0;
								return (
									<NavLink
										key={n.to}
										to={n.to}
										end={n.to === "/"}
										className={({ isActive }) =>
											cx(
												"flex min-h-9 items-center gap-2 rounded-button px-3 font-semibold transition pointer-coarse:min-h-12",
												isActive ? "bg-tint text-link" : "text-quiet hover:bg-soft hover:text-ink"
											)
										}
									>
										<Icon name={n.page} className="size-4.5" />
										{n.label}
										{waiting > 0 && (
											<span className="font-mono text-xs">
												{waiting}
												<span className="sr-only"> waiting</span>
											</span>
										)}
									</NavLink>
								);
							})}
						</nav>
					)}
				</div>
				{error && <Problem text={error} />}
				<Rights />
				<div className="min-w-0">
					<Paused />
					<Routes>
						{ITEMS.map((n) => {
							const Body = PAGES[n.page as keyof typeof PAGES];
							return <Route key={n.to} path={n.to} element={<Body />} />;
						})}
						<Route path="/requests/:id" element={<RequestPage />} />
						<Route path="/requests/:id/report" element={<Report />} />
						<Route path="*" element={<Elsewhere path={pathname} />} />
					</Routes>
				</div>
			</div>
		</CountsContext>
	);
}

const inVowtro = (path: string, text: string, look: "main" | "plain") => (
	<a className={buttonClass(look)} href={path} target="_blank" rel="noreferrer">
		{text}
	</a>
);

function Elsewhere({ path }: { path: string }) {
	return (
		<Empty title="This part is in Vowtro itself">
			<p className="mb-4">You may have to sign in there.</p>
			{inVowtro(path, "Open it in a new tab", "main")}
		</Empty>
	);
}

/** Says what someone may do here, and lets an approver confirm with a code that this platform never sees. */
function Rights() {
	const [code, setCode] = useState("");
	const { busy, error, run } = useAction();
	const { form, faults, complete } = useFaults();
	const { user, panel: p, refresh } = useSession();
	if (!p) return null;
	if (p.confirmed || p.own_role === "viewer")
		return (
			<p
				role="status"
				className="flex flex-wrap items-center gap-2 text-sm text-quiet print:hidden"
			>
				{user.name}
				<Badge tone={p.confirmed ? "good" : "quiet"}>
					{p.confirmed ? "Can approve" : "Can look"}
				</Badge>
			</p>
		);
	return (
		<section
			aria-label="Your rights"
			className="flex flex-wrap items-center justify-between gap-x-6 gap-y-3 rounded-box border bg-card px-4 py-3 print:hidden"
		>
			<p className="max-w-prose flex-1 basis-64">
				<strong>You can look for now, {user.name}.</strong>{" "}
				{user.two_step
					? "To approve or change something, enter the code from your authenticator app. It lasts an hour."
					: "To approve or change something, first set up two-step sign-in in Vowtro."}
			</p>
			{user.two_step ? (
				<form
					ref={form}
					noValidate
					className="flex flex-wrap items-center gap-2"
					onSubmit={(e) => {
						e.preventDefault();
						if (!complete()) return;
						run(async () => {
							const next = await call<{ token: string }>("POST", "/panel/confirm", { code });
							panel.token = next.token;
							setCode("");
							await refresh();
						});
					}}
				>
					<input
						name="code"
						aria-label="Code from your authenticator app"
						aria-invalid={faults.code ? true : undefined}
						aria-describedby={faults.code && "code-fault"}
						className="field w-36 font-mono"
						autoComplete="one-time-code"
						placeholder="6 digits"
						required
						value={code}
						onChange={(e) => setCode(e.target.value)}
					/>
					<Button type="submit" busy={busy}>
						Confirm
					</Button>
				</form>
			) : (
				inVowtro("/settings?tab=account", "Set it up", "plain")
			)}
			{(error || faults.code) && (
				<div className="basis-full">
					<Fault id="code" text={faults.code} />
					<Problem text={error} />
				</div>
			)}
		</section>
	);
}
