import { useState } from "react";
import { call, useLoad } from "../../api.ts";
import { Badge, buttonClass, Card, Confirm, Form, Input, Loaded, Secret } from "../../ui.tsx";
import { away } from "../../words.ts";

type Status = {
	connected: boolean;
	phone_id: string;
	number: string;
	name: string;
	callback_url: string;
	verify_token: string;
	link: string;
	qr: string;
	last_message: string | null;
};

export function WhatsApp() {
	const status = useLoad<Status>("/whatsapp", 10000);
	return (
		<Loaded from={status}>
			{(s) => (
				<div className="grid gap-5 xl:grid-cols-2 xl:items-start">
					<Connect key={s.phone_id} s={s} onDone={status.reload} />
					{s.connected && <Finish s={s} />}
				</div>
			)}
		</Loaded>
	);
}

function Connect({ s, onDone }: { s: Status; onDone: () => Promise<void> }) {
	const [phone, setPhone] = useState(s.phone_id);
	const [token, setToken] = useState("");
	const [secret, setSecret] = useState("");
	const keep = s.connected ? "Leave it empty to keep the one you have." : undefined;
	return (
		<Card
			title="Your WhatsApp number"
			action={
				<Badge tone={s.connected ? "good" : "quiet"}>
					{s.connected ? "Connected" : "Not connected"}
				</Badge>
			}
		>
			<p className="mb-5 max-w-prose text-quiet">
				{s.connected
					? `${s.name}, ${s.number}. People write first, then Vowtro asks about one use at a time with buttons. Answers within a day of their message are free at Meta.`
					: "It uses your own WhatsApp Business account, so the chat carries your name. In Meta’s developer pages, create an app with WhatsApp and add your number. Then copy these three values from there."}
			</p>
			<Form
				submit={s.connected ? "Save" : "Connect"}
				onSubmit={async () => {
					await call("PUT", "/whatsapp", { phone_id: phone.trim(), token, app_secret: secret });
					setToken("");
					setSecret("");
					await onDone();
				}}
				extra={
					s.connected && (
						<Confirm
							question="Disconnect WhatsApp? People who write to the number then get no answer, and STOP no longer works there."
							onYes={async () => {
								await call("DELETE", "/whatsapp");
								await onDone();
							}}
						>
							Disconnect
						</Confirm>
					)
				}
			>
				<Input
					label="Phone number ID"
					hint="Not the phone number itself. Meta shows it next to the number."
					inputMode="numeric"
					autoComplete="off"
					required
					value={phone}
					onChange={setPhone}
				/>
				<Input
					label="Access token"
					hint={
						keep ??
						"Use a permanent one from a system user. The one on the start page ends after a day."
					}
					type="password"
					autoComplete="off"
					required={!s.connected}
					value={token}
					onChange={setToken}
				/>
				<Input
					label="App secret"
					hint={keep ?? "From the app’s basic settings. It proves that messages come from Meta."}
					type="password"
					autoComplete="off"
					required={!s.connected}
					value={secret}
					onChange={setSecret}
				/>
			</Form>
		</Card>
	);
}

function Finish({ s }: { s: Status }) {
	return (
		<Card title="Let messages in">
			<div className="grid gap-5">
				<p className="max-w-prose text-quiet">
					Enter these two at Meta, under WhatsApp, Configuration, Webhook. Then subscribe to{" "}
					<code className="font-mono text-sm">messages</code>. Your consent page has to be open.
				</p>
				<Secret label="Callback address" value={s.callback_url} />
				<Secret label="Verify token" value={s.verify_token} />
				<p role="status">
					{s.last_message ? (
						<Badge tone="good">Last message {away(s.last_message)}</Badge>
					) : (
						<Badge tone="warn">No message yet. Write to the number to test it</Badge>
					)}
				</p>
				<div className="grid justify-items-start gap-3 rounded-box border bg-card p-4">
					<p className="font-semibold">Opens a chat with you</p>
					<img
						src={s.qr}
						alt="QR code that opens the WhatsApp chat"
						className="w-40 rounded-control bg-white p-2 [image-rendering:pixelated]"
					/>
					<div className="flex flex-wrap gap-2">
						<a className={buttonClass("plain")} href={s.qr} download="whatsapp.png">
							Download
						</a>
						<a className={buttonClass("plain")} href={s.link} target="_blank" rel="noreferrer">
							Open the chat
						</a>
					</div>
				</div>
			</div>
		</Card>
	);
}
