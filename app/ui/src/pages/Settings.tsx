import { type CSSProperties, useState } from "react";
import { useSearchParams } from "react-router";
import { call, type Role, type User, useLoad } from "../api.ts";
import { useCan, useSession } from "../session.ts";
import { LookPicker } from "../shell/Sidebar.tsx";
import { colorsFrom, contrast, PRESETS, staffTheme, type Theme, themeVars } from "../theme.ts";
import {
	Badge,
	BrandMark,
	Button,
	Card,
	Check,
	Choices,
	Confirm,
	cx,
	Dialog,
	Empty,
	Fold,
	Form,
	Input,
	Loaded,
	Page,
	Problem,
	Secret,
	Segments,
	Select,
	TextArea,
	useAction,
	useGlide,
} from "../ui.tsx";
import { day, time } from "../words.ts";
import { AssistantSetup } from "./AssistantSetup.tsx";
import { Backups } from "./Backups.tsx";
import { Emails } from "./Emails.tsx";
import { TeamTools, Webhooks } from "./Endpoints.tsx";
import { PanelSetup } from "./PanelSetup.tsx";
import { SignOn } from "./SignOn.tsx";
import { TwoStep } from "./TwoStep.tsx";

const TABS = {
	look: "Appearance",
	plan: "Plan",
	modules: "Modules",
	team: "Team",
	signon: "Sign-in",
	email: "Email",
	keys: "API keys",
	tools: "Team tools",
	webhooks: "Webhooks",
	platform: "Your platform",
	assistant: "AI assistant",
	usage: "Usage",
	backup: "Backups",
	account: "Your account",
};
type Tab = keyof typeof TABS;

export function Settings() {
	const admin = useCan("admin");
	const { version } = useSession();
	const [params, setParams] = useSearchParams();
	const tabs = Object.entries(TABS).filter(([k]) => admin || k === "account") as [Tab, string][];
	const tab = tabs.find(([k]) => k === params.get("tab"))?.[0] ?? (tabs[0] as [Tab, string])[0];
	const parts = {
		look: Look,
		plan: PlanTab,
		modules: Modules,
		team: Team,
		signon: SignOn,
		email: Emails,
		keys: Keys,
		tools: TeamTools,
		webhooks: Webhooks,
		platform: PanelSetup,
		assistant: AssistantSetup,
		usage: Usage,
		backup: Backups,
		account: Account,
	};
	const Part = parts[tab];
	const nav = useGlide<HTMLElement>(tab);
	return (
		<Page title="Settings">
			<div className="grid items-start gap-x-8 gap-y-5 lg:grid-cols-[11rem_minmax(0,1fr)]">
				<nav
					ref={nav}
					aria-label="Settings"
					className="glide [--glide-radius:var(--radius-control)] flex flex-wrap gap-1 max-lg:border-b max-lg:pb-3 lg:sticky lg:top-6 lg:grid"
				>
					{tabs.map(([k, label]) => (
						<button
							key={k}
							type="button"
							aria-current={k === tab ? "page" : undefined}
							onClick={() => setParams({ tab: k })}
							className={cx(
								"min-h-9 rounded-control px-3 text-left font-semibold transition-colors duration-300 pointer-coarse:min-h-12",
								k === tab ? "bg-ink text-paper" : "text-ink/80 hover:bg-soft hover:text-ink"
							)}
						>
							{label}
						</button>
					))}
				</nav>
				<div key={tab} className="page-in grid min-w-0 grid-cols-1 gap-5">
					<Part />
					<p className="text-sm text-quiet">
						<span className="font-mono">VTO-02</span> · Vowtro {version}
					</p>
				</div>
			</div>
		</Page>
	);
}

const FONTS = {
	brand: "Manrope and DM Sans",
	system: "The visitor’s own system font",
	serif: "Serif headings",
};

