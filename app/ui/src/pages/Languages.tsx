import { useState } from "react";
import { Link } from "react-router";
import { call, type Purpose, useLoad } from "../api.ts";
import { direction, languageName } from "../consent/questions.ts";
import { useCan, useSession } from "../session.ts";
import {
	Badge,
	Button,
	Card,
	cx,
	Fold,
	Form,
	Input,
	Loaded,
	Page,
	Select,
	TextArea,
} from "../ui.tsx";
import { count } from "../words.ts";

type Text = { name: string; description: string };
type Language = {
	code: string;
	words: Record<string, string> | null;
	uses: Record<string, Text> | null;
};
type Part = "consent" | "form" | "cookies" | "policy";
type Status = {
	own: string;
	on: Language[];
	built_in: Record<string, Record<string, string>>;
	/** The languages that Vowtro has words in. */
	ready: string[];
	/** What the team changed on other screens, in its own language. */
	written: Record<string, string>;
	missing: Record<string, Partial<Record<Part, string[]>>>;
	notice: string[];
};

/** Those of India's constitution, without English. */
const INDIAN = "as bn brx doi gu hi kn kok ks mai ml mni mr ne or pa sa sat sd ta te ur".split(" ");
/** Others that many people read. Any other code of two or three letters works in the API. */
const OTHERS = "ar de en es fr id it ja ko nl pl pt ru th tr vi zh".split(" ");

const PAGES: [Part, string, string][] = [
	["consent", "Consent page, emails and WhatsApp", "consent"],
	["form", "Request form", "public_form"],
	["cookies", "Cookie banner", "cookies"],
	["policy", "Privacy notice", "notice"],
];

/** The words in the order people meet them. */
const GROUPS: [string, RegExp][] = [
	["On every page", /^(email|notice|language|too_many|failed)$/],
	["Consent page", /^(page_|free|adult|pick_one|save|none|change)/],
	["After an answer", /^(sent_|refused_|confirm|done_)/],
	["My choices", /^(choices_|link_|expired)/],
	["Emails", /^mail_/],
	["WhatsApp", /^wa_/],
	["Request form", /^form_/],
	["A person’s own data", /^file_/],
	["Cookie banner", /^cookies_/],
	["Around the privacy notice", /^policy_/],
	["Drafts of the privacy notice", /^draft_/],
];
/** WhatsApp cuts these off. */
const SHORT = ["wa_yes", "wa_no", "wa_stop", "wa_language"];

export function Languages() {
	const status = useLoad<Status>("/languages");
	const purposes = useLoad<Purpose[]>("/purposes");
	return (
		<Page
			title="Languages"
			intro="People should be able to read what you ask them, and what you do with their data, in the language they know."
		>
			<Loaded from={status}>
				{(s) => <Loaded from={purposes}>{(p) => <Editor status={s} purposes={p} />}</Loaded>}
			</Loaded>
		</Page>
	);
}

