import { useState } from "react";
import { call, type Purpose, type Subject, useLoad } from "../../api.ts";
import { direction, languageName, type Use } from "../../consent/questions.ts";
import { useCan } from "../../session.ts";
import { Table } from "../../table.tsx";
import { Badge, Button, Card, Choices, Dialog, Empty, Form, Input, Loaded } from "../../ui.tsx";
import { day, SOURCE, time } from "../../words.ts";
import { PersonFields } from "../Requests.tsx";
import { ImportList } from "./ImportList.tsx";

type Consent = {
	id: string;
	person: string;
	purpose_name: string;
	notice_version: string;
	source: string;
	granted_at: string;
	withdrawn_at: string | null;
	channel: string;
	confirmed: string;
	language: string;
	proven: boolean;
	notice_sent_at: string | null;
};
type Proof = Consent & {
	shown: {
		title: string;
		intro: string;
		free: string;
		adult: string;
		uses: Use[];
		notice_url: string;
		notice: number;
	} | null;
	hash: string;
};

const clean = (s: Subject) => Object.fromEntries(Object.entries(s).filter(([, v]) => v));

export function Records() {
	const list = useLoad<Consent[]>("/consents", 10000);
	const purposes = useLoad<Purpose[]>("/purposes");
	const can = useCan("approver");
	const [open, setOpen] = useState<"" | "record" | "import">("");
	const [subject, setSubject] = useState<Subject>({});
	const [found, setFound] = useState<Consent[] | null>(null);
	return (
		<div className="grid gap-5">
			{can && (
				<Card
					title="Look someone up"
					action={
						<div className="flex flex-wrap gap-2">
							<Button look="plain" onClick={() => setOpen("import")}>
								Import a list
							</Button>
							<Button look="plain" onClick={() => setOpen("record")}>
								Record consent
							</Button>
						</div>
					}
				>
					<Form
						submit="Look up"
						onSubmit={async () =>
							setFound(await call<Consent[]>("POST", "/consents/lookup", clean(subject)))
						}
						extra={
							found && (
								<Button look="text" onClick={() => setFound(null)}>
									Show everyone
								</Button>
							)
						}
					>
						<PersonFields value={subject} onChange={setSubject} />
					</Form>
				</Card>
			)}
			{found ? (
				<History rows={found} />
			) : (
				<Loaded from={list}>{(rows) => <History rows={rows} />}</Loaded>
			)}
			{open === "record" && (
				<Record
					purposes={purposes.data ?? []}
					onClose={() => setOpen("")}
					onDone={() => {
						setOpen("");
						list.reload();
					}}
				/>
			)}
			{open === "import" && <ImportList onClose={() => setOpen("")} onDone={list.reload} />}
		</div>
	);
}

function History({ rows }: { rows: Consent[] }) {
	const [proof, setProof] = useState("");
	return (
		<>
			<Table
				name="consent records"
				rows={rows}
				text={(c) =>
					`${c.person} ${c.purpose_name} ${c.source} ${SOURCE[c.channel] ?? ""} ${c.notice_version}`
				}
				filters={{
					Active: (c) => !c.withdrawn_at,
					"No proof": (c) => !c.withdrawn_at && !c.proven,
					Withdrawn: (c) => !!c.withdrawn_at,
				}}
				empty={
					<Empty title="No consent recorded">
						Open your consent page, ask people by email, import an older list, or let your website
						send it through the API.
					</Empty>
				}
				columns={[
					{
						label: "Person",
						sort: (c) => c.person,
						cell: (c) => (
							<>
								<span className="block font-semibold">{c.person}</span>
								<span className="text-sm text-quiet md:hidden">
									{c.purpose_name}, {day(c.granted_at)}
								</span>
							</>
						),
					},
					{
						label: "Agreed to",
						wide: true,
						sort: (c) => c.purpose_name,
						cell: (c) => c.purpose_name,
					},
					{
						label: "When",
						wide: true,
						className: "text-quiet",
						sort: (c) => c.granted_at,
						cell: (c) => (
							<>
								{time(c.granted_at)}
								{c.withdrawn_at && (
									<span className="block text-sm">Took it back {time(c.withdrawn_at)}</span>
								)}
							</>
						),
					},
					{
						label: "How",
						wide: true,
						className: "text-quiet",
						sort: (c) => SOURCE[c.channel] ?? c.source,
						cell: (c) => SOURCE[c.channel] ?? c.source,
					},
					{
						label: "Status",
						className: "max-md:text-right",
						sort: (c) => (c.withdrawn_at ? 1 : 0),
						cell: (c) =>
							c.withdrawn_at ? (
								<Badge tone="quiet">Withdrawn</Badge>
							) : c.proven ? (
								<Badge tone="good">Active</Badge>
							) : (
								<Badge tone="warn">No proof</Badge>
							),
					},
				]}
				start={["When", true]}
				menu={(c) => (
					<Button
						look="quiet"
						aria-label={`Proof for ${c.person}, ${c.purpose_name}`}
						onClick={() => setProof(c.id)}
					>
						Proof
					</Button>
				)}
			/>
			{proof && <ProofOf id={proof} onClose={() => setProof("")} />}
		</>
	);
}