function Look() {
	const { theme, refresh } = useSession();
	const [t, setT] = useState(theme);
	const [saved, setSaved] = useState(false);
	const [logoError, setLogoError] = useState("");
	const dark = contrast(t.paper, "#ffffff") > contrast(t.paper, "#000000");
	const set = (next: Partial<Theme>) => {
		setT({ ...t, ...next });
		setSaved(false);
	};
	const pick = (file?: File) => {
		if (!file) return;
		if (file.size > 200_000) return setLogoError("The logo must be under 200 KB.");
		const reader = new FileReader();
		reader.onload = () => {
			set({ logo: String(reader.result) });
			setLogoError("");
		};
		reader.readAsDataURL(file);
	};
	return (
		<div className="grid gap-5 min-[78rem]:grid-cols-[minmax(0,1fr)_22rem] min-[78rem]:items-start">
			<Form
				stay="paper"
				submit={saved ? "Saved" : "Save"}
				onSubmit={async () => {
					await call("PUT", "/theme", t);
					await refresh();
					setSaved(true);
				}}
			>
				<Card title="Your company">
					<div className="grid gap-5 sm:grid-cols-2">
						<Input
							label="Company name"
							required
							maxLength={60}
							value={t.name}
							onChange={(name) => set({ name })}
						/>
						<div className="grid content-start gap-1.5">
							<label htmlFor="logo" className="font-semibold">
								Logo
							</label>
							<input
								id="logo"
								type="file"
								accept="image/png,image/jpeg,image/webp,image/svg+xml"
								className="field file:mr-3 file:font-semibold"
								onChange={(e) => pick(e.target.files?.[0])}
							/>
							{t.logo && (
								<Button
									look="text"
									className="justify-self-start"
									onClick={() => set({ logo: "" })}
								>
									Remove logo
								</Button>
							)}
							<Problem text={logoError} />
						</div>
					</div>
				</Card>
				<Card title="Theme">
					<p className="mb-4 max-w-prose text-quiet">
						Your customers see it on the request form, the cookie banner and the privacy notice. In
						here only your logo and brand colour are used, and each person picks light or dark.
					</p>
					<fieldset>
						<legend className="mb-2 font-semibold">Start from a ready one</legend>
						<div className="grid grid-cols-2 gap-2.5 sm:grid-cols-3">
							{Object.entries(PRESETS).map(([name, p]) => (
								<PresetCard
									key={name}
									name={name}
									theme={{ ...t, ...p }}
									chosen={(Object.keys(p) as (keyof typeof p)[]).every((k) => p[k] === t[k])}
									onChoose={() => set(p)}
								/>
							))}
						</div>
					</fieldset>
					<div className="mt-5 grid gap-2 border-t pt-5">
						<label htmlFor="brand" className="font-semibold">
							Or start from your brand colour
						</label>
						<div className="flex flex-wrap items-center gap-3">
							<input
								id="brand"
								type="color"
								aria-describedby="brand-hint"
								className="field h-10.5 w-18! p-1!"
								value={t.accent}
								onChange={(e) => set(colorsFrom(e.target.value, dark))}
							/>
							<Segments
								label="Background for your customers"
								value={dark ? "dark" : "light"}
								options={{ light: "On light", dark: "On dark" }}
								onChange={(v) => set(colorsFrom(t.accent, v === "dark"))}
							/>
						</div>
						<p id="brand-hint" className="text-sm text-quiet">
							Vowtro picks a background and a text colour that go with it and stay readable.
						</p>
					</div>
					<Fold
						className="mt-4 border-t pt-3"
						summary={<span className="font-semibold">Set each part yourself</span>}
					>
						<div className="mt-4 grid gap-5">
							<div className="grid gap-4 sm:grid-cols-3">
								{(["accent", "ink", "paper"] as const).map((k) => (
									<Input
										key={k}
										label={{ accent: "Accent", ink: "Text", paper: "Background" }[k]}
										type="color"
										className="field h-12 p-1.5"
										value={t[k]}
										onChange={(v) => set({ [k]: v })}
									/>
								))}
							</div>
							<div className="grid gap-5 sm:grid-cols-2">
								<Select
									label="Font"
									value={t.font}
									onChange={(font) => set({ font: font as Theme["font"] })}
									options={FONTS}
								/>
								<Input
									label="Corner roundness"
									type="range"
									min={0}
									max={32}
									className="h-10 w-full accent-(--vt-link)"
									value={t.radius}
									onChange={(v) => set({ radius: Number(v) })}
								/>
							</div>
						</div>
					</Fold>
					{contrast(t.ink, t.paper) < 7 && (
						<p className="mt-4 text-sm text-warn">
							This text colour is hard to read on this background, so black or white is used
							instead.
						</p>
					)}
				</Card>
				<Card title="What the request form says">
					<div className="grid gap-5">
						<TextArea
							label="Introduction on the request form"
							maxLength={500}
							value={t.form_intro}
							onChange={(form_intro) => set({ form_intro })}
						/>
						<div className="grid gap-5 sm:grid-cols-2">
							<Input
								label="Privacy notice"
								hint="Leave it empty to use the one written here."
								type="url"
								placeholder="https://example.com/privacy"
								value={t.privacy_url}
								onChange={(privacy_url) => set({ privacy_url })}
							/>
							<Input
								label="Contact for questions"
								placeholder="privacy@example.com"
								value={t.contact}
								onChange={(contact) => set({ contact })}
							/>
						</div>
					</div>
				</Card>
			</Form>
			<Previews t={t} />
		</div>
	);
}

