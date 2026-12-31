import { useState } from "react";
import { Link } from "react-router";
import { type Activity, type Controller, call, type Records, useLoad } from "../api.ts";
import { useCan } from "../session.ts";
import {
	Badge,
	Button,
	Card,
	Dialog,
	Download,
	Empty,
	Form,
	Input,
	Loaded,
	Page,
	TextArea,
} from "../ui.tsx";
import { BASIS, count } from "../words.ts";
import { ASSESSMENT, PurposeForm } from "./PurposeForm.tsx";

/** The record of processing that GDPR asks for in Article 30. */
export function RecordsPage() {
	const records = useLoad<Records>("/records");
	const admin = useCan("admin");
	const [company, setCompany] = useState(false);
	const [editing, setEditing] = useState<Activity | null>(null);
	const saved = () => {
		setCompany(false);
		setEditing(null);
		records.reload();
	};
	return (
		<Page
			title="GDPR records"
			intro="What you use personal data for, why you may, and who else gets it. It follows your data map and vendors, so there is no spreadsheet to keep."
			action={
				<div className="flex flex-wrap gap-2 print:hidden">
					<Button look="plain" onClick={() => window.print()}>
						Print
					</Button>
					<Download path="/records/export">Download as a spreadsheet</Download>
				</div>
			}
		>
			<Loaded from={records}>
				{(r) => (
					<>
						<Gaps gaps={r.gaps} />
						<Card
							title={r.controller.name || "Your company"}
							action={
								admin && (
									<Button look="plain" className="print:hidden" onClick={() => setCompany(true)}>
										Edit
									</Button>
								)
							}
						>
							<Facts
								facts={{
									Address: r.controller.address,
									Contact: r.controller.contact,
									"Data protection officer": r.controller.officer || "None named",
									"Representative in the EU or UK": r.controller.representative || "None named",
									"How data is protected": r.controller.security,
								}}
							/>
						</Card>
						{r.activities.length ? (
							r.activities.map((a) => (
								<Card
									key={a.key}
									title={a.name}
									className="break-inside-avoid"
									action={
										admin && (
											<Button
												look="plain"
												className="print:hidden"
												aria-label={`Edit ${a.name}`}
												onClick={() => setEditing(a)}
											>
												Edit
											</Button>
										)
									}
								>
									{a.description && <p className="mb-4 max-w-prose text-quiet">{a.description}</p>}
									<Facts facts={factsOf(a)} />
								</Card>
							))
						) : (
							<Empty title="No purposes yet">
								Start with a reason for using personal data on the{" "}
								<Link to="/map" className="text-link underline underline-offset-4">
									data map
								</Link>
								.
							</Empty>
						)}
						<p className="max-w-prose text-sm text-quiet">
							Vowtro writes down what you tell it and what is on your map. Whether a legal basis or
							a safeguard is the right one is a question for a lawyer.
						</p>
						{company && (
							<Company start={r.controller} onClose={() => setCompany(false)} onDone={saved} />
						)}
						{editing && (
							<PurposeForm
								purpose={purposeOf(editing)}
								onClose={() => setEditing(null)}
								onDone={saved}
							/>
						)}
					</>
				)}
			</Loaded>
		</Page>
	);
}

/** The server refuses fields that a purpose does not have. */
const purposeOf = ({ data, systems, recipients, retention, ...purpose }: Activity) => purpose;

const factsOf = (a: Activity) => ({
	"Legal basis": a.legal_basis && [BASIS[a.legal_basis], a.basis_note].filter(Boolean).join(". "),
	"Whose data": a.people,
	"Personal data": a.data.join(", "),
	"Where it is": a.systems.join(", "),
	"Who else gets it":
		a.recipients
			.map((v) =>
				[
					v.name,
					v.country && ` (${v.country})`,
					v.outside && `, protected by ${v.safeguard || "nothing yet"}`,
				]
					.filter(Boolean)
					.join("")
			)
			.join("; ") || "Nobody on your vendor list",
	"How long it is kept": a.retention.join("; "),
	"Risk assessment (DPIA)":
		a.assessment && [ASSESSMENT[a.assessment], a.assessment_note].filter(Boolean).join(". "),
});

function Facts({ facts }: { facts: Record<string, string> }) {
	return (
		<dl className="grid gap-x-10 gap-y-4 sm:grid-cols-2">
			{Object.entries(facts).map(([k, v]) => (
				<div key={k} className="min-w-0">
					<dt className="text-sm text-quiet">{k}</dt>
					<dd className={v ? "break-words whitespace-pre-wrap" : "font-semibold text-warn"}>
						{v || "Not said yet"}
					</dd>
				</div>
			))}
		</dl>
	);
}

function Gaps({ gaps }: { gaps: Records["gaps"] }) {
	const [all, setAll] = useState(false);
	if (!gaps.length)
		return (
			<p className="print:hidden">
				<Badge tone="good">Every question is answered</Badge>
			</p>
		);
	return (
		<Card title={`${count(gaps.length, "answer")} missing`} className="print:hidden">
			<ul className="divide-y">
				{gaps.slice(0, all ? undefined : 6).map((g) => (
					<li key={g.text} className="flex flex-wrap items-center justify-between gap-x-4 py-2">
						<span>{g.text}</span>
						{g.page !== "/records" && (
							<Link
								to={g.page}
								className="font-semibold text-link underline-offset-4 hover:underline"
							>
								{g.page === "/map" ? "Open the map" : "Open vendors"}
							</Link>
						)}
					</li>
				))}
			</ul>
			{gaps.length > 6 && !all && (
				<Button look="text" className="mt-2" onClick={() => setAll(true)}>
					Show all {gaps.length}
				</Button>
			)}
		</Card>
	);
}

function Company({
	start,
	onClose,
	onDone,
}: {
	start: Controller;
	onClose: () => void;
	onDone: () => void;
}) {
	const [c, setC] = useState(start);
	const set = (next: Partial<Controller>) => setC({ ...c, ...next });
	return (
		<Dialog title="Your company" onClose={onClose}>
			<Form
				submit="Save"
				onSubmit={async () => {
					await call("PUT", "/records/controller", c);
					onDone();
				}}
			>
				<Input label="Registered name" required value={c.name} onChange={(name) => set({ name })} />
				<Input
					label="Address"
					required
					value={c.address}
					onChange={(address) => set({ address })}
				/>
				<Input
					label="Contact for privacy questions"
					placeholder="privacy@example.com"
					required
					value={c.contact}
					onChange={(contact) => set({ contact })}
				/>
				<Input
					label="Data protection officer"
					hint="Only some companies need one (Article 37)."
					value={c.officer}
					onChange={(officer) => set({ officer })}
				/>
				<Input
					label="Representative in the EU or UK"
					hint="Usually needed when you have customers there but no office (Article 27)."
					value={c.representative}
					onChange={(representative) => set({ representative })}
				/>
				<TextArea
					label="How do you protect the data?"
					hint="In general, such as encryption, access rules and backups. It does not go into the public notice."
					value={c.security}
					onChange={(security) => set({ security })}
				/>
			</Form>
		</Dialog>
	);
}