/** Everything the company can show for one consent, with the words as the person read them. */
function ProofOf({ id, onClose }: { id: string; onClose: () => void }) {
	const proof = useLoad<Proof>(`/consents/${id}/proof`);
	return (
		<Dialog title="Proof of consent" onClose={onClose}>
			<Loaded from={proof}>
				{(p) => (
					<div className="grid gap-6">
						<dl className="grid gap-x-6 gap-y-3 sm:grid-cols-[10rem_1fr]">
							{[
								["Person", p.person],
								["Agreed to", p.purpose_name],
								["When", time(p.granted_at)],
								["Took it back", p.withdrawn_at && time(p.withdrawn_at)],
								["How it came in", SOURCE[p.channel]],
								["How we know it was them", p.confirmed],
								["Recorded by", p.source],
								[
									"Privacy notice",
									p.shown?.notice ? `Version ${p.shown.notice}` : p.notice_version,
								],
								["Notice sent later", p.notice_sent_at && time(p.notice_sent_at)],
								["Fingerprint of the words", p.hash],
							].map(
								([name, value]) =>
									value && (
										<div key={name} className="contents">
											<dt className="text-quiet max-sm:-mb-2">{name}</dt>
											<dd className="break-words">{value}</dd>
										</div>
									)
							)}
						</dl>
						{p.shown ? (
							<section
								aria-label="What they read"
								// biome-ignore lint/a11y/noNoninteractiveTabindex: a dialog that scrolls has to be reachable by keyboard
								tabIndex={0}
							>
								<h3 className="mb-2 font-semibold">
									What they read, in {languageName(p.language, "en")}
								</h3>
								<div
									lang={p.language}
									dir={direction(p.language)}
									className="grid gap-3 rounded-box border bg-card p-4"
								>
									<p className="font-semibold">{p.shown.title}</p>
									<p>{p.shown.intro}</p>
									<ul className="grid list-disc gap-1.5 ps-5">
										{p.shown.uses.map((u) => (
											<li key={u.key}>
												<strong>{u.name}</strong>: {u.description}
											</li>
										))}
									</ul>
									<p>{p.shown.free}</p>
									<p>{p.shown.adult}</p>
								</div>
							</section>
						) : (
							<p className="text-quiet">
								{p.proven
									? "The words were shown by your own website, so keep a copy of that page with its version."
									: "There is nothing to show for this consent. Ask the person again, or send them the privacy notice."}
							</p>
						)}
					</div>
				)}
			</Loaded>
		</Dialog>
	);
}

function Record({
	purposes,
	onClose,
	onDone,
}: {
	purposes: Purpose[];
	onClose: () => void;
	onDone: () => void;
}) {
	const [subject, setSubject] = useState<Subject>({});
	const [chosen, setChosen] = useState<string[]>([]);
	const [version, setVersion] = useState("");
	return (
		<Dialog title="Record consent" onClose={onClose}>
			<Form
				submit="Record"
				onSubmit={async () => {
					await call("POST", "/consents", {
						subject: clean(subject),
						purposes: chosen,
						notice_version: version,
					});
					onDone();
				}}
			>
				<PersonFields value={subject} onChange={setSubject} />
				<Choices
					legend="What did they agree to?"
					required
					options={Object.fromEntries(purposes.map((p) => [p.key, p.name]))}
					value={chosen}
					onChange={setChosen}
				/>
				<Input
					label="Which version of your notice did they see?"
					placeholder="2026-12"
					required
					value={version}
					onChange={setVersion}
				/>
			</Form>
		</Dialog>
	);
}
