import { useEffect, useRef, useState } from "react";
import { Link, useSearchParams } from "react-router";
import { call, useLoad } from "../api.ts";
import { type BannerConfig, type Category, mountBanner, type Position } from "../banner/view.ts";
import { languageName } from "../consent/questions.ts";
import { useCan, useSession } from "../session.ts";
import {
	Badge,
	Button,
	Card,
	Check,
	cx,
	Fold,
	Form,
	Input,
	Loaded,
	Page,
	Secret,
	Segments,
	TextArea,
} from "../ui.tsx";
import { count, time } from "../words.ts";

type Banner = {
	title: string;
	text: string;
	position: Position;
	button_side: BannerConfig["button_side"];
	categories: Category[];
	sites: string[];
	ask_again_days: number;
	version: number;
};
/** Shown is the banner as visitors get it now, in the language the team writes in. */
type Saved = {
	banner: Banner;
	counts: Counts;
	shown: BannerConfig;
	/** Languages that lack a translation of what the team changed. */
	unfinished: string[];
};
type Counts = { visitors: number; allowed: Record<string, number>; rejected: number };
type Choice = {
	at: string;
	visitor: string;
	action: "accept" | "reject" | "choose" | "signal";
	allowed: string[];
	version: number;
	site: string;
	language: string;
	/** The browser asked not to sell or share data. */
	signal: boolean;
};

/** Categories that can be switched on, in the order visitors see them. */
const MORE: Category[] = [
	{
		key: "preferences",
		name: "Preferences",
		description: "Remember choices such as your language.",
		cookies: [],
	},
	{
		key: "analytics",
		name: "Analytics",
		description: "Count visits, so we know which pages help.",
		cookies: ["_ga*"],
	},
	{
		key: "marketing",
		name: "Marketing",
		description: "Measure our ads and show you relevant ones.",
		cookies: ["_gcl_*", "_fbp"],
	},
];
const ORDER = ["necessary", ...MORE.map((c) => c.key)];

const BOX = "The page stays usable. Visitors open the choices when they want them.";
const BAR = "As wide as the page and as low as it can be, with the buttons beside the text.";
const SIDE = "Shows every choice at once. On a phone it becomes a box at the bottom.";
/** Each place's name, where its small drawing puts the banner, and what to know about it. In the order of the page. */
const PLACES: [Position, string, string, string][] = [
	["top-left", "Top left", "top-1.5 left-1.5 h-5 w-7", BOX],
	[
		"top",
		"Top bar",
		"inset-x-1.5 top-1.5 h-3",
		`${BAR} It covers your menu until someone answers.`,
	],
	["top-right", "Top right", "top-1.5 right-1.5 h-5 w-7", BOX],
	["left", "Left panel", "inset-y-1.5 left-1.5 w-6", SIDE],
	[
		"center",
		"Middle",
		"inset-0 m-auto h-6 w-9",
		"The page waits, darkened, until someone answers.",
	],
	["right", "Right panel", "inset-y-1.5 right-1.5 w-6", SIDE],
	["bottom-left", "Bottom left", "bottom-1.5 left-1.5 h-5 w-7", BOX],
	["bottom", "Bottom bar", "inset-x-1.5 bottom-1.5 h-3", BAR],
	["corner", "Bottom right", "right-1.5 bottom-1.5 h-5 w-7", BOX],
];
const SIDES = { left: "Bottom left", right: "Bottom right" };

const PARTS = { banner: "The banner", install: "Put it on your website", answers: "Answers" };
type Part = keyof typeof PARTS;

