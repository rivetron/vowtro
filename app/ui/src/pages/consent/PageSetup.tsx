import { useState } from "react";
import { Link } from "react-router";
import { call, type Purpose, useLoad } from "../../api.ts";
import { languageName } from "../../consent/questions.ts";
import { useCan } from "../../session.ts";
import { Badge, buttonClass, Card, Check, Form, Loaded, Secret } from "../../ui.tsx";

export type PageStatus = {
	page: { open: boolean; purposes: string[] };
	/** The ones people can choose, and those that still lack something. */
	languages: string[];
	unfinished: string[];
	link: string;
	qr: string;
	notice_url: string;
	by_email: boolean;
};

export function PageSetup() {
	const setup = useLoad<PageStatus>("/consent-page");
	const purposes = useLoad<Purpose[]>("/purposes");
	const admin = useCan("admin");
	return (
		<Loaded from={setup}>
			{(s) => (
				<div className="grid gap-5 xl:grid-cols-[minmax(0,1fr)_minmax(0,24rem)] xl:items-start">
					<Loaded from={purposes}>
						{(all) => <Editor status={s} purposes={all} admin={admin} onSaved={setup.reload} />}
					</Loaded>
					<Share s={s} />
				</div>
			)}
		</Loaded>
	);
}

function Editor({
	status,
	purposes,
	admin,
	onSaved,
}: {
	status: PageStatus;
	purposes: Purpose[];
	admin: boolean;
	onSaved: () => Promise<void>;
}) {
	const [page, setPage] = useState(status.page);
	const [done, setDone] = useState(false);
	const set = (next: Partial<typeof page>) => {
		setPage({ ...page, ...next });
		setDone(false);
	};
	return (
		<Card
			title="What people see"
			action={
				<Badge tone={status.page.open ? "good" : "quiet"}>
					{status.page.open ? "Open" : "Closed"}
				</Badge>
			}
		>
			<Form
				submit={done ? "Saved" : "Save"}
				onSubmit={async () => {
					const next = await call<PageStatus>("PUT", "/consent-page", page);
					setPage(next.page);
					await onSaved();
					setDone(true);
				}}
			>
				<fieldset disabled={!admin} className="grid min-w-0 gap-6">
					<Check
						label="Open the page"
						hint={
							status.notice_url
								? "While it is closed, people can still take back what they agreed to."
								: "Publish your privacy notice first. People have to be able to read it before they answer."
						}
						checked={page.open}
						onChange={(open) => set({ open })}
					/>
					<fieldset className="min-w-0">
						<legend className="font-semibold">What do you ask for?</legend>
						<p className="mt-1 max-w-prose text-sm text-quiet">
							People read the name and what it is for, from your{" "}
							<Link className="text-link underline" to="/map">
								data map
							</Link>
							. Each one gets its own tick, and none is ticked for them.
						</p>
						<div className="mt-1 grid">
							{purposes.map((p) => {
								const other = !["", "consent"].includes(p.legal_basis);
								return (
									<Check
										key={p.key}
										label={p.name}
										hint={
											other
												? "You use this for another reason than consent, so asking would mislead people."
												: p.description ||
													"Say in the data map what this is for. People have to read it."
										}
										disabled={other && !page.purposes.includes(p.key)}
										checked={page.purposes.includes(p.key)}
										onChange={(on) =>
											set({
												purposes: on
													? [...page.purposes, p.key]
													: page.purposes.filter((k) => k !== p.key),
											})
										}
									/>
								);
							})}
						</div>
					</fieldset>
					<fieldset className="min-w-0">
						<legend className="font-semibold">Languages</legend>
						<ul className="mt-2 flex flex-wrap gap-2">
							{status.languages.map((c) => (
								<li key={c}>
									<Badge tone="good">{languageName(c, "en")}</Badge>
								</li>
							))}
							{status.unfinished.map((c) => (
								<li key={c}>
									<Badge tone="warn">{languageName(c, "en")}, not finished</Badge>
								</li>
							))}
						</ul>
						<p className="mt-2 max-w-prose text-sm text-quiet">
							Add more, and translate your own texts, under{" "}
							<Link className="text-link underline" to="/languages">
								Languages
							</Link>
							.
						</p>
					</fieldset>
				</fieldset>
			</Form>
		</Card>
	);
}

function Share({ s }: { s: PageStatus }) {
	return (
		<Card title="Share it">
			<div className="grid gap-5">
				{!s.page.open && <p className="text-quiet">These work once the page is open.</p>}
				{!s.by_email && (
					<p className="rounded-control border border-warn/45 px-4 py-3 text-sm">
						People confirm by email, and no mail server is set up. Until then the page can only
						offer WhatsApp.
					</p>
				)}
				<Secret label="The link" value={s.link} />
				<div className="grid justify-items-start gap-3 rounded-box border bg-card p-4">
					<p className="font-semibold">For a counter, a poster or a bill</p>
					<img
						src={s.qr}
						alt="QR code that opens the consent page"
						className="w-40 rounded-control bg-white p-2 [image-rendering:pixelated]"
					/>
					<a className={buttonClass("plain")} href={s.qr} download="consent-page.png">
						Download
					</a>
				</div>
				<Secret
					label="Inside your own form, such as sign-up"
					value={`<script src="${window.location.origin}/consent.js" defer></script>\n<div data-vowtro-consent></div>`}
				/>
				<p className="text-sm text-quiet">
					The form then has a hidden field called <code className="font-mono">vowtro_consent</code>.
					Your server adds the person and sends it to{" "}
					<code className="font-mono break-all">POST /api/v1/consents</code> with an API key.
				</p>
				{s.page.open && (
					<a className={buttonClass("plain")} href="/agree" target="_blank" rel="noreferrer">
						Open the page
					</a>
				)}
			</div>
		</Card>
	);
}
