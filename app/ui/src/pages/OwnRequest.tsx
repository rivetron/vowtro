import { useCallback, useEffect, useState } from "react";
import { ApiError, call, message, type Session, save } from "../api.ts";
import type { Spoken } from "../consent/questions.ts";
import { keepLanguage, NoticeLink, pickedLanguage, Sheet, send } from "../public.tsx";
import { Button, Form, Input, Problem, useAction } from "../ui.tsx";

type Own = Spoken & {
	ref: string;
	kind: string;
	state: "confirm" | "checking" | "working" | "ready" | "finished";
	file: { expires_at: string; locked: boolean } | null;
	due_at: string;
	notice_url: string;
};

const TITLE = {
	confirm: "confirm_title",
	checking: "sent_title",
	working: "working",
	ready: "ready",
	finished: "done",
};

/** One request, behind the link in our email to the person who sent it. */
export function OwnRequest({
	session,
	token,
	onEnded,
}: {
	session: Session;
	token: string;
	onEnded: () => void;
}) {
	const [language, setLanguage] = useState(pickedLanguage);
	const [q, setQ] = useState<Own | null>(null);
	const [error, setError] = useState("");
	const load = useCallback(async () => {
		try {
			setQ(await call<Own>("POST", "/public/requests/open", { token, language }));
		} catch (e) {
			if (e instanceof ApiError && e.code === "link_ended") onEnded();
			else setError(message(e));
		}
	}, [token, language, onEnded]);
	useEffect(() => {
		load();
	}, [load]);
	if (!q) return <div className="p-8">{error && <Problem text={error} />}</div>;
	const say = (key: string) => q.words[`form_${key}`] ?? "";
	const long = (at: string) =>
		new Intl.DateTimeFormat(q.language, { dateStyle: "long" }).format(new Date(at));
	const due = long(q.due_at);
	const [before, after] = say("answer_by").split("{date}");
	return (
		<Sheet
			session={session}
			q={q}
			onLanguage={(code) => {
				keepLanguage(code);
				setLanguage(code);
			}}
			mark={session.mark}
			title={q.state === "ready" ? (q.words.file_ready ?? "") : say(TITLE[q.state])}
			foot={<NoticeLink url={q.notice_url} q={q} />}
		>
			<div role="status" className="mt-6 grid gap-6">
				<p className="rounded-control border bg-card px-4 py-3">
					<span className="block font-mono text-sm text-quiet" dir="ltr">
						{q.ref}
					</span>
					<span className="font-semibold">{say(q.kind)}</span>
				</p>
				{q.state === "checking" && (
					<p className="max-w-prose text-lg text-quiet">{say("sent_text")}</p>
				)}
				{q.state === "working" && (
					<p className="max-w-prose text-lg text-quiet">
						{before}
						<bdi>{due}</bdi>
						{after}
					</p>
				)}
			</div>
			{q.state === "ready" && q.file && (
				<OwnFile q={q} token={token} until={long(q.file.expires_at)} reload={load} />
			)}
			{q.state === "confirm" && (
				<div className="mt-6 grid gap-5">
					<Form
						submit={say("confirm")}
						onSubmit={async () => {
							await send(q, "/public/requests/confirm", { token });
							await load();
						}}
					>
						{null}
					</Form>
					<p className="max-w-prose text-quiet">{say("mail_ignore")}</p>
				</div>
			)}
		</Sheet>
	);
}

/** Their data, for whoever has both the link and the code. */
function OwnFile({
	q,
	token,
	until,
	reload,
}: {
	q: Own;
	token: string;
	until: string;
	reload: () => Promise<void>;
}) {
	const [code, setCode] = useState("");
	const say = (key: string) => q.words[`file_${key}`] ?? "";
	const [before, after] = say("until").split("{date}");
	const get = async (format: string) => {
		try {
			await save("/public/requests/file", { token, code, language: q.language, format });
		} catch (e) {
			if (!(e instanceof ApiError) || !e.status) throw e;
			await reload();
			throw new Error(e.code === "code_wrong" ? say("code_wrong") : (q.words.failed ?? e.message));
		}
	};
	const json = useAction();
	if (q.file?.locked)
		return (
			<div className="mt-6">
				<Problem text={say("locked")} />
			</div>
		);
	return (
		<div className="mt-6 grid gap-6">
			<p className="max-w-prose text-lg text-quiet">{say("code_text")}</p>
			<Form
				submit={say("read")}
				onSubmit={() => get("")}
				extra={
					<Button
						look="plain"
						busy={json.busy}
						disabled={!code}
						onClick={() => json.run(() => get("json"))}
					>
						{say("json")}
					</Button>
				}
			>
				<Input
					label={say("code")}
					className="field max-w-56 font-mono text-xl tracking-widest uppercase"
					dir="ltr"
					autoComplete="off"
					autoCapitalize="characters"
					spellCheck={false}
					required
					value={code}
					onChange={(v) => {
						setCode(v);
						json.clear();
					}}
				/>
				<Problem text={json.error} />
			</Form>
			<p className="max-w-prose text-quiet">
				{before}
				<bdi>{until}</bdi>
				{after}
			</p>
		</div>
	);
}