function PresetCard({
	name,
	theme,
	chosen,
	onChoose,
}: {
	name: string;
	theme: Theme;
	chosen: boolean;
	onChoose: () => void;
}) {
	return (
		<button
			type="button"
			aria-pressed={chosen}
			onClick={onChoose}
			className={cx(
				"overflow-hidden rounded-control border text-left transition hover:border-ink/50",
				chosen && "border-link outline-2 outline-link"
			)}
		>
			<span
				aria-hidden="true"
				className="flex h-16 items-end gap-2 bg-paper p-3"
				style={themeVars(theme) as CSSProperties}
			>
				<span className="font-display text-2xl leading-none font-extrabold text-ink">Aa</span>
				<span className="mb-0.5 ml-auto h-5 w-10 rounded-button bg-accent" />
			</span>
			<span className="block border-t bg-card px-3 py-2 font-semibold">{name}</span>
		</button>
	);
}

type View = "form" | "light" | "dark";

/** The theme as it is being edited, before anyone else sees it. */
function Previews({ t }: { t: Theme }) {
	const [view, setView] = useState<View>("form");
	const shown = view === "form" ? t : staffTheme(t, view === "dark");
	return (
		<section aria-label="Preview" className="grid gap-3 min-[78rem]:sticky min-[78rem]:top-6">
			<Segments
				label="Preview of"
				value={view}
				onChange={setView}
				options={{ form: "Customers", light: "Staff, light", dark: "Staff, dark" }}
			/>
			<div
				className="overflow-hidden rounded-box border bg-paper font-sans text-ink"
				style={
					{
						...themeVars(shown),
						...(view !== "form" && { "--vt-button": "99px" }),
					} as CSSProperties
				}
			>
				{view === "form" ? (
					<div className="page-in p-6">
						<div className="flex items-center gap-3">
							<BrandMark logo={t.logo} name={t.name || "?"} />
							<span className="font-display text-xl font-extrabold">{t.name}</span>
						</div>
						<p className="mt-6 font-display text-3xl font-extrabold tracking-tight">
							Your data, your choice
						</p>
						<p className="mt-2 text-quiet">{t.form_intro}</p>
						<div className="mt-5 rounded-box border bg-card p-4">
							<p className="font-semibold text-link">Delete my data</p>
							<p className="mt-4 rounded-button bg-accent px-4 py-2.5 text-center font-semibold text-on-accent">
								Send request
							</p>
						</div>
					</div>
				) : (
					<div key={view} className="page-in grid grid-cols-[6.5rem_minmax(0,1fr)]">
						<div className="grid content-start gap-1 border-r bg-card p-2.5 text-sm font-semibold">
							<BrandMark logo={t.logo} name={t.name || "?"} className="mb-2 size-7" />
							<span className="rounded-control bg-ink px-2 py-1 text-paper">Overview</span>
							<span className="px-2 py-1">Requests</span>
							<span className="px-2 py-1">Data map</span>
						</div>
						<div className="p-4">
							<p className="font-display text-xl font-extrabold tracking-tight">
								What needs you today
							</p>
							<p className="mt-3 font-pixel text-4xl text-link">3</p>
							<p className="text-sm text-quiet">waiting for you</p>
							<p className="mt-4 rounded-box border bg-card p-3 text-sm font-semibold">
								Deletion for a***@example.com
							</p>
							<p className="mt-3 w-fit rounded-button bg-accent px-4 py-2 text-sm font-semibold text-on-accent">
								New request
							</p>
						</div>
					</div>
				)}
			</div>
		</section>
	);
}

