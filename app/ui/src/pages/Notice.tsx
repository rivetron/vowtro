import { useState } from "react";
import { Link } from "react-router";
import { call, type Session, useLoad } from "../api.ts";
import { direction, languageName, type Spoken } from "../consent/questions.ts";
import { Sheet, usePublic } from "../public.tsx";
import { useCan, useSession } from "../session.ts";
import {
	Badge,
	Button,
	Card,
	Empty,
	Fold,
	Form,
	Input,
	Loaded,
	Page,
	Prose,
	Select,
	TextArea,
} from "../ui.tsx";
import { count, time } from "../words.ts";

type Section = { heading: string; body: string };
type Translations = Record<string, Section[]>;
type Notice = {
	version: number;
	language: string;
	sections: Section[];
	translations: Translations;
	published_by: string;
	published_at: string;
};
type Status = {
	published: Notice | null;
	/** The language the team writes in. */
	language: string;
	drafts: Translations;
	outdated: boolean;
};
type PublicNotice = Spoken & { version: number; sections: Section[]; published_at: string };

/** The notice as the public reads it. */
export function NoticePage({ session }: { session: Session }) {
	const { data: q, error, onLanguage } = usePublic<PublicNotice>("/public/notice");
	if (!q)
		return (
			<main className="mx-auto max-w-2xl px-5 py-10 sm:py-16">
				{error && <Empty title="There is no notice here yet" />}
			</main>
		);
	const say = (key: string) => q.words[`policy_${key}`] ?? "";
	const date = new Intl.DateTimeFormat(q.language === "en" ? "en-GB" : q.language, {
		dateStyle: "long",
	});
	return (
		<Sheet
			session={session}
			q={q}
			onLanguage={onLanguage}
			mark={session.mark}
			title={say("title")}
			foot={
				session.modules.public_form && (
					<a className="text-link underline" href={`/request?lang=${q.language}`}>
						{say("request")}
					</a>
				)
			}
		>
			<p className="mt-4 text-quiet">
				{say("version")
					.replace("{version}", String(q.version))
					.replace("{date}", date.format(new Date(q.published_at)))}
			</p>
			{q.sections.map((s) => (
				<section key={s.heading} className="mt-10 text-lg break-words">
					<h2 className="text-2xl">{s.heading}</h2>
					<Prose text={s.body} />
				</section>
			))}
		</Sheet>
	);
}

export function NoticeEditor() {
	const status = useLoad<Status>("/notice");
	return (
		<Page
			title="Privacy notice"
			intro="Drafted from your data map, so it says what you really do. Read it, change it, and have a lawyer check it."
		>
			<Loaded from={status}>
				{(s) => <Editor key={s.published?.version} status={s} onSaved={status.reload} />}
			</Loaded>
		</Page>
	);
}

/** A section in every language it has, so adding or removing one keeps them all alike. */
type Texts = Record<string, Section>;
type Row = { id: number; text: Texts };
let nextID = 0;
const EMPTY: Section = { heading: "", body: "" };

/** Puts the same section of each language together. */
function rowsOf(languages: Translations, own: string): Row[] {
	return (languages[own] ?? []).map((_, i) => ({
		id: nextID++,
		text: Object.fromEntries(
			Object.entries(languages).flatMap(([code, s]) => (s[i] ? [[code, s[i]]] : []))
		),
	}));
}