function Editor({ status, purposes }: { status: Status; purposes: Purpose[] }) {
	const admin = useCan("admin");
	const { modules, refresh } = useSession();
	const [saved, setSaved] = useState(status);
	const [own, setOwn] = useState(status.own);
	const [on, setOn] = useState(status.on);
	const [open, setOpen] = useState("");
	const [done, setDone] = useState(false);
	const put = (next: Language[]) => {
		setOn(next);
		setDone(false);
	};
	const add = (codes: string[]) =>
		put([...on, ...codes.map((code) => ({ code, words: {}, uses: {} }))]);
	const off = (codes: string[]) => codes.filter((c) => !on.some((l) => l.code === c));
	const has = (code: string) => saved.ready.includes(code);
	const indian = off(INDIAN).filter(has);
	const pages = PAGES.filter(([, , module]) => modules[module]);
	return (
		<div className="grid gap-5 xl:grid-cols-[minmax(0,1fr)_minmax(0,22rem)] xl:items-start">
			<Card title="What people can choose">
				<Form
					stay="card"
					submit={done ? "Saved" : "Save"}
					onSubmit={async () => {
						const next = await call<Status>("PUT", "/languages", { own, on });
						setSaved(next);
						setOn(next.on);
						setDone(true);
						await refresh();
					}}
				>
					<p className="max-w-prose text-quiet">
						The first is used until someone picks another. A page offers a language once every text
						on it is there.
					</p>
					<ul className="grid gap-2">
						{on.map((l, i) => (
							<li key={l.code} className="min-w-0 rounded-control border">
								<button
									type="button"
									aria-expanded={open === l.code}
									className="flex min-h-12 w-full flex-wrap items-center gap-x-3 gap-y-1.5 rounded-control px-4 py-2 text-left"
									onClick={() => setOpen(open === l.code ? "" : l.code)}
								>
									<span className="font-semibold">{languageName(l.code, "en")}</span>
									{l.code !== "en" && (
										<span lang={l.code} className="text-quiet">
											{languageName(l.code)}
										</span>
									)}
									<span className="ml-auto flex flex-wrap items-center gap-2">
										{i === 0 && <Badge tone="quiet">First</Badge>}
										<State code={l.code} saved={saved} pages={pages} />
									</span>
								</button>
								{open === l.code && (
									<div className="grid gap-5 border-t px-4 py-4">
										<Readiness code={l.code} saved={saved} pages={pages} />
										<fieldset disabled={!admin} className="grid min-w-0 gap-5">
											<Words
												l={l}
												own={own}
												saved={saved}
												purposes={purposes}
												onChange={(next) =>
													put(on.map((x) => (x.code === l.code ? { ...x, ...next } : x)))
												}
											/>
										</fieldset>
										{admin && (
											<div className="flex flex-wrap gap-2">
												{i > 0 && (
													<Button
														look="plain"
														onClick={() => put([l, ...on.filter((x) => x.code !== l.code)])}
													>
														Use it first
													</Button>
												)}
												{l.code !== own && (
													<Button
														look="danger"
														onClick={() => put(on.filter((x) => x.code !== l.code))}
													>
														Remove {languageName(l.code, "en")}
													</Button>
												)}
											</div>
										)}
									</div>
								)}
							</li>
						))}
					</ul>
					{admin ? (
						<>
							<div className="flex flex-wrap items-end gap-3">
								<div className="w-full max-w-xs">
									<Select
										label="Add a language"
										value=""
										onChange={(code) => code && add([code])}
										options={{
											"": "Choose one",
											...Object.fromEntries(
												off([...INDIAN, ...OTHERS])
													.map((c): [string, string] => [
														c,
														`${languageName(c, "en")}${has(c) ? "" : " (you add the words)"}`,
													])
													.sort(
														([a, x], [b, y]) =>
															Number(has(b)) - Number(has(a)) || x.localeCompare(y)
													)
											),
										}}
									/>
								</div>
								{indian.length > 0 && (
									<Button look="plain" onClick={() => add(indian)}>
										Add {indian.length === 1 ? "the Indian language" : "all Indian languages"}{" "}
										Vowtro has ({indian.length})
									</Button>
								)}
							</div>
							<div className="max-w-xs">
								<Select
									label="Your team writes in"
									hint="The language of your purposes, cookie banner and privacy notice. Its texts come from those screens."
									value={own}
									onChange={(v) => {
										setOwn(v);
										setDone(false);
									}}
									options={Object.fromEntries(on.map((l) => [l.code, languageName(l.code, "en")]))}
								/>
							</div>
						</>
					) : (
						<p className="text-quiet">Only an admin can change these.</p>
					)}
				</Form>
			</Card>
			<Card title="Before you rely on them">
				<div className="grid gap-3 text-quiet">
					<p>
						<strong className="text-ink">
							Vowtro’s translations were made by a machine, and nobody who speaks the languages has
							checked them yet.
						</strong>{" "}
						Ask someone who does to read each page before you use it. What they change here replaces
						our text.
					</p>
					<p>
						India’s law lets people choose English or any of the 22 languages in the Eighth
						Schedule. Vowtro has words in {INDIAN.filter(has).length} of them. The other{" "}
						{INDIAN.length - INDIAN.filter(has).length} need words from you.
					</p>
					<p>
						Your privacy notice is translated on{" "}
						<Link className="text-link underline" to="/privacy-notice">
							its own page
						</Link>
						, where a draft in each language is waiting.
					</p>
				</div>
			</Card>
		</div>
	);
}

/** What a page still needs before it can be read in a language. Nothing means that it is ready. */
function lacks(saved: Status, code: string, part: Part) {
	const missing = saved.missing[code]?.[part] ?? [];
	// The request form also works with the names your team gave its purposes.
	const texts = part === "form" ? missing.filter((k) => !k.startsWith("use:")) : missing;
	if (texts.length) return `${count(texts.length, "text")} missing`;
	return part === "policy" && !saved.notice.includes(code) ? "Notice not translated" : "";
}

type Pages = typeof PAGES;

