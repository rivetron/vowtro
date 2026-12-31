import { useCallback, useEffect, useLayoutEffect, useState } from "react";
import { useLocation } from "react-router";
import { call, message, type Session } from "./api.ts";
import { About } from "./pages/About.tsx";
import { AgreePage, ChoicesPage } from "./pages/consent/Agree.tsx";
import { NoticePage } from "./pages/Notice.tsx";
import { PublicForm } from "./pages/PublicForm.tsx";
import { FirstTwoStep, Setup, SignIn } from "./pages/SignIn.tsx";
import { SessionContext, useMedia } from "./session.ts";
import { Shell } from "./shell/Shell.tsx";
import { KeepViews } from "./table.tsx";
import { applyTheme, DEFAULT, type Look, savedLook, saveLook, staffTheme } from "./theme.ts";
import { Problem } from "./ui.tsx";

/** Pages for the company's own customers. They wear the company's theme, not Vowtro's. */
const PUBLIC = ["/request", "/notice", "/agree", "/choices", "/about"];

export function App() {
	const [session, setSession] = useState<Session | null>(null);
	const [error, setError] = useState("");
	const [look, setLook] = useState<Look>(savedLook);
	const deviceDark = useMedia("(prefers-color-scheme: dark)");
	const { pathname } = useLocation();
	const load = useCallback(async () => {
		try {
			setSession(await call<Session>("GET", "/session"));
			setError("");
		} catch (e) {
			setError(message(e));
		}
	}, []);
	useEffect(() => {
		load();
		const out = () => setSession((s) => s && { ...s, user: null });
		window.addEventListener("signed-out", out);
		window.addEventListener("two-step-missing", load);
		return () => {
			window.removeEventListener("signed-out", out);
			window.removeEventListener("two-step-missing", load);
		};
	}, [load]);

	const open = PUBLIC.includes(pathname);
	const theme = session?.theme;
	const dark = look === "device" ? deviceDark : look === "dark";
	useLayoutEffect(() => {
		if (open) theme && applyTheme(theme, false);
		// Until the company's accent arrives, Vowtro's own stands in, so the page never flashes white.
		else applyTheme(staffTheme(theme ?? DEFAULT, dark), true);
	}, [theme, open, dark]);

	if (!session) return <div className="p-8">{error && <Problem text={error} />}</div>;
	if (pathname === "/request") return <PublicForm session={session} />;
	if (pathname === "/notice") return <NoticePage session={session} />;
	if (pathname === "/agree") return <AgreePage session={session} />;
	if (pathname === "/choices") return <ChoicesPage session={session} />;
	if (pathname === "/about") return <About session={session} />;
	if (session.needs_setup) return <Setup theme={session.theme} onDone={load} />;
	if (!session.user) return <SignIn theme={session.theme} sso={session.sso} onDone={load} />;
	const signOut = () => call("POST", "/logout").finally(load);
	if (session.two_step_needed && !session.user.two_step)
		return (
			<FirstTwoStep theme={session.theme} user={session.user} onDone={load} signOut={signOut} />
		);
	return (
		<SessionContext
			value={{
				...session,
				user: session.user,
				refresh: load,
				look,
				setLook: (l) => {
					saveLook(l);
					setLook(l);
				},
				signOut,
			}}
		>
			<KeepViews>
				<Shell />
			</KeepViews>
		</SessionContext>
	);
}