function Editor({ status, onSaved }: { status: Status; onSaved: () => Promise<void> }) {
	const { published, drafts, outdated, language: own } = status;
	const { notice_url, refresh } = useSession();
	const admin = useCan("admin");
	const before: Translations = published
		? { ...published.translations, [published.language]: published.sections }
		: {};
	const [rows, setRows] = useState(() =>
		rowsOf(before[own] ? before : { [own]: drafts[own] ?? [] }, own)
	);
	const [language, setLanguage] = useState(own);
	const codes = Object.keys(drafts);
	const text = (r: Row, code = language) => r.text[code] ?? EMPTY;
	const change = (id: number, next: Partial<Section>) =>
		setRows(
			rows.map((r) =>
				r.id === id ? { ...r, text: { ...r.text, [language]: { ...text(r), ...next } } } : r
			)
		);
	/** What the data map says today in this section. Drafts have the same sections in every language. */
	const draftOf = (r: Row, code = language) =>
		drafts[code]?.[(drafts[own] ?? []).findIndex((d) => d.heading === text(r, own).heading)];
	const full = (s: Section) => !!s.heading.trim() && !!s.body.trim();
	const empty = (code: string) => rows.filter((r) => !full(text(r, code))).length;
	const started = (code: string) => empty(code) < rows.length;
	const missing = (drafts[own] ?? []).flatMap((d, i) =>
		rows.some((r) => text(r, own).heading === d.heading) ? [] : [{ heading: d.heading, i }]
	);
	const translating = language !== own;
	const fillable = translating && rows.some((r) => !full(text(r)) && draftOf(r));
	return (
		<>
			<Card
				title={published ? `Version ${published.version} is public` : "Not published yet"}
				action={
					published && (
						<Badge tone={outdated ? "warn" : "good"}>
							{outdated ? "Your map has changed" : "Matches your map"}
						</Badge>
					)
				}
			>
				<div className="grid max-w-prose gap-2">
					{published && (
						<p className="text-quiet">
							Published by {published.published_by}, {time(published.published_at)}.
						</p>
					)}
					{outdated && (
						<p>
							Something this notice describes is different on your data map now. The parts that
							differ are marked below.
						</p>
					)}
					{!published && (
						<p className="text-quiet">Nobody outside your team can see it until you publish it.</p>
					)}
					{notice_url && (
						<p>
							<a
								className="font-semibold text-link underline underline-offset-4"
								href={notice_url}
								target="_blank"
								rel="noreferrer"
							>
								See what the public reads
							</a>
						</p>
					)}
				</div>
			</Card>
			<Card title={admin ? "Edit the notice" : "The notice"}>
				{admin ? (
					<Form
						stay="card"
						submit={published ? "Publish a new version" : "Publish"}
						onSubmit={async () => {
							const others = codes.filter((c) => c !== own && started(c));
							const half = others.find((c) => empty(c));
							if (half) {
								setLanguage(half);
								throw new Error(
									`The notice in ${languageName(half, "en")} lacks ${count(empty(half), "section")}. Finish it, or clear its other sections.`
								);
							}
							await call("POST", "/notice", {
								sections: rows.map((r) => text(r, own)),
								translations: Object.fromEntries(
									others.map((c) => [c, rows.map((r) => text(r, c))])
								),
							});
							await Promise.all([onSaved(), refresh()]);
						}}
						extra={
							!translating && (
								<Button
									look="plain"
									onClick={() => setRows([...rows, { id: nextID++, text: { [own]: EMPTY } }])}
								>
									Add a section
								</Button>
							)
						}
					>
						<div className="flex flex-wrap items-end gap-x-6 gap-y-3">
							{codes.length > 1 && (
								<div className="w-full max-w-xs">
									<Select
										label="Language"
										value={language}
										onChange={setLanguage}
										options={Object.fromEntries(
											codes.map((c) => {
												const state = !started(c)
													? "not translated"
													: empty(c)
														? `${count(empty(c), "section")} missing`
														: "";
												return [c, languageName(c, "en") + (state && ` (${state})`)];
											})
										)}
									/>
								</div>
							)}
							{fillable && (
								<Button
									look="plain"
									onClick={() =>
										setRows(
											rows.map((r) => {
												const d = draftOf(r);
												return full(text(r)) || !d
													? r
													: { ...r, text: { ...r.text, [language]: d } };
											})
										)
									}
								>
									Fill in from the data map
								</Button>
							)}
						</div>
						<p className="max-w-prose text-quiet">
							{translating
								? "Vowtro’s drafts are machine translations. What your team typed on other screens stays in your own language in them, so translate that too, and have someone who speaks the language read it all."
								: "Start a line with a hyphen and a space to make a list."}{" "}
							{codes.length === 1 && (
								<>
									To publish it in more languages, add them under{" "}
									<Link className="text-link underline" to="/languages">
										Languages
									</Link>
									.
								</>
							)}
						</p>
						<div className="border-y">
							{rows.map((r, i) => {
								const { heading, body } = text(r);
								const name = text(r, own).heading;
								const now = draftOf(r);
								const differs = !!now && !!body && now.body !== body;
								const say = { lang: language, dir: direction(language) };
								return (
									<Fold
										key={`${r.id}${language}`}
										open={!heading || differs || undefined}
										className="border-t py-1 first:border-t-0"
										summary={
											<>
												<span className="shrink-0 font-semibold">{name || `Section ${i + 1}`}</span>
												<span className="min-w-0 truncate text-sm text-quiet group-open/fold:invisible max-sm:hidden">
													{body}
												</span>
												{(differs || (translating && !full(text(r)))) && (
													<span className="ml-auto">
														<Badge tone="warn">
															{differs
																? translating
																	? "Differs from the draft"
																	: "Map has changed"
																: "Not translated"}
														</Badge>
													</span>
												)}
											</>
										}
									>
										<fieldset className="grid gap-4 pt-2 pb-5 sm:pl-6">
											<legend className="sr-only">Section {i + 1}</legend>
											{translating && (
												<div className="rounded-control bg-soft px-4 py-1 text-sm">
													<Prose text={text(r, own).body} />
												</div>
											)}
											<Input
												{...say}
												label="Heading"
												required={!translating}
												maxLength={150}
												value={heading}
												onChange={(v) => change(r.id, { heading: v })}
											/>
											<TextArea
												{...say}
												label="Text"
												required={!translating}
												maxLength={10000}
												className="field field-sizing-content max-h-96 min-h-24"
												value={body}
												onChange={(v) => change(r.id, { body: v })}
											/>
											<div className="flex flex-wrap items-center gap-x-5 gap-y-2">
												{differs && (
													<Button look="plain" onClick={() => change(r.id, now)}>
														Use what the data map says now
													</Button>
												)}
												{translating ? (
													<Button look="text" onClick={() => change(r.id, EMPTY)}>
														Clear
													</Button>
												) : (
													<Button
														look="text"
														aria-label={`Remove ${name || "this section"}`}
														onClick={() => setRows(rows.filter((x) => x.id !== r.id))}
													>
														Remove
													</Button>
												)}
											</div>
										</fieldset>
									</Fold>
								);
							})}
						</div>
						{!translating && missing.length > 0 && (
							<div className="flex flex-wrap items-center gap-2">
								<span className="text-quiet">Your data map can also fill in:</span>
								{missing.map((m) => (
									<Button
										key={m.heading}
										look="plain"
										onClick={() =>
											setRows([
												...rows,
												{
													id: nextID++,
													// Only where there is a translation already. The others stay untouched.
													text: Object.fromEntries(
														codes.flatMap((c) => {
															const d = drafts[c]?.[m.i];
															return d && (c === own || started(c)) ? [[c, d]] : [];
														})
													),
												},
											])
										}
									>
										{m.heading}
									</Button>
								))}
							</div>
						)}
					</Form>
				) : (
					rows.map((r) => (
						<section key={r.id} className="mb-6">
							<h3 className="text-lg">{text(r).heading}</h3>
							<Prose text={text(r).body} />
						</section>
					))
				)}
			</Card>
		</>
	);
}