export function Cookies() {
	const admin = useCan("admin");
	const saved = useLoad<Saved>("/banner");
	const [params, setParams] = useSearchParams();
	const part = (Object.keys(PARTS) as Part[]).find((k) => k === params.get("show")) ?? "banner";
	return (
		<Page
			title="Cookie banner"
			intro="Asks visitors of your websites before any cookie that needs permission, and keeps proof of the answer."
		>
			<Loaded from={saved}>
				{({ banner, counts, shown, unfinished }) => (
					<>
						<Segments
							label="Part of the cookie banner"
							value={part}
							options={PARTS}
							onChange={(show) => setParams({ show }, { replace: true })}
						/>
						{/* It stays on the page, so a look at another part does not lose what was typed. */}
						<div hidden={part !== "banner"} className="page-in">
							<Editor banner={banner} shown={shown} admin={admin} onSaved={saved.reload} />
						</div>
						{part === "banner" && unfinished.length > 0 && (
							<p className="rounded-control border border-warn/45 bg-card px-4 py-3">
								Not shown in {unfinished.map((c) => languageName(c, "en")).join(", ")}, because the
								translations no longer say what your banner says. Translate your changes under{" "}
								<Link className="text-link underline" to="/languages">
									Languages
								</Link>
								.
							</p>
						)}
						{part === "install" && (
							<div className="page-in">
								<Install sites={banner.sites} />
							</div>
						)}
						{part === "answers" && (
							<div className="page-in grid grid-cols-1 gap-5">
								<Answers banner={banner} counts={counts} />
								<Lookup />
							</div>
						)}
					</>
				)}
			</Loaded>
		</Page>
	);
}

