import { type ReactNode, useEffect, useState } from "react";
import { useSearchParams } from "react-router";
import { ApiError, call, type Session, type User } from "../api.ts";
import type { Theme } from "../theme.ts";
import { BrandMark, Button, Credit, Form, Input, Problem } from "../ui.tsx";
import { TwoStep } from "./TwoStep.tsx";

function Door({ theme, title, children }: { theme: Theme; title: string; children: ReactNode }) {
	return (
		<main className="mx-auto grid min-h-dvh max-w-md content-center gap-8 px-5 py-12">
			<div>
				<BrandMark logo={theme.logo} name={theme.name} className="size-14" />
				<h1 className="mt-6 text-4xl">{title}</h1>
			</div>
			{children}
			<Credit />
		</main>
	);
}

type Provider = NonNullable<Session["sso"]>;

/** Why the company's provider did not get someone in. The server only sends a word. */
const REASONS: Record<string, (name: string) => string> = {
	team: () =>
		"This account is not on the team here. Ask an admin to add its email address under Settings, Team.",
	email: (name) =>
		`${name} does not confirm that this email address is yours. Ask whoever runs ${name} to check it.`,
	changed: () =>
		"Another account used this email address here before. An admin can allow yours under Settings, Team.",
	expired: () => "That took too long, or began in another browser. Try again.",
	many: () => "There were too many tries. Wait a few minutes.",
	failed: (name) => `${name} did not confirm who you are. Try again, or tell whoever set it up.`,
};

export function SignIn({
	theme,
	sso,
	onDone,
}: {
	theme: Theme;
	sso?: Provider;
	onDone: () => Promise<void>;
}) {
	const [params, setParams] = useSearchParams();
	const reason = params.get("sso") ?? "";
	const clean = () =>
		setParams(
			(p) => {
				p.delete("sso");
				return p;
			},
			{ replace: true }
		);
	const done = async () => {
		clean();
		await onDone();
	};
	if (sso && reason === "code")
		return <ProviderCode theme={theme} sso={sso} onDone={done} onBack={clean} />;
	const why = sso && reason ? (REASONS[reason] ?? REASONS.failed)?.(sso.name) : "";
	return (
		<Door theme={theme} title={`Sign in to ${theme.name}`}>
			{sso && (
				<div className="grid gap-4">
					<Problem text={why ?? ""} />
					<ProviderButton name={sso.name} />
				</div>
			)}
			{sso && !sso.only && (
				<div className="flex items-center gap-3 text-sm text-quiet before:h-px before:flex-1 before:bg-line after:h-px after:flex-1 after:bg-line">
					or with a password
				</div>
			)}
			{!sso?.only && <PasswordForm quiet={!!sso} onDone={done} />}
			<p className="text-sm text-quiet">
				{sso?.only
					? `Trouble with ${sso.name}? Ask whoever runs it at your company.`
					: "Forgot your password? Ask whoever runs this server to reset it."}
			</p>
		</Door>
	);
}

/** Leaves for the provider and comes back to the same page. */
function ProviderButton({ name }: { name: string }) {
	const [going, setGoing] = useState(false);
	useEffect(() => {
		// The browser may bring this page back as it was when someone goes back.
		const back = () => setGoing(false);
		window.addEventListener("pageshow", back);
		return () => window.removeEventListener("pageshow", back);
	}, []);
	return (
		<Button
			busy={going}
			className="w-full"
			onClick={() => {
				setGoing(true);
				const to = new URL(window.location.href);
				to.searchParams.delete("sso");
				window.location.assign(
					`/api/v1/sso/start?to=${encodeURIComponent(to.pathname + to.search)}`
				);
			}}
		>
			Continue with {name}
		</Button>
	);
}

/** The provider knows them. Their role also needs a code from their own phone. */
function ProviderCode({
	theme,
	sso,
	onDone,
	onBack,
}: {
	theme: Theme;
	sso: Provider;
	onDone: () => Promise<void>;
	onBack: () => void;
}) {
	const [code, setCode] = useState("");
	return (
		<Door theme={theme} title="One more step">
			<Form
				submit="Sign in"
				onSubmit={async () => {
					await call("POST", "/sso/code", { code });
					await onDone();
				}}
				extra={
					<Button look="quiet" onClick={onBack}>
						Start again
					</Button>
				}
			>
				<p>{sso.name} knows you. Now show that you have your phone too.</p>
				<CodeInput value={code} onChange={setCode} />
			</Form>
		</Door>
	);
}

const CodeInput = (props: { value: string; onChange: (v: string) => void }) => (
	<Input
		label="Code from your authenticator app"
		hint="Lost your phone? Use one of your recovery codes."
		autoComplete="one-time-code"
		autoFocus
		required
		{...props}
	/>
);

function PasswordForm({ quiet, onDone }: { quiet: boolean; onDone: () => Promise<void> }) {
	const [email, setEmail] = useState("");
	const [password, setPassword] = useState("");
	const [secondStep, setSecondStep] = useState(false);
	const [code, setCode] = useState("");
	return (
		<Form
			submit="Sign in"
			look={quiet ? "plain" : "main"}
			onSubmit={async () => {
				try {
					await call("POST", "/login", { email, password, code });
				} catch (e) {
					if (secondStep || !(e instanceof ApiError) || e.code !== "two_step") throw e;
					return setSecondStep(true);
				}
				await onDone();
			}}
		>
			<Input
				label="Email address"
				type="email"
				autoComplete="username"
				required
				value={email}
				onChange={setEmail}
			/>
			<Input
				label="Password"
				type="password"
				autoComplete="current-password"
				required
				value={password}
				onChange={setPassword}
			/>
			{secondStep && <CodeInput value={code} onChange={setCode} />}
		</Form>
	);
}

/** Stands before the app until someone who can approve deletions has a second step. */
export function FirstTwoStep({
	theme,
	user,
	onDone,
	signOut,
}: {
	theme: Theme;
	user: User;
	onDone: () => Promise<void>;
	signOut: () => void;
}) {
	return (
		<Door theme={theme} title={`One more step, ${user.name}`}>
			<TwoStep user={user} needed refresh={onDone} />
			<div>
				<Button look="quiet" onClick={signOut}>
					Sign out
				</Button>
			</div>
		</Door>
	);
}

export function Setup({ theme, onDone }: { theme: Theme; onDone: () => Promise<void> }) {
	const [code, setCode] = useState("");
	const [company, setCompany] = useState("");
	const [name, setName] = useState("");
	const [email, setEmail] = useState("");
	const [password, setPassword] = useState("");
	return (
		<Door theme={theme} title="Create the first admin">
			<Form
				submit="Create admin"
				onSubmit={async () => {
					await call("POST", "/setup", { code, company, name, email, password });
					await onDone();
				}}
			>
				<Input
					label="Setup code"
					hint="Find it in the server log, next to “setup_code”."
					autoComplete="off"
					required
					value={code}
					onChange={setCode}
				/>
				<Input
					label="Company"
					hint="Your customers see this name on the request form, in emails and in the privacy notice."
					autoComplete="organization"
					maxLength={60}
					required
					value={company}
					onChange={setCompany}
				/>
				<Input label="Your name" autoComplete="name" required value={name} onChange={setName} />
				<Input
					label="Email address"
					type="email"
					autoComplete="username"
					required
					value={email}
					onChange={setEmail}
				/>
				<Input
					label="Password"
					hint="At least 12 characters."
					type="password"
					autoComplete="new-password"
					minLength={12}
					required
					value={password}
					onChange={setPassword}
				/>
			</Form>
		</Door>
	);
}
