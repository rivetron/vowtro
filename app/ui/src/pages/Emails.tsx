import { useState } from "react";
import { call, useLoad } from "../api.ts";
import { useSession } from "../session.ts";
import { Badge, Button, Card, Loaded, Problem, useAction } from "../ui.tsx";
import { count } from "../words.ts";

type Status = { on: boolean; server: string; from: string; failed: number; last_error: string };

/** Whether emails go out. The server itself is set where Vowtro is installed, because it holds a password. */
export function Emails() {
	const status = useLoad<Status>("/email");
	const { user } = useSession();
	const { busy, error, run } = useAction();
	const [sent, setSent] = useState(false);
	return (
		<Loaded from={status}>
			{(s) => (
				<Card
					title="Email"
					action={<Badge tone={s.on ? "good" : "warn"}>{s.on ? "On" : "Not set up"}</Badge>}
				>
					<ul className="mb-5 grid max-w-prose list-disc gap-1.5 pl-5 text-quiet">
						<li>Your approvers hear about new requests, failed steps and deadlines.</li>
						<li>
							Whoever sends a request with your form confirms it from their inbox, and hears when it
							is finished.
						</li>
						<li>You can ask people for consent, and they can confirm it.</li>
					</ul>
					{s.on ? (
						<>
							<dl className="mb-5 grid gap-2">
								{Object.entries({ "Sent from": s.from, "Mail server": s.server }).map(([k, v]) => (
									<div key={k} className="grid grid-cols-[8.5rem_1fr] gap-3">
										<dt className="text-quiet">{k}</dt>
										<dd className="font-mono text-sm break-all">{v}</dd>
									</div>
								))}
							</dl>
							{s.failed > 0 && (
								<p className="mb-5 max-w-prose text-warn">
									{count(s.failed, "email")} could not be sent in the last two weeks. The mail
									server said: <span className="font-mono text-sm break-words">{s.last_error}</span>
								</p>
							)}
							<div className="flex flex-wrap items-center gap-3">
								<Button
									look="plain"
									busy={busy}
									onClick={() =>
										run(async () => {
											setSent(false);
											await call("POST", "/email/test");
											setSent(true);
										})
									}
								>
									Send me a test
								</Button>
								{sent && (
									<p role="status" className="text-quiet">
										Sent to {user.email}. If it is not there in a minute, look in the spam folder.
									</p>
								)}
							</div>
							<div className="mt-3">
								<Problem text={error} />
							</div>
						</>
					) : (
						<p className="max-w-prose">
							Until then nobody gets any of these. Whoever installed Vowtro sets{" "}
							<code className="font-mono text-sm">VOWTRO_SMTP_ADDR</code>,{" "}
							<code className="font-mono text-sm">_USER</code>,{" "}
							<code className="font-mono text-sm">_PASSWORD</code> and{" "}
							<code className="font-mono text-sm">_FROM</code> in the .env file and starts it again.
							Any mail provider works.
						</p>
					)}
				</Card>
			)}
		</Loaded>
	);
}