function Editor({
	banner,
	shown,
	admin,
	onSaved,
}: {
	banner: Banner;
	shown: BannerConfig;
	admin: boolean;
	onSaved: () => Promise<void>;
}) {
	const [b, setB] = useState(banner);
	const [sites, setSites] = useState(banner.sites.join("\n"));
	const [again, setAgain] = useState(false);
	const [done, setDone] = useState(false);
	const set = (next: Partial<Banner>) => {
		setB({ ...b, ...next });
		setDone(false);
	};
	const change = (key: string, next: Partial<Category>) =>
		set({ categories: b.categories.map((c) => (c.key === key ? { ...c, ...next } : c)) });
	const toggle = (c: Category, on: boolean) =>
		set({
			categories: (on ? [...b.categories, c] : b.categories.filter((x) => x.key !== c.key)).sort(
				(x, y) => ORDER.indexOf(x.key) - ORDER.indexOf(y.key)
			),
		});
	return (
		<div
			className={
				admin ? "grid gap-6 xl:grid-cols-[minmax(0,26rem)_minmax(0,1fr)] xl:items-start" : "grid"
			}
		>
			{admin && (
				<Card title="What visitors read">
					<Form
						stay="card"
						submit={done ? "Saved" : "Save"}
						onSubmit={async () => {
							const { version: _, ...rest } = b;
							const next = await call<Banner>("PUT", "/banner", {
								...rest,
								sites: sites.split("\n").filter((s) => s.trim()),
								ask_again: again,
							});
							setB(next);
							setSites(next.sites.join("\n"));
							setAgain(false);
							await onSaved();
							setDone(true);
						}}
					>
						<TextArea
							label="Your websites"
							hint="One on each line. The banner only works on these."
							placeholder="https://www.example.com"
							rows={2}
							value={sites}
							onChange={(v) => {
								setSites(v);
								setDone(false);
							}}
						/>
						<Input
							label="Title"
							required
							maxLength={100}
							value={b.title}
							onChange={(title) => set({ title })}
						/>
						<TextArea
							label="Text"
							required
							maxLength={600}
							value={b.text}
							onChange={(text) => set({ text })}
						/>
						<fieldset>
							<legend className="mb-2 font-semibold">Where it appears</legend>
							<div className="grid grid-cols-3 gap-2">
								{PLACES.map(([place, name, shape]) => (
									<label
										key={place}
										className="grid cursor-pointer justify-items-center gap-2 rounded-control border p-2 text-center text-sm font-semibold transition hover:border-quiet has-checked:border-link has-checked:bg-tint has-focus-visible:outline-2 has-focus-visible:outline-offset-2 has-focus-visible:outline-link"
									>
										<input
											type="radio"
											name="position"
											className="sr-only"
											checked={b.position === place}
											onChange={() => set({ position: place })}
										/>
										<span
											aria-hidden="true"
											className="relative h-14 w-full max-w-24 rounded-md border bg-paper"
										>
											<span
												className={cx(
													"absolute rounded-xs",
													shape,
													b.position === place ? "bg-accent" : "bg-quiet/45"
												)}
											/>
										</span>
										{name}
									</label>
								))}
							</div>
							<p aria-live="polite" className="mt-2 text-sm text-quiet">
								{PLACES.find(([place]) => place === b.position)?.[3]}
							</p>
						</fieldset>
						<div>
							<p className="mb-2 font-semibold">Where the “Cookie settings” button stays</p>
							<Segments
								label="Side of the Cookie settings button"
								value={b.button_side}
								options={SIDES}
								onChange={(button_side) => set({ button_side })}
							/>
							<p className="mt-2 text-sm text-quiet">
								It stays on every page, so an answer is as easy to change as it was to give. Pick
								the side your chat button is not on.
							</p>
						</div>
						<fieldset>
							<legend className="mb-2 font-semibold">What visitors can choose</legend>
							<div className="grid gap-2">
								{ORDER.map((key) => {
									const c = b.categories.find((x) => x.key === key);
									const blank = MORE.find((x) => x.key === key);
									const shown = c ?? blank;
									if (!shown) return null;
									return (
										<div key={key} className="rounded-control border px-4 py-1.5">
											<Check
												label={shown.name}
												hint={
													key === "necessary" ? "Always on. No permission is needed." : undefined
												}
												checked={!!c}
												disabled={key === "necessary"}
												onChange={(on) => blank && toggle(blank, on)}
											/>
											{c && (
												<Fold className="-ml-1 pb-1" summary={`Edit ${c.name.toLowerCase()}`}>
													<div className="grid gap-4 py-3">
														<Input
															label="Name"
															required
															maxLength={60}
															value={c.name}
															onChange={(name) => change(key, { name })}
														/>
														<TextArea
															label="What it is for"
															required
															maxLength={400}
															rows={2}
															value={c.description}
															onChange={(description) => change(key, { description })}
														/>
														<CookieNames
															value={c.cookies}
															onChange={(cookies) => change(key, { cookies })}
														/>
													</div>
												</Fold>
											)}
										</div>
									);
								})}
							</div>
						</fieldset>
						<Input
							label="Ask again after how many days?"
							type="number"
							min={1}
							max={365}
							required
							value={b.ask_again_days}
							onChange={(v) => set({ ask_again_days: Number(v) })}
						/>
						<Check
							label="Ask everyone again now"
							hint="Use this when what you do with cookies has changed. A new category always asks again."
							checked={again}
							onChange={(v) => {
								setAgain(v);
								setDone(false);
							}}
						/>
					</Form>
				</Card>
			)}
			<Preview banner={b} shown={shown} />
		</div>
	);
}

function CookieNames({ value, onChange }: { value: string[]; onChange: (v: string[]) => void }) {
	const [text, setText] = useState(value.join(", "));
	return (
		<Input
			label="Cookies it sets"
			hint="Names with commas between them. _ga* means all that start with _ga. They are removed when permission is taken back."
			value={text}
			onChange={(v) => {
				setText(v);
				onChange(
					v
						.split(",")
						.map((n) => n.trim())
						.filter(Boolean)
				);
			}}
		/>
	);
}

const SCREENS = { computer: "Computer", phone: "Phone" };
/** The size of the stand-in page. */
const WIDTH = { computer: 1000, phone: 375 };
const HEIGHT = 720;