type Plan = {
	key: string;
	name: string;
	consent_mark: boolean;
	mark: boolean;
	sites: number;
	panel: boolean;
	tools: boolean;
};
type PlanStatus = {
	plan: Plan;
	company: string;
	expires: string | null;
	expired: boolean;
	plans: Plan[];
	/** Bought on top of the plan, and already counted in it. */
	add_ons: { tools: boolean; sites: number };
	/** A licence key works only on the installation with this code. */
	install: string;
};

function PlanTab() {
	const status = useLoad<PlanStatus>("/plan");
	const { refresh, edition } = useSession();
	const [licence, setLicence] = useState("");
	const save = async (key: string) => {
		await call("PUT", "/plan", { licence: key });
		setLicence("");
		await Promise.all([status.reload(), refresh()]);
	};
	return (
		<Loaded from={status}>
			{({ plan, plans, add_ons, company, expires, expired, install }) => (
				<>
					<Card title={`You are on the ${plan.name} plan`}>
						{expires && (
							<p className={`mb-4 max-w-prose ${expired ? "text-warn" : "text-quiet"}`}>
								{expired
									? `The licence for ${company} ended on ${day(expires)}. Requests, deletions and evidence keep working. Two weeks after that date what the plan added stops, and the Vowtro mark is back on every public page.`
									: `Licensed to ${company} until ${day(expires)}.`}
							</p>
						)}
						{/* biome-ignore lint/a11y/noNoninteractiveTabindex: it scrolls sideways on a phone, also by keyboard */}
						<section className="overflow-x-auto" aria-label="Plans side by side" tabIndex={0}>
							<table className="w-full min-w-[40rem] text-left">
								<thead>
									<tr className="border-b text-sm text-quiet">
										<th className="py-2 pr-4">Plan</th>
										<th className="py-2 pr-4">Our name on banner and consent</th>
										<th className="py-2 pr-4">On form and notice</th>
										<th className="py-2 pr-4">Websites</th>
										<th className="py-2 pr-4">Inside your own platform</th>
										<th className="py-2">Slack, Teams and more</th>
									</tr>
								</thead>
								<tbody className="divide-y">
									{plans.map((p) => (
										<tr key={p.key}>
											<th scope="row" className="py-3 pr-4">
												{p.name} {p.key === plan.key && <Badge tone="accent">Yours</Badge>}
											</th>
											<td className="py-3 pr-4">{p.consent_mark ? "Shown" : "Removed"}</td>
											<td className="py-3 pr-4">{p.mark ? "Shown" : "Removed"}</td>
											<td className="py-3 pr-4">{p.sites || "No limit"}</td>
											<td className="py-3 pr-4">{p.panel ? "Yes" : "No"}</td>
											<td className="py-3">
												{p.tools ? "Yes" : p.key === "starter" ? "Add-on" : "No"}
											</td>
										</tr>
									))}
								</tbody>
							</table>
						</section>
						{(add_ons.tools || add_ons.sites > 0) && (
							<p className="mt-4 max-w-prose">
								Your add-ons:{" "}
								{[
									add_ons.tools && "team tools",
									add_ons.sites > 0 &&
										`${add_ons.sites} more ${add_ons.sites === 1 ? "website" : "websites"}, so ${plan.sites} in all`,
								]
									.filter(Boolean)
									.join(" and ")}
								.
							</p>
						)}
						<p className="mt-4 max-w-prose text-sm text-quiet">
							Starter has two add-ons: team tools such as Slack, and more websites. We put them in
							your licence key.
						</p>
						<p className="mt-2 max-w-prose text-sm text-quiet">
							Our name is the line “Protected by Vowtro”. The first column is your cookie banner and
							consent pages, the second your request form and privacy notice. Websites are the ones
							that can show your cookie banner. Every plan has the whole data map, every request,
							all the evidence and sign-in with your company’s account. No system is ever left out
							because of a price.
						</p>
					</Card>
					{edition === "community" ? (
						<Card title="Community edition">
							<p className="max-w-prose">
								This is the free software edition of Vowtro. It has no paid parts inside, so it
								takes no licence key. The other plans come with the commercial edition: another
								image, on the same database.
							</p>
						</Card>
					) : (
						<Card title="Licence key">
							<div className="mb-5">
								<Secret
									label="Your installation code. We need it to make your key, and the key works nowhere else."
									value={install}
								/>
							</div>
							<Form
								submit="Use this key"
								onSubmit={() => save(licence.trim())}
								extra={
									expires && (
										<Confirm
											question="Go back to the Free plan? The Vowtro mark is then on every public page."
											onYes={() => save("")}
										>
											Remove key
										</Confirm>
									)
								}
							>
								<Input
									label="Key"
									hint="It is checked here. Nothing is sent to us."
									placeholder="vtl_…"
									autoComplete="off"
									required
									value={licence}
									onChange={setLicence}
								/>
							</Form>
						</Card>
					)}
					<p className="text-sm text-quiet">
						<a
							className="text-link underline underline-offset-4"
							href="/about"
							target="_blank"
							rel="noreferrer"
						>
							Licence, source and software by others
						</a>
					</p>
				</>
			)}
		</Loaded>
	);
}