function State({ code, saved, pages }: { code: string; saved: Status; pages: Pages }) {
	if (!saved.on.some((l) => l.code === code)) return <Badge tone="quiet">Not saved yet</Badge>;
	const left = pages.filter(([part]) => lacks(saved, code, part)).length;
	return left ? (
		<Badge tone="warn">
			{pages.length - left} of {pages.length} pages
		</Badge>
	) : (
		<Badge tone="good">Ready</Badge>
	);
}

function Readiness({ code, saved, pages }: { code: string; saved: Status; pages: Pages }) {
	if (!saved.on.some((l) => l.code === code))
		return <p className="text-quiet">Save once to see what it still needs.</p>;
	return (
		<ul className="grid gap-x-6 gap-y-2 sm:grid-cols-2">
			{pages.map(([part, name]) => {
				const left = lacks(saved, code, part);
				return (
					<li key={part} className="flex items-center justify-between gap-3">
						<span>{name}</span>
						{part === "policy" && left.startsWith("Notice") ? (
							<Link className="text-sm font-semibold text-link underline" to="/privacy-notice">
								Translate it
							</Link>
						) : (
							<Badge tone={left ? "warn" : "good"}>{left || "Ready"}</Badge>
						)}
					</li>
				);
			})}
		</ul>
	);
}

/** Every text in one language, with the one your team wrote as its label. */
function Words({
	l,
	own,
	saved,
	purposes,
	onChange,
}: {
	l: Language;
	own: string;
	saved: Status;
	purposes: Purpose[];
	onChange: (next: Partial<Language>) => void;
}) {
	const text = { lang: l.code, dir: direction(l.code) };
	const english = saved.built_in.en ?? {};
	const mine = l.code === own;
	const missing = new Set(Object.values(saved.missing[l.code] ?? {}).flat());
	const left = (keys: string[]) => keys.filter((k) => missing.has(k)).length;
	const title = (name: string, n: number) => (
		<span className={cx("font-semibold", n > 0 && "text-warn")}>
			{name}
			{n > 0 && ` (${n} missing)`}
		</span>
	);
	return (
		<div className="min-w-0">
			{mine ? (
				<p className="mb-3 max-w-prose text-sm text-quiet">
					Your team writes in this language, so the names of your purposes and the texts you changed
					on other screens are used as they are.
				</p>
			) : (
				purposes.length > 0 && (
					<Fold
						open={left(purposes.map((p) => `use:${p.key}`)) > 0}
						className="border-t pt-2"
						summary={title("Your purposes", left(purposes.map((p) => `use:${p.key}`)))}
					>
						<div className="grid gap-4 py-3">
							{purposes.map((p) => {
								const now = l.uses?.[p.key] ?? { name: "", description: "" };
								const put = (next: Partial<Text>) =>
									onChange({ uses: { ...l.uses, [p.key]: { ...now, ...next } } });
								return (
									<div key={p.key} className="grid gap-3">
										<Input
											{...text}
											label={`Name of “${p.name}”`}
											maxLength={100}
											value={now.name}
											onChange={(name) => put({ name })}
										/>
										{p.description && (
											<TextArea
												{...text}
												label={`What “${p.name}” is for`}
												hint={p.description}
												maxLength={400}
												rows={2}
												value={now.description}
												onChange={(description) => put({ description })}
											/>
										)}
									</div>
								);
							})}
						</div>
					</Fold>
				)
			)}
			{GROUPS.map(([name, keys]) => {
				const group = Object.keys(english).filter(
					(k) => keys.test(k) && !(mine && k in saved.written)
				);
				return (
					<Fold key={name} className="border-t pt-2" summary={title(name, left(group))}>
						<div className="grid gap-4 py-3">
							{group.map((k) => {
								const label = saved.written[k] || english[k] || k;
								return (
									<TextArea
										key={k}
										{...text}
										label={label}
										rows={label.length > 60 ? 3 : 1}
										maxLength={SHORT.includes(k) ? 20 : 600}
										// Our translation does not say what you wrote yourself, so it is not used then.
										placeholder={
											k in saved.written && k !== "form_intro"
												? ""
												: (saved.built_in[l.code]?.[k] ?? "")
										}
										value={l.words?.[k] ?? ""}
										onChange={(v) => onChange({ words: { ...l.words, [k]: v } })}
									/>
								);
							})}
						</div>
					</Fold>
				);
			})}
			<p className="mt-3 text-sm text-quiet">
				Grey text is Vowtro’s own, and is used while a field is empty. Keep words in curly brackets,
				such as <code className="font-mono">{"{company}"}</code>. Vowtro fills them in.
			</p>
		</div>
	);
}