/** The real banner, drawn by the script that visitors get, over a stand-in for a website. */
function Preview({ banner, shown }: { banner: Banner; shown: BannerConfig }) {
	const { theme } = useSession();
	const { mark } = shown;
	const host = useRef<HTMLDivElement>(null);
	const frame = useRef<HTMLDivElement>(null);
	const [room, setRoom] = useState(0);
	const [screen, setScreen] = useState<keyof typeof SCREENS>(() =>
		window.innerWidth < 640 ? "phone" : "computer"
	);
	const width = WIDTH[screen];
	useEffect(() => {
		if (!frame.current) return;
		const watch = new ResizeObserver(([e]) => setRoom(e?.contentRect.width ?? 0));
		watch.observe(frame.current);
		return () => watch.disconnect();
	}, []);
	useEffect(() => {
		if (!host.current) return;
		mountBanner(
			host.current,
			{ ...shown, ...banner, theme },
			{
				preview: width,
				onChoice: () => {},
				onLanguage: async (code) => {
					if (code === shown.language) return { ...shown, ...banner, theme };
					const { position, button_side } = banner;
					const next = await call<BannerConfig>("GET", `/public/banner?lang=${code}`);
					return { ...next, position, button_side, theme };
				},
			}
		).ask();
	}, [banner, shown, theme, width]);
	const scale = Math.min(1, room / width, Math.max(room / WIDTH.computer, 0.7));
	return (
		<section aria-label="Preview" className="min-w-0 xl:sticky xl:top-6">
			<div className="mb-3 flex flex-wrap items-center justify-between gap-3">
				<h2 className="text-lg">Preview</h2>
				<Segments label="Screen" value={screen} options={SCREENS} onChange={setScreen} />
			</div>
			<div
				ref={frame}
				className="overflow-hidden rounded-box border bg-soft"
				style={{ height: HEIGHT * scale }}
			>
				{/* Being scaled also makes this the page that the banner's fixed position refers to. */}
				<div
					className="relative origin-top-left bg-card"
					style={{
						width,
						height: HEIGHT,
						marginLeft: (room - width * scale) / 2,
						transform: `scale(${scale})`,
					}}
				>
					<div aria-hidden="true" className="grid gap-4 p-6 opacity-55">
						<div className="flex items-center gap-3">
							<span className="size-8 rounded-control bg-line" />
							<span className="h-3 w-24 rounded-full bg-line" />
							<span className="ml-auto h-3 w-32 rounded-full bg-line" />
						</div>
						<span className="mt-6 h-9 w-3/4 rounded-control bg-line" />
						<span className="h-9 w-1/2 rounded-control bg-line" />
						<div className="mt-4 grid grid-cols-3 gap-4">
							{[1, 2, 3, 4, 5, 6].map((n) => (
								<span key={n} className="h-52 rounded-control bg-line" />
							))}
						</div>
					</div>
					<div ref={host} />
				</div>
			</div>
			<p className="mt-2 text-sm text-quiet">
				This is the real banner, so you can try it here. Nothing is saved.
				{mark && " The Vowtro mark comes off with the Enterprise plan."}
			</p>
		</section>
	);
}

function Install({ sites }: { sites: string[] }) {
	return (
		<Card
			title="Put it on your website"
			action={
				<Badge tone={sites.length ? "good" : "warn"}>
					{sites.length ? count(sites.length, "website") : "No website yet"}
				</Badge>
			}
		>
			<div className="grid gap-5">
				<Secret
					label="1. Add this line first inside <head>, on every page."
					value={`<script src="${window.location.origin}/banner.js"></script>`}
				/>
				<Secret
					label="2. Change each script that needs permission. It then waits for a yes."
					value={
						'<script type="text/plain" data-vowtro="analytics" src="https://example.com/analytics.js"></script>'
					}
				/>
				<p className="max-w-prose text-quiet">
					Google tags that use Consent Mode are told the answer by themselves. For a video or a map,
					write <code className="font-mono text-sm">data-src</code> instead of{" "}
					<code className="font-mono text-sm">src</code> and add{" "}
					<code className="font-mono text-sm">data-vowtro</code>. Vowtro cannot hold back a script
					that you have not changed.
				</p>
				<p className="max-w-prose text-quiet">
					The banner speaks the language in your page’s{" "}
					<code className="font-mono text-sm">{"<html lang>"}</code> if you have it under{" "}
					<Link className="text-link underline" to="/languages">
						Languages
					</Link>
					, and visitors can pick another.
				</p>
			</div>
		</Card>
	);
}

