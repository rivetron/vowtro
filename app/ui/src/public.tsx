// What the pages for the company's own customers share: its theme, and a language that people can change.
import { type ReactNode, useEffect, useState } from "react";
import { ApiError, call, message, type Session } from "./api.ts";
import { direction, languageName, type Spoken } from "./consent/questions.ts";
import { Icon } from "./icons.tsx";
import { BrandMark, Mark } from "./ui.tsx";

const KEY = "vowtro-language";
const inLink = () => new URLSearchParams(window.location.search).get("lang");

/** What the link says or the person picked before. Empty when they have done neither. */
export const pickedLanguage = () => inLink() ?? sessionStorage.getItem(KEY) ?? "";

/** The language to ask the server for. It falls back to one it has. */
export const firstLanguage = () => pickedLanguage() || navigator.language;

export function keepLanguage(code: string) {
	sessionStorage.setItem(KEY, code);
	if (!inLink()) return;
	// Otherwise the link would bring its own language back on a reload.
	const url = new URL(window.location.href);
	url.searchParams.set("lang", code);
	window.history.replaceState(window.history.state, "", url);
}

/** Loads a page in the person's language. The old one stays up while another language loads. */
export function usePublic<T extends Spoken>(path: string) {
	const [language, setLanguage] = useState(firstLanguage);
	const [data, setData] = useState<T | null>(null);
	const [error, setError] = useState("");
	useEffect(() => {
		let current = true;
		call<T>("GET", `${path}?lang=${encodeURIComponent(language)}`)
			.then((d) => current && setData(d))
			.catch((e) => current && setError(message(e)));
		return () => {
			current = false;
		};
	}, [path, language]);
	const onLanguage = (code: string) => {
		keepLanguage(code);
		setLanguage(code);
	};
	return { data, error, onLanguage };
}

/** Sends an answer. The server's errors are in English, so other languages get a sentence of their own. */
export async function send<T>(q: Spoken, path: string, body: unknown) {
	try {
		return await call<T>("POST", path, body);
	} catch (e) {
		if (q.language === "en" || !(e instanceof ApiError)) throw e;
		throw new Error(e.status === 429 ? q.words.too_many : q.words.failed);
	}
}

/** The page around it all. It wears the company's theme. */
export function Sheet({
	session,
	q,
	onLanguage,
	title,
	children,
	foot,
	mark,
}: {
	session: Session;
	q: Spoken;
	onLanguage: (code: string) => void;
	title: string;
	children: ReactNode;
	/** What stands next to the company's contact at the bottom. */
	foot?: ReactNode;
	mark: boolean | undefined;
}) {
	const { theme } = session;
	const { language, languages, words } = q;
	useEffect(() => {
		document.title = `${title} · ${theme.name}`;
		document.documentElement.lang = language;
		document.documentElement.dir = direction(language);
		return () => {
			document.documentElement.lang = "en";
			document.documentElement.dir = "ltr";
		};
	}, [title, theme.name, language]);
	return (
		<main className="mx-auto max-w-2xl px-5 py-10 sm:py-16">
			<div className="flex flex-wrap items-center justify-between gap-3">
				<div className="flex min-w-0 items-center gap-3">
					<BrandMark logo={theme.logo} name={theme.name} />
					<span className="font-display text-xl font-extrabold tracking-tight">{theme.name}</span>
				</div>
				{languages.length > 1 && (
					<div className="flex items-center gap-2">
						<Icon name="languages" className="size-5 shrink-0 text-quiet" />
						<select
							// Someone who landed in the wrong language has to find this too.
							aria-label={language === "en" ? words.language : `${words.language} / Language`}
							className="field w-auto!"
							value={language}
							onChange={(e) => onLanguage(e.target.value)}
						>
							{languages.map((code) => (
								<option key={code} value={code} lang={code}>
									{languageName(code)}
								</option>
							))}
						</select>
					</div>
				)}
			</div>
			<h1 className="mt-10 text-4xl leading-tight break-words sm:text-5xl sm:leading-tight">
				{title}
			</h1>
			{children}
			<div className="mt-10 grid gap-3 border-t pt-5 text-sm text-quiet">
				<div className="flex flex-wrap gap-x-5 gap-y-2">
					{foot}
					{theme.contact && <bdi>{theme.contact}</bdi>}
				</div>
				{mark !== false && <Mark />}
			</div>
		</main>
	);
}

export function NoticeLink({ url, q }: { url: string; q: Spoken }) {
	if (!url) return null;
	return (
		<a className="text-link underline" href={url} target="_blank" rel="noreferrer">
			{q.words.notice}
		</a>
	);
}
