import { type ReactNode, useCallback, useEffect, useState } from "react";
import { useLocation } from "react-router";
import { ApiError, call, message, type Session } from "../../api.ts";
import type { Questions } from "../../consent/questions.ts";
import {
	firstLanguage,
	keepLanguage,
	NoticeLink,
	pickedLanguage,
	Sheet,
	send,
	usePublic,
} from "../../public.tsx";
import { Button, buttonClass, Check, Form, Group, Input, Problem } from "../../ui.tsx";

type Private = Questions & {
	kind: "ask" | "confirm" | "choices";
	person: string;
	agreed: string[];
};

/** A result, read out by screen readers when it appears. */
function Said({ text, children }: { text?: string; children?: ReactNode }) {
	return (
		<div role="status" className="mt-4">
			<p className="max-w-prose text-lg text-quiet">{text}</p>
			{children && <div className="mt-6">{children}</div>}
		</div>
	);
}

/** The uses with nothing decided for the person, and a no that is as easy as a yes. */
function Ask({
	q,
	agreed = [],
	intro,
	children,
	onSave,
	onNone,
}: {
	q: Questions;
	/** What the person says yes to today. */
	agreed?: string[];
	intro?: string;
	children?: ReactNode;
	onSave: (yes: string[], no: string[], adult: boolean) => Promise<unknown>;
	onNone: () => Promise<unknown>;
}) {
	const { words } = q;
	const [yes, setYes] = useState(agreed);
	const [adult, setAdult] = useState(false);
	const [busy, setBusy] = useState(false);
	const [error, setError] = useState("");
	const news = yes.some((k) => !agreed.includes(k));
	return (
		<>
			<p className="mt-4 max-w-prose text-lg text-quiet">{intro}</p>
			<div className="mt-8">
				<Form
					submit={words.save ?? ""}
					onSubmit={async () => {
						await onSave(
							yes,
							q.uses.map((u) => u.key).filter((k) => !yes.includes(k)),
							adult
						);
					}}
					extra={
						<Button
							look="plain"
							busy={busy}
							onClick={async () => {
								setBusy(true);
								setError("");
								await onNone().catch((e) => setError(message(e)));
								setBusy(false);
							}}
						>
							{words.none}
						</Button>
					}
				>
					<Group
						legend={<legend className="sr-only">{words.page_title}</legend>}
						needed={agreed.length ? "" : words.pick_one}
						className="grid gap-2"
					>
						{q.uses.map((u) => (
							<div
								key={u.key}
								className="rounded-control border bg-card px-4 py-1.5 has-checked:border-link has-checked:bg-tint"
							>
								<Check
									label={u.name}
									hint={u.description}
									checked={yes.includes(u.key)}
									onChange={(on) => setYes(on ? [...yes, u.key] : yes.filter((k) => k !== u.key))}
								/>
							</div>
						))}
					</Group>
					{children}
					{news && (
						<Check
							label={words.adult}
							needed={words.adult_needed}
							checked={adult}
							onChange={setAdult}
						/>
					)}
					<Problem text={error} />
				</Form>
			</div>
			<p className="mt-5 max-w-prose text-quiet">{words.free}</p>
		</>
	);
}

/** The page anyone can open, from a link or a QR code. */
export function AgreePage({ session }: { session: Session }) {
	const { data: q, error, onLanguage } = usePublic<Questions>("/public/consent");
	const [email, setEmail] = useState("");
	const [done, setDone] = useState<"" | "sent" | "refused">("");
	if (!q) return <div className="p-8">{error && <Problem text={error} />}</div>;
	const { words } = q;
	return (
		<Sheet
			session={session}
			q={q}
			onLanguage={onLanguage}
			mark={q.mark}
			title={words[done ? `${done}_title` : "page_title"] ?? ""}
			foot={
				<>
					<NoticeLink url={q.notice_url} q={q} />
					<a className="text-link underline" href="/choices">
						{words.change}
					</a>
				</>
			}
		>
			{done ? (
				<Said text={words[`${done}_text`]} />
			) : (
				<>
					{q.by_email && (
						<Ask
							// Another language is another text to agree to, so the ticks start over.
							key={q.language}
							q={q}
							intro={words.page_intro}
							onSave={async (yes, _, adult) => {
								await send(q, "/public/consent", { email, wording: q.wording, yes, adult });
								setDone("sent");
							}}
							onNone={async () => setDone("refused")}
						>
							<Input
								label={words.email ?? ""}
								type="email"
								autoComplete="email"
								dir="ltr"
								required
								value={email}
								onChange={setEmail}
							/>
						</Ask>
					)}
					{q.whatsapp && (
						<p className="mt-6">
							<a className={buttonClass("plain")} href={q.whatsapp}>
								WhatsApp
							</a>
						</p>
					)}
				</>
			)}
		</Sheet>
	);
}