function Answers({ banner, counts }: { banner: Banner; counts: Counts }) {
	const share = (n: number) => Math.round((n / Math.max(1, counts.visitors)) * 100);
	const rows = [
		...banner.categories
			.filter((c) => c.key !== "necessary")
			.map((c) => ({ name: `Allowed ${c.name.toLowerCase()}`, n: counts.allowed[c.key] ?? 0 })),
		{ name: "Allowed nothing extra", n: counts.rejected },
	];
	return (
		<Card title="Answers in the last 30 days">
			{counts.visitors ? (
				<dl className="grid gap-3">
					{rows.map((r) => (
						<div key={r.name} className="grid gap-1 sm:grid-cols-[14rem_1fr] sm:items-center">
							<dt>{r.name}</dt>
							<dd className="flex items-center gap-3">
								<span className="h-3 flex-1 overflow-hidden rounded-full bg-soft">
									<span
										className="block h-full rounded-full bg-accent"
										style={{ width: `${share(r.n)}%` }}
									/>
								</span>
								<span className="w-24 text-right tabular-nums">
									{r.n} · {share(r.n)}%
								</span>
							</dd>
						</div>
					))}
				</dl>
			) : (
				<p className="text-quiet">Nobody has answered yet.</p>
			)}
		</Card>
	);
}

const ACTION = {
	accept: "Accepted all",
	reject: "Rejected all",
	choose: "Chose",
	signal: "Marketing taken back by the browser",
};

function Lookup() {
	const [visitor, setVisitor] = useState("");
	const [asked, setAsked] = useState("");
	const list = useLoad<Choice[]>(`/banner/choices?visitor=${encodeURIComponent(asked)}`);
	return (
		<Card title="Proof of each answer">
			<p className="mb-4 max-w-prose text-quiet">
				Each visitor has a random ID in their own browser, under{" "}
				<code className="font-mono text-sm">vowtro-consent</code>. No name, address or page is kept.
			</p>
			<form
				className="flex flex-wrap items-end gap-3"
				onSubmit={(e) => {
					e.preventDefault();
					setAsked(visitor.trim());
				}}
			>
				<div className="w-full max-w-md">
					<Input label="Visitor ID" autoComplete="off" value={visitor} onChange={setVisitor} />
				</div>
				<Button type="submit" look="plain">
					Find
				</Button>
			</form>
			<div className="mt-5">
				<Loaded from={list}>
					{(rows) =>
						rows.length ? (
							<section
								aria-label="Answers"
								// biome-ignore lint/a11y/noNoninteractiveTabindex: a list that scrolls has to be reachable by keyboard
								tabIndex={0}
								className="scroll-area max-h-96 [--edge:1.25rem] sm:[--edge:1.5rem]"
							>
								<ul className="divide-y">
									{rows.map((r) => (
										<li key={`${r.at}${r.visitor}`} className="py-3">
											<p>
												<span className="font-semibold">{ACTION[r.action]}</span>
												{r.action === "choose" && `: ${r.allowed.join(", ")}`} · {time(r.at)}
											</p>
											<p className="text-sm break-all text-quiet">
												{r.site} · banner version {r.version}
												{r.language && `, in ${languageName(r.language, "en")}`}
												{r.signal && ", with an opt-out signal"} ·{" "}
												<span className="font-mono">{r.visitor}</span>
											</p>
										</li>
									))}
								</ul>
							</section>
						) : (
							<p className="text-quiet">
								{asked ? "No answer has this ID." : "Answers appear here as visitors choose."}
							</p>
						)
					}
				</Loaded>
			</div>
		</Card>
	);
}