type Module = {
	code: string;
	key: string;
	name: string;
	description: string;
	enabled: boolean;
	/** Not in the plan. */
	locked: boolean;
};

function Modules() {
	const list = useLoad<Module[]>("/modules");
	const { refresh } = useSession();
	const { busy, error, run } = useAction();
	return (
		<Card title="Use only what you need">
			<Problem text={error} />
			<Loaded from={list}>
				{(rows) => (
					<div className="divide-y">
						{rows.map((m) => (
							<Check
								key={m.key}
								label={
									<>
										{m.name}{" "}
										<span className="font-mono text-sm font-normal text-quiet">{m.code}</span>{" "}
										{m.locked && <Badge tone="quiet">With Growth and Enterprise</Badge>}
									</>
								}
								hint={m.description}
								checked={m.enabled}
								disabled={busy || m.locked}
								onChange={(enabled) =>
									run(async () => {
										await call("PUT", `/modules/${m.key}`, { enabled });
										await Promise.all([list.reload(), refresh()]);
									})
								}
							/>
						))}
					</div>
				)}
			</Loaded>
			<p className="mt-4 text-sm text-quiet">
				Requests, the data map and evidence are always on. Switching a module off hides it and keeps
				its data.
			</p>
		</Card>
	);
}

const ROLES: Record<Role, string> = {
	viewer: "Viewer: can look",
	approver: "Approver: can approve deletions",
	admin: "Admin: can change everything",
};

function Team() {
	const list = useLoad<User[]>("/users");
	const { user, sso } = useSession();
	const { busy, error, run } = useAction();
	const [adding, setAdding] = useState(false);
	const [changing, setChanging] = useState("");
	const change = (u: User, next: Partial<User>) =>
		run(async () => {
			setChanging(u.id);
			await call("PUT", `/users/${u.id}`, {
				role: next.role ?? u.role,
				disabled: next.disabled ?? u.disabled,
			});
			await list.reload();
		});
	return (
		<Card title="Team" action={<Button onClick={() => setAdding(true)}>Add person</Button>}>
			<Problem text={error} />
			<Loaded from={list}>
				{(rows) => (
					<ul className="divide-y">
						{rows.map((u) => (
							<li key={u.id} className="grid gap-3 py-4 sm:grid-cols-[1fr_auto] sm:items-center">
								<div className="min-w-0">
									<p className="font-semibold">
										{u.name} {u.disabled && <Badge tone="quiet">Disabled</Badge>}{" "}
										{u.two_step && <Badge tone="good">Two-step on</Badge>}{" "}
										{sso && u.sso && <Badge tone="quiet">{sso.name}</Badge>}
									</p>
									<p className="truncate text-sm text-quiet">{u.email}</p>
								</div>
								{u.id === user.id ? (
									<Badge tone="accent">You</Badge>
								) : (
									<div className="flex flex-wrap gap-2">
										{u.two_step && (
											<Confirm
												question={`Reset two-step sign-in for ${u.name}? They are signed out, and only need their password until they set it up again.`}
												onYes={async () => {
													await call("DELETE", `/users/${u.id}/two-step`);
													await list.reload();
												}}
											>
												Reset two-step
											</Confirm>
										)}
										{sso && u.sso && (
											<Confirm
												question={`Let another ${sso.name} account sign in as ${u.name}? Do this when ${u.email} has moved to a new account. The next one with this address is tied to them.`}
												onYes={async () => {
													await call("DELETE", `/users/${u.id}/sso`);
													await list.reload();
												}}
											>
												Allow a new account
											</Confirm>
										)}
										<select
											aria-label={`Role of ${u.name}`}
											className="field w-auto"
											value={u.role}
											disabled={busy}
											onChange={(e) => change(u, { role: e.target.value as Role })}
										>
											{Object.entries(ROLES).map(([k, v]) => (
												<option key={k} value={k}>
													{v}
												</option>
											))}
										</select>
										<Button
											look="plain"
											busy={busy && changing === u.id}
											onClick={() => change(u, { disabled: !u.disabled })}
										>
											{u.disabled ? "Enable" : "Disable"}
										</Button>
									</div>
								)}
							</li>
						))}
					</ul>
				)}
			</Loaded>
			{adding && (
				<AddPerson
					onClose={() => setAdding(false)}
					onDone={() => {
						setAdding(false);
						list.reload();
					}}
				/>
			)}
		</Card>
	);
}

