import { useState } from "react";
import { Link } from "react-router";
import { call, type Purpose, useLoad } from "../../api.ts";
import { languageName } from "../../consent/questions.ts";
import { useCan } from "../../session.ts";
import { Table } from "../../table.tsx";
import {
	Badge,
	Card,
	Choices,
	Empty,
	Form,
	Input,
	Loaded,
	Segments,
	Select,
	TextArea,
} from "../../ui.tsx";
import { count, time } from "../../words.ts";
import type { PageStatus } from "./PageSetup.tsx";

type Kind = "consent" | "notice";
type Asked = { asked: number; agreed: number; refused: number; recent: number; nothing: number };
type Ask = {
	id: string;
	kind: Kind;
	person: string;
	purposes: string[];
	language: string;
	status: "waiting" | "sent" | "reminded" | "answered" | "no_answer" | "failed";
	asked_by: string;
	created_at: string;
};

const KINDS = { consent: "Ask for consent", notice: "Send the privacy notice" };
const STATE: Record<Ask["status"], [string, "good" | "warn" | "bad" | "quiet" | "accent"]> = {
	waiting: ["Sending", "accent"],
	sent: ["Sent", "accent"],
	reminded: ["Reminded", "accent"],
	answered: ["Answered", "good"],
	no_answer: ["No answer", "quiet"],
	failed: ["Could not be sent", "bad"],
};

export function AskPeople() {
	const asks = useLoad<Ask[]>("/asks", 5000);
	const setup = useLoad<PageStatus>("/consent-page");
	const purposes = useLoad<Purpose[]>("/purposes");
	const can = useCan("approver");
	return (
		<div className="grid gap-5">
			{can && (
				<Loaded from={setup}>
					{(s) =>
						s.by_email ? (
							<Compose setup={s} purposes={purposes.data ?? []} onDone={asks.reload} />
						) : (
							<Empty title="Emails are not set up">
								Add your mail server to the installation (VOWTRO_SMTP_ADDR) to ask people by email.
								Your consent page and WhatsApp work without it.
							</Empty>
						)
					}
				</Loaded>
			)}
			<Loaded from={asks}>
				{(rows) => (
					<Table
						name="messages"
						rows={rows}
						text={(a) => `${a.person} ${a.purposes.join(" ")} ${a.asked_by}`}
						filters={{
							Waiting: (a) => ["waiting", "sent", "reminded"].includes(a.status),
							Answered: (a) => a.status === "answered",
							"No answer": (a) => a.status === "no_answer",
						}}
						empty={<Empty title="Nobody has been asked yet" />}
						columns={[
							{
								label: "Person",
								sort: (a) => a.person,
								cell: (a) => (
									<>
										<span className="block font-semibold">{a.person}</span>
										<span className="text-sm text-quiet">
											{a.kind === "notice" ? "Privacy notice for " : ""}
											{a.purposes.join(", ")}
										</span>
									</>
								),
							},
							{
								label: "Sent by",
								wide: true,
								className: "text-quiet",
								sort: (a) => a.asked_by,
								cell: (a) => a.asked_by,
							},
							{
								label: "When",
								wide: true,
								className: "text-quiet",
								sort: (a) => a.created_at,
								cell: (a) => time(a.created_at),
							},
							{
								label: "Status",
								className: "max-md:text-right",
								sort: (a) => STATE[a.status][0],
								cell: (a) => <Badge tone={STATE[a.status][1]}>{STATE[a.status][0]}</Badge>,
							},
						]}
						start={["When", true]}
					/>
				)}
			</Loaded>
		</div>
	);
}

function Compose({
	setup,
	purposes,
	onDone,
}: {
	setup: PageStatus;
	purposes: Purpose[];
	onDone: () => void;
}) {
	const [kind, setKind] = useState<Kind>("consent");
	const [emails, setEmails] = useState("");
	const [chosen, setChosen] = useState<string[]>(setup.page.purposes);
	const [language, setLanguage] = useState(setup.languages[0] ?? "en");
	const [reason, setReason] = useState("");
	const [result, setResult] = useState<Asked | null>(null);
	const list = emails.split(/[\s,;]+/).filter(Boolean);
	const uses = purposes.filter((p) => ["", "consent"].includes(p.legal_basis));
	return (
		<Card title="Write to people">
			<div className="grid gap-5">
				<Segments
					label="What to send"
					value={kind}
					options={KINDS}
					onChange={(k) => {
						setKind(k);
						setResult(null);
					}}
				/>
				<p key={kind} className="page-in max-w-prose text-quiet">
					{kind === "consent"
						? "Each person gets one email with a private link, and one reminder. Then Vowtro stops. No answer is never a yes, and whoever said no is not asked again."
						: "For people who agreed before you had proof of it. They get your privacy notice and a private link to change their mind. They do not have to do anything."}
				</p>
				<div className="max-w-prose rounded-control border border-warn/45 bg-card px-4 py-3 text-sm">
					<strong>Only write to people you may already write to.</strong> In some countries, an
					email that asks for marketing consent counts as marketing itself.
				</div>
				<Form
					submit={list.length ? `Send to ${count(list.length, "person", "people")}` : "Send"}
					onSubmit={async () => {
						setResult(null);
						setResult(
							await call<Asked>("POST", "/asks", {
								kind,
								emails: list,
								purposes: kind === "consent" ? chosen : [],
								language,
								reason,
							})
						);
						setEmails("");
						onDone();
					}}
				>
					<TextArea
						label="Email addresses"
						hint="Up to 1,000, on separate lines or with commas between them."
						required
						rows={4}
						value={emails}
						onChange={setEmails}
					/>
					{kind === "consent" &&
						(uses.length ? (
							<Choices
								legend="What do you ask for?"
								required
								options={Object.fromEntries(uses.map((p) => [p.key, p.name]))}
								value={chosen}
								onChange={setChosen}
							/>
						) : (
							<p className="text-quiet">
								No use in your{" "}
								<Link className="text-link underline" to="/map">
									data map
								</Link>{" "}
								rests on consent.
							</p>
						))}
					{setup.languages.length > 1 && (
						<Select
							label="Language"
							value={language}
							onChange={setLanguage}
							options={Object.fromEntries(setup.languages.map((c) => [c, languageName(c, "en")]))}
						/>
					)}
					<Input
						label="Why may you write to them?"
						hint="It goes into the evidence. Write down what you would tell a regulator."
						placeholder="They bought from us in the last year"
						required
						maxLength={500}
						value={reason}
						onChange={setReason}
					/>
				</Form>
				{result && (
					<p role="status" className="rounded-control border border-good/45 bg-card px-4 py-3">
						{result.asked
							? `${count(result.asked, "email")} on the way.`
							: "Nobody was written to."}
						{result.agreed > 0 && ` ${result.agreed} agreed already.`}
						{result.refused > 0 && ` ${result.refused} said no before, so they are left alone.`}
						{result.recent > 0 && ` ${result.recent} were asked within the last year.`}
						{result.nothing > 0 &&
							` ${result.nothing} have no consent without proof, or got the notice already.`}
					</p>
				)}
			</div>
		</Card>
	);
}
