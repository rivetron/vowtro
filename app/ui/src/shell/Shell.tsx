import { useEffect, useState } from "react";
import { NavLink, Route, Routes, useLocation } from "react-router";
import { type Overview as Counts, call, useLoad } from "../api.ts";
import { hello } from "../hello.ts";
import { Icon } from "../icons.tsx";
import { pageOf } from "../nav.ts";
import { Controls } from "../pages/Controls.tsx";
import { Cookies } from "../pages/Cookies.tsx";
import { Consents } from "../pages/consent/Consents.tsx";
import { DataMap } from "../pages/DataMap.tsx";
import { EvidencePage } from "../pages/Evidence.tsx";
import { Flags } from "../pages/Flags.tsx";
import { Incidents } from "../pages/Incidents.tsx";
import { Languages } from "../pages/Languages.tsx";
import { NoticeEditor } from "../pages/Notice.tsx";
import { Overview } from "../pages/Overview.tsx";
import { RecordsPage } from "../pages/Records.tsx";
import { Report } from "../pages/Report.tsx";
import { RequestPage } from "../pages/Request.tsx";
import { Requests } from "../pages/Requests.tsx";
import { Settings } from "../pages/Settings.tsx";
import { Vendors } from "../pages/Vendors.tsx";
import { CountsContext, useMedia, useSession } from "../session.ts";
import { BrandMark, Button, Dialog, Empty } from "../ui.tsx";
import { Jump } from "./Jump.tsx";
import { Paused } from "./Paused.tsx";
import { Sidebar } from "./Sidebar.tsx";

const NARROW = "vowtro-sidebar";

export function Shell() {
	const { theme, modules } = useSession();
	const { pathname } = useLocation();
	const wide = useMedia("(min-width: 64rem)");
	const [menu, setMenu] = useState(false);
	const [jump, setJump] = useState(false);
	const [narrow, setNarrow] = useState(() => localStorage.getItem(NARROW) === "narrow");
	const counts = useLoad<Counts>("/overview", 5000);
	const { reload } = counts;
	useEffect(hello, []);
	useEffect(() => {
		setMenu(false);
		window.scrollTo(0, 0);
		reload();
	}, [pathname]);
	useEffect(() => {
		const key = (e: KeyboardEvent) => {
			if ((e.metaKey || e.ctrlKey) && !e.shiftKey && !e.altKey && e.key.toLowerCase() === "k") {
				e.preventDefault();
				setJump(true);
			}
		};
		window.addEventListener("keydown", key);
		return () => window.removeEventListener("keydown", key);
	}, []);
	const counted = modules.usage ? pageOf(pathname) : undefined;
	useEffect(() => {
		// Counting is optional, so a failure is not worth telling the person about.
		if (counted) call("POST", "/usage/page", { page: counted }).catch(() => {});
	}, [counted]);
	const fold = () => {
		localStorage.setItem(NARROW, narrow ? "wide" : "narrow");
		setNarrow(!narrow);
	};
	const search = () => {
		setMenu(false);
		setJump(true);
	};

	return (
		<CountsContext value={counts}>
			<div
				className={`min-h-dvh lg:grid lg:transition-[grid-template-columns] lg:duration-300 lg:ease-out-expo print:block ${narrow ? "lg:grid-cols-[4.5rem_minmax(0,1fr)]" : "lg:grid-cols-[16rem_minmax(0,1fr)]"}`}
			>
				<a
					href="#main"
					className="sr-only focus:not-sr-only focus:fixed focus:top-2 focus:left-2 focus:z-20 focus:rounded-control focus:bg-card focus:p-3"
				>
					Skip to content
				</a>
				{wide ? (
					<aside className="sticky top-0 z-10 h-dvh min-w-0 border-r bg-card print:hidden">
						<Sidebar narrow={narrow} onFold={fold} onSearch={search} />
					</aside>
				) : (
					<header className="sticky top-0 z-10 flex items-center gap-1 border-b bg-card py-2 pr-2 pl-4 print:hidden">
						<NavLink to="/" className="mr-auto flex min-w-0 items-center gap-2.5">
							<BrandMark logo={theme.logo} name={theme.name} className="size-8" />
							<span className="truncate font-display text-lg font-extrabold tracking-tight">
								{theme.name}
							</span>
						</NavLink>
						<Button look="quiet" aria-label="Search" onClick={search}>
							<Icon name="search" />
						</Button>
						<Button look="quiet" aria-label="Menu" onClick={() => setMenu(true)}>
							<Icon name="menu" />
						</Button>
					</header>
				)}
				{menu && !wide && (
					<Dialog side="left" title={theme.name} onClose={() => setMenu(false)}>
						<Sidebar />
					</Dialog>
				)}
				{jump && <Jump onClose={() => setJump(false)} />}
				<main
					id="main"
					className="mx-auto w-full max-w-[82rem] min-w-0 px-4 pt-6 pb-16 sm:px-8 lg:px-10 lg:pt-9"
				>
					<Paused />
					<Routes>
						<Route path="/" element={<Overview />} />
						<Route path="/requests" element={<Requests />} />
						<Route path="/requests/:id" element={<RequestPage />} />
						<Route path="/requests/:id/report" element={<Report />} />
						<Route path="/map" element={<DataMap />} />
						<Route path="/consent" element={<Consents />} />
						<Route path="/cookies" element={<Cookies />} />
						<Route path="/privacy-notice" element={<NoticeEditor />} />
						<Route path="/languages" element={<Languages />} />
						<Route path="/vendors" element={<Vendors />} />
						<Route path="/incidents" element={<Incidents />} />
						<Route path="/flags" element={<Flags />} />
						<Route path="/evidence" element={<EvidencePage />} />
						<Route path="/records" element={<RecordsPage />} />
						<Route path="/controls" element={<Controls />} />
						<Route path="/settings" element={<Settings />} />
						<Route
							path="*"
							element={
								<Empty title="There is nothing at this address">
									We checked again. Still gone.
								</Empty>
							}
						/>
					</Routes>
				</main>
			</div>
		</CountsContext>
	);
}
