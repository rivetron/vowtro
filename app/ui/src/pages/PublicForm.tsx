import { useCallback, useState } from "react";
import { useLocation } from "react-router";
import type { Kind, Session } from "../api.ts";
import type { Spoken } from "../consent/questions.ts";
import { NoticeLink, Sheet, send, usePublic } from "../public.tsx";
import { Choices, Form, Input, Problem, TextArea } from "../ui.tsx";
import { KIND, kindsFor, namesUses } from "../words.ts";
import { OwnRequest } from "./OwnRequest.tsx";

type RequestForm = Spoken & { purposes: { key: string; name: string }[]; notice_url: string };

/** The form, or one request for someone who comes with a link from our email. */
export function PublicForm({ session }: { session: Session }) {
	// The link's secret part sits after the #, so the browser never sends it by itself.
	const token = useLocation().hash.slice(1);
	const [ended, setEnded] = useState("");
	const onEnded = useCallback(() => setEnded(token), [token]);
	if (token && ended !== token)
		return <OwnRequest session={session} token={token} onEnded={onEnded} />;
	return <NewRequest session={session} />;
}

function NewRequest({ session }: { session: Session }) {
	const { data: q, error, onLanguage } = usePublic<RequestForm>("/public/form");
	const [kind, setKind] = useState<Kind>("withdrawal");
	const [email, setEmail] = useState("");
	const [phone, setPhone] = useState("");
	const [chosen, setChosen] = useState<string[]>([]);
	const [message, setMessage] = useState("");
	const [sent, setSent] = useState<"" | "text" | "mail">("");
	if (!q) return <div className="p-8">{error && <Problem text={error} />}</div>;
	const say = (key: string) => q.words[`form_${key}`] ?? "";
	return (
		<Sheet
			session={session}
			q={q}
			onLanguage={onLanguage}
			mark={session.mark}
			title={say(sent ? "sent_title" : "title")}
			foot={
				<>
					<p className="basis-full">{say("only")}</p>
					<NoticeLink url={q.notice_url} q={q} />
				</>
			}
		>
			{sent ? (
				<p role="status" className="mt-4 max-w-prose text-lg text-quiet">
					{say(sent === "mail" ? "mail_sent" : "sent_text")}
				</p>
			) : (
				<>
					<p className="mt-4 max-w-prose text-lg text-quiet">{say("intro")}</p>
					<div className="mt-10">
						<Form
							submit={say("send")}
							onSubmit={async () => {
								const { mailed } = await send<{ mailed: boolean }>(q, "/public/requests", {
									kind,
									subject: { email, phone },
									purposes: namesUses(kind) ? chosen : [],
									message,
									language: q.language,
								});
								setSent(mailed ? "mail" : "text");
							}}
						>
							<fieldset>
								<legend className="mb-2 font-semibold">{say("want")}</legend>
								<div className="grid gap-2 sm:grid-cols-2">
									{Object.keys(kindsFor(KIND, session.modules)).map((k) => (
										<label
											key={k}
											className="flex min-h-12 items-center gap-3 rounded-control border bg-card px-4 py-2 has-checked:border-link has-checked:bg-tint"
										>
											<input
												type="radio"
												name="kind"
												className="size-5 shrink-0"
												checked={kind === k}
												onChange={() => setKind(k as Kind)}
											/>
											<span className="font-semibold">{say(k)}</span>
										</label>
									))}
								</div>
							</fieldset>
							{namesUses(kind) && q.purposes.length > 0 && (
								<Choices
									legend={say(kind === "objection" ? "uses_unsure" : "uses")}
									options={Object.fromEntries(q.purposes.map((p) => [p.key, p.name]))}
									value={chosen}
									onChange={setChosen}
								/>
							)}
							<div className="grid gap-5 sm:grid-cols-2">
								<Input
									label={q.words.email ?? ""}
									type="email"
									autoComplete="email"
									dir="ltr"
									required={!phone}
									value={email}
									onChange={setEmail}
								/>
								<Input
									label={say("phone")}
									type="tel"
									autoComplete="tel"
									dir="ltr"
									hint={say("phone_hint")}
									value={phone}
									onChange={setPhone}
								/>
							</div>
							<TextArea
								label={say(kind === "nomination" ? "nominee" : "message")}
								required={["correction", "grievance", "nomination", "restriction"].includes(kind)}
								value={message}
								onChange={setMessage}
							/>
						</Form>
					</div>
				</>
			)}
		</Sheet>
	);
}
