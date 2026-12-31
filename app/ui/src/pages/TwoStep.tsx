import { useState } from "react";
import { call, type User } from "../api.ts";
import { Button, Card, Fold, Form, Input, Secret } from "../ui.tsx";

/** A code from the person's phone at sign-in, so that a stolen password is not enough. */
export function TwoStep({
	user,
	needed,
	refresh,
}: {
	user: User;
	/** Their role can approve deletions, so they cannot do without it. */
	needed: boolean;
	refresh: () => Promise<void>;
}) {
	const [password, setPassword] = useState("");
	const [code, setCode] = useState("");
	const [begun, setBegun] = useState<{ secret: string; qr: string } | null>(null);
	const [recovery, setRecovery] = useState<string[]>([]);
	// Coming from the company's provider a moment ago proves it is them.
	const passwordInput = !user.by_sso && (
		<Input
			label="Your password"
			type="password"
			autoComplete="current-password"
			required
			value={password}
			onChange={setPassword}
		/>
	);
	const codeInput = (hint: string) => (
		<Input
			label="Code from the app"
			hint={hint}
			autoComplete="one-time-code"
			required
			value={code}
			onChange={setCode}
		/>
	);
	const clear = () => {
		setPassword("");
		setCode("");
		setBegun(null);
	};
	if (recovery.length)
		return (
			<Card title="Save your recovery codes">
				<p className="mb-4 max-w-prose">
					Each one signs you in once if you lose your phone. Keep them in your password manager.
					They are not shown again.
				</p>
				<Secret label="Recovery codes" value={recovery.join("\n")} />
				<div className="mt-4">
					<Button
						onClick={async () => {
							await refresh();
							setRecovery([]);
						}}
					>
						I saved them
					</Button>
				</div>
			</Card>
		);
	if (user.two_step)
		return (
			<Card title="Two-step sign-in is on">
				<p className="mb-4 max-w-prose text-quiet">
					Signing in also needs a code from your authenticator app.
				</p>
				<Fold summary={needed ? "Move it to a new phone" : "Switch it off"}>
					{needed && (
						<p className="mb-4 max-w-prose text-quiet">
							Everyone who can approve deletions needs it, so you set it up again straight after.
						</p>
					)}
					<Form
						submit={needed ? "Set it up again" : "Switch off"}
						onSubmit={async () => {
							await call("POST", "/two-step/off", { password, code });
							clear();
							await refresh();
						}}
					>
						{passwordInput}
						{codeInput("Or one of your recovery codes.")}
					</Form>
				</Fold>
			</Card>
		);
	return (
		<Card title="Two-step sign-in">
			<p className="mb-4 max-w-prose">
				Vowtro also asks for a code from your phone, so a stolen password is not enough. Everyone
				who can approve deletions needs it.
			</p>
			{begun ? (
				<Form
					submit="Switch on"
					onSubmit={async () => {
						const { recovery_codes } = await call<{ recovery_codes: string[] }>(
							"POST",
							"/two-step/confirm",
							{ code }
						);
						clear();
						// The rest of the app opens after they are saved, because they are shown only once.
						setRecovery(recovery_codes);
					}}
				>
					<p>Scan this with your authenticator app, then enter the code it shows.</p>
					<img
						src={begun.qr}
						alt="QR code for your authenticator app"
						className="size-48 rounded-control bg-white p-2 [image-rendering:pixelated]"
					/>
					<Secret label="Or type this into the app" value={begun.secret} />
					{codeInput("Six digits. Your other devices are signed out.")}
				</Form>
			) : (
				<Form
					submit="Set it up"
					onSubmit={async () => {
						setBegun(await call("POST", "/two-step/start", { password }));
						setPassword("");
					}}
				>
					{passwordInput}
				</Form>
			)}
		</Card>
	);
}