function AddPerson({ onClose, onDone }: { onClose: () => void; onDone: () => void }) {
	const { sso } = useSession();
	const [u, setU] = useState({ name: "", email: "", role: "approver", password: "" });
	const set = (next: Partial<typeof u>) => setU({ ...u, ...next });
	return (
		<Dialog title="Add a person" onClose={onClose}>
			<Form
				submit="Add"
				onSubmit={async () => {
					await call("POST", "/users", u);
					onDone();
				}}
			>
				<Input
					label="Name"
					autoComplete="off"
					required
					value={u.name}
					onChange={(name) => set({ name })}
				/>
				<Input
					label="Email address"
					type="email"
					autoComplete="off"
					required
					value={u.email}
					onChange={(email) => set({ email })}
				/>
				<Select label="Role" value={u.role} onChange={(role) => set({ role })} options={ROLES} />
				<Input
					label={sso ? "First password, if they need one" : "First password"}
					hint={
						sso
							? `They can sign in with ${sso.name} without one. At least 12 characters.`
							: "At least 12 characters. Share it privately and ask them to change it."
					}
					type="password"
					autoComplete="new-password"
					minLength={12}
					required={!sso}
					value={u.password}
					onChange={(password) => set({ password })}
				/>
			</Form>
		</Dialog>
	);
}

type Key = {
	id: string;
	name: string;
	hint: string;
	scopes: string[];
	created_at: string;
	last_used_at: string | null;
	revoked_at: string | null;
};
const SCOPES: Record<string, string> = {
	"consent:write": "Record and look up consent",
	"requests:write": "Open requests",
	"requests:read": "Follow requests",
	"restores:write": "Report restores",
	"steps:confirm": "Confirm steps that your own service did",
	"flags:read": "Read feature flags",
	"ai:read": "AI assistant (read only)",
	"panel:open": "Open the panel in your platform",
};

function Keys() {
	const list = useLoad<{ keys: Key[] }>("/keys");
	const [adding, setAdding] = useState(false);
	const [name, setName] = useState("");
	const [scopes, setScopes] = useState<string[]>([]);
	const [secret, setSecret] = useState("");
	const close = () => {
		setAdding(false);
		setSecret("");
		setName("");
		setScopes([]);
	};
	return (
		<Card title="API keys" action={<Button onClick={() => setAdding(true)}>New key</Button>}>
			<p className="mb-3 max-w-prose text-quiet">
				Your own systems use these. No key can approve a deletion.{" "}
				<a
					className="text-link underline"
					href="/api/v1/openapi.json"
					target="_blank"
					rel="noreferrer"
				>
					What a key can do
				</a>
				, for Postman and similar tools.
			</p>
			<Loaded from={list}>
				{({ keys }) =>
					keys.length ? (
						<ul className="divide-y">
							{keys.map((k) => (
								<li key={k.id} className="flex flex-wrap items-center justify-between gap-3 py-3">
									<div>
										<p className="font-semibold">
											{k.name}{" "}
											<span className="font-mono text-sm font-normal text-quiet">{k.hint}</span>
										</p>
										<p className="text-sm text-quiet">
											{k.scopes.map((s) => SCOPES[s] ?? s).join(", ")} ·{" "}
											{k.last_used_at ? `used ${time(k.last_used_at)}` : "never used"}
										</p>
									</div>
									{k.revoked_at ? (
										<Badge tone="quiet">Revoked {day(k.revoked_at)}</Badge>
									) : (
										<Confirm
											question={`Revoke ${k.name}? Anything using it stops working.`}
											onYes={async () => {
												await call("DELETE", `/keys/${k.id}`);
												await list.reload();
											}}
										>
											Revoke
										</Confirm>
									)}
								</li>
							))}
						</ul>
					) : (
						<Empty title="No keys yet" />
					)
				}
			</Loaded>
			{adding && (
				<Dialog title="New API key" onClose={close}>
					{secret ? (
						<Secret label="Copy this key now. It is not shown again." value={secret} />
					) : (
						<Form
							submit="Create key"
							onSubmit={async () => {
								setSecret(
									(await call<{ secret: string }>("POST", "/keys", { name, scopes })).secret
								);
								await list.reload();
							}}
						>
							<Input
								label="What uses it?"
								placeholder="Website"
								required
								value={name}
								onChange={setName}
							/>
							<Choices
								legend="What may it do?"
								required
								options={SCOPES}
								value={scopes}
								onChange={setScopes}
							/>
						</Form>
					)}
				</Dialog>
			)}
		</Card>
	);
}