/** What one person decided, behind a link of their own. Without a link it offers to send one. */
export function ChoicesPage({ session }: { session: Session }) {
	// The link's secret part sits after the #, so the browser never sends it by itself.
	const token = useLocation().hash.slice(1);
	const [language, setLanguage] = useState("");
	const [page, setPage] = useState<Private | null>(null);
	const [words, setWords] = useState<Questions | null>(null);
	const [ended, setEnded] = useState(false);
	const [error, setError] = useState("");
	const [saved, setSaved] = useState(false);
	const load = useCallback(async () => {
		const lang = language || pickedLanguage();
		try {
			if (token) {
				try {
					setPage(await call<Private>("POST", "/public/consent/open", { token, language: lang }));
					return;
				} catch (e) {
					if (!(e instanceof ApiError && e.code === "link_ended")) throw e;
					setEnded(true);
				}
			}
			setPage(null);
			setWords(
				await call<Questions>(
					"GET",
					`/public/consent/words?lang=${encodeURIComponent(lang || firstLanguage())}`
				)
			);
		} catch (e) {
			setError(message(e));
		}
	}, [token, language]);
	useEffect(() => {
		load();
	}, [load]);
	const onLanguage = (code: string) => {
		keepLanguage(code);
		setLanguage(code);
	};
	if (error) return <div className="p-8">{<Problem text={error} />}</div>;
	if (!page)
		return words && <SendLink session={session} q={words} onLanguage={onLanguage} ended={ended} />;
	const { words: say } = page;
	const sheet = { session, q: page, onLanguage, mark: page.mark };
	const notice = <NoticeLink url={page.notice_url} q={page} />;
	const answer = async (body: Record<string, unknown>) => {
		await send(page, "/public/consent/answer", { token, wording: page.wording, ...body });
		setSaved(true);
	};
	if (saved)
		return (
			<Sheet {...sheet} title={say.done_title ?? ""} foot={notice}>
				<Said text={say.done_text}>
					<Button
						look="plain"
						onClick={async () => {
							// A confirmed link has done its work, so changing something needs one that lasts.
							if (page.kind === "confirm") window.location.href = "/choices";
							else {
								await load();
								setSaved(false);
							}
						}}
					>
						{say.change}
					</Button>
				</Said>
			</Sheet>
		);
	if (page.kind === "confirm")
		return (
			<Sheet {...sheet} title={say.confirm_title ?? ""} foot={notice}>
				<p className="mt-4 text-lg text-quiet">{say.confirm_text}</p>
				<ul className="mt-6 grid gap-2">
					{page.uses.map((u) => (
						<li key={u.key} className="rounded-control border bg-card px-4 py-3">
							<span className="block font-semibold">{u.name}</span>
							<span className="text-sm text-quiet">{u.description}</span>
						</li>
					))}
				</ul>
				<p className="my-6 text-quiet" dir="ltr">
					{page.person}
				</p>
				<Form submit={say.confirm ?? ""} onSubmit={() => answer({})}>
					{null}
				</Form>
				<p className="mt-5 max-w-prose text-quiet">{say.free}</p>
			</Sheet>
		);
	const all = page.uses.map((u) => u.key);
	return (
		<Sheet
			{...sheet}
			title={say[page.kind === "ask" ? "page_title" : "choices_title"] ?? ""}
			foot={
				<>
					{notice}
					<bdi>{page.person}</bdi>
				</>
			}
		>
			<Ask
				key={page.language + page.kind}
				q={page}
				agreed={page.agreed}
				intro={say[page.kind === "ask" ? "page_intro" : "choices_intro"]}
				onSave={(yes, no, adult) => answer({ yes, no, adult })}
				onNone={() => answer({ no: all })}
			/>
		</Sheet>
	);
}

function SendLink({
	session,
	q,
	onLanguage,
	ended,
}: {
	session: Session;
	q: Questions;
	onLanguage: (code: string) => void;
	ended: boolean;
}) {
	const { words } = q;
	const [email, setEmail] = useState("");
	const [sent, setSent] = useState(false);
	return (
		<Sheet
			session={session}
			q={q}
			onLanguage={onLanguage}
			mark={q.mark}
			title={words.link_title ?? ""}
			foot={<NoticeLink url={q.notice_url} q={q} />}
		>
			{ended && !sent && (
				<div className="mt-6">
					<Problem text={words.expired ?? ""} />
				</div>
			)}
			{sent ? (
				<Said text={words.link_sent} />
			) : (
				q.by_email && (
					<>
						<p className="mt-4 mb-8 text-lg text-quiet">{words.link_text}</p>
						<Form
							submit={words.link_send ?? ""}
							onSubmit={async () => {
								await send(q, "/public/consent/link", { email, language: q.language });
								setSent(true);
							}}
						>
							<Input
								label={words.email ?? ""}
								type="email"
								autoComplete="email"
								dir="ltr"
								required
								value={email}
								onChange={setEmail}
							/>
						</Form>
					</>
				)
			)}
			{q.whatsapp && (
				<p className="mt-6">
					<a className={buttonClass("plain")} href={q.whatsapp}>
						WhatsApp
					</a>
				</p>
			)}
		</Sheet>
	);
}