const SINK: Record<string, string> = {
	local: "They stay in this database.",
	webhook: "They are sent to your webhook.",
	bigquery: "They are sent to BigQuery.",
};

function Usage() {
	const u = useLoad<{
		sink: string;
		unsent: number;
		counts: { day: string; name: string; count: number }[];
	}>("/usage", 10000);
	const { modules } = useSession();
	if (!modules.usage)
		return (
			<Empty title="Usage analytics is off">
				Switch it on under Modules to count actions such as pages opened and requests finished. It
				never includes personal data.
			</Empty>
		);
	return (
		<Loaded from={u}>
			{(d) => {
				const names = [...new Set(d.counts.map((c) => c.name))].sort();
				const total = (n: string) =>
					d.counts.filter((c) => c.name === n).reduce((a, c) => a + c.count, 0);
				const max = Math.max(1, ...names.map(total));
				return (
					<Card title="Last 30 days">
						<p className="mb-5 text-quiet">
							{SINK[d.sink]}
							{d.sink !== "local" && ` ${d.unsent} waiting to be sent.`}
						</p>
						{names.length ? (
							<table className="w-full text-left">
								<thead className="sr-only">
									<tr>
										<th scope="col">Action</th>
										<th scope="col">Times</th>
									</tr>
								</thead>
								<tbody>
									{names.map((n) => (
										<tr key={n}>
											<th scope="row" className="w-48 py-1.5 pr-3 font-normal">
												{n.replaceAll("_", " ")}
											</th>
											<td className="py-1.5">
												<div className="flex items-center gap-2">
													<div
														className="h-5 min-w-0.5 rounded-r bg-accent"
														style={{ width: `${(total(n) / max) * 80}%` }}
													/>
													<span className="tabular-nums">{total(n)}</span>
												</div>
											</td>
										</tr>
									))}
								</tbody>
							</table>
						) : (
							<p>Nothing counted yet.</p>
						)}
					</Card>
				);
			}}
		</Loaded>
	);
}

function Account() {
	const { user, refresh, two_step_needed } = useSession();
	const [current, setCurrent] = useState("");
	const [next, setNext] = useState("");
	const [done, setDone] = useState(false);
	return (
		<>
			<Card title="Light or dark">
				<p className="mb-3 text-quiet">Only for you, in this browser.</p>
				<LookPicker />
			</Card>
			<TwoStep needed={two_step_needed} user={user} refresh={refresh} />
			<Card title={user.has_password ? "Change your password" : "Choose a password"}>
				{!user.has_password && (
					<p className="mb-4 max-w-prose text-quiet">
						You sign in with your company’s account, so you do not need one. With a password you can
						also get in when that does not work.
					</p>
				)}
				<Form
					submit={user.has_password ? "Change password" : "Save password"}
					onSubmit={async () => {
						await call("POST", "/password", { current, next });
						await refresh();
						setDone(true);
						setCurrent("");
						setNext("");
					}}
				>
					{!user.by_sso && (
						<Input
							label="Current password"
							type="password"
							autoComplete="current-password"
							required
							value={current}
							onChange={setCurrent}
						/>
					)}
					<Input
						label="New password"
						hint="At least 12 characters. Your other devices are signed out."
						type="password"
						autoComplete="new-password"
						minLength={12}
						required
						value={next}
						onChange={setNext}
					/>
					<p role="status">{done && "Your password is changed."}</p>
				</Form>
			</Card>
		</>
	);
}
