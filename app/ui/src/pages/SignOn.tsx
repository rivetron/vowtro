import { useState } from "react";
import { Link } from "react-router";
import { call, useLoad } from "../api.ts";
import { useSession } from "../session.ts";
import { Badge, Card, Check, Confirm, Form, Input, Loaded, Secret, Select } from "../ui.tsx";
import { count } from "../words.ts";

type Saved = {
	on: boolean;
	name: string;
	issuer: string;
	client_id: string;
	second_step: boolean;
	only: boolean;
	redirect_url: string;
	without_password: number;
};

const GOOGLE = "https://accounts.google.com";
const MICROSOFT = /^https:\/\/login\.microsoftonline\.com\/([^/]+)\/v2\.0$/;
const PROVIDERS = {
	google: "Google Workspace",
	microsoft: "Microsoft Entra ID",
	other: "Okta, Zoho, Keycloak or another",
};
type Provider = keyof typeof PROVIDERS;
const NAMES: Record<Provider, string> = { google: "Google", microsoft: "Microsoft", other: "" };

/** People sign in with the account they already have at work. */
export function SignOn() {
	const saved = useLoad<Saved>("/sso");
	return (
		<Loaded from={saved}>
			{(s) => (
				<>
					<Card
						title="Sign in with your company’s account"
						action={
							<Badge tone={s.on ? "good" : "quiet"}>{s.on ? `On, with ${s.name}` : "Off"}</Badge>
						}
					>
						<p className="max-w-prose text-quiet">
							Your team uses the account they already have, such as Google or Microsoft. When you
							close that account, they are out of Vowtro within 12 hours. To do it at once, disable
							them here too. People still have to be under{" "}
							<Link className="text-link underline" to="/settings?tab=team">
								Team
							</Link>{" "}
							with the same email address, and their role is decided there.
						</p>
					</Card>
					<Provider key={`${s.issuer}${s.client_id}`} saved={s} onSaved={saved.reload} />
				</>
			)}
		</Loaded>
	);
}

function Provider({ saved, onSaved }: { saved: Saved; onSaved: () => Promise<void> }) {
	const { user, refresh } = useSession();
	const tenant = MICROSOFT.exec(saved.issuer)?.[1];
	const [provider, setProvider] = useState<Provider>(
		tenant ? "microsoft" : saved.on && saved.issuer !== GOOGLE ? "other" : "google"
	);
	const [where, setWhere] = useState(tenant ?? (saved.issuer === GOOGLE ? "" : saved.issuer));
	const [s, setS] = useState({
		name: saved.name || NAMES.google,
		client_id: saved.client_id,
		secret: "",
		second_step: saved.second_step,
		only: saved.only,
	});
	const set = (next: Partial<typeof s>) => setS({ ...s, ...next });
	const issuer = {
		google: GOOGLE,
		microsoft: `https://login.microsoftonline.com/${where.trim()}/v2.0`,
		other: where,
	}[provider];
	const again = async () => {
		await Promise.all([onSaved(), refresh()]);
	};
	return (
		<Card title={saved.on ? "Your provider" : "Connect your provider"}>
			<div className="grid gap-6">
				<Secret
					label="1. Make an app for Vowtro at your provider, of the type “web”. Give it this address to come back to."
					value={saved.redirect_url}
				/>
				<div>
					<p className="mb-4 font-semibold">2. Copy what the provider shows you.</p>
					<Form
						submit="Save"
						onSubmit={async () => {
							await call("PUT", "/sso", { ...s, issuer });
							set({ secret: "" });
							await again();
						}}
						extra={
							saved.on && (
								<Confirm
									question={`Switch it off? Everyone who came in with ${saved.name} is signed out.${
										saved.without_password
											? ` ${count(saved.without_password, "person", "people")} cannot sign in then, because they have no password here.`
											: ""
									}`}
									onYes={async () => {
										await call("DELETE", "/sso");
										await again();
									}}
								>
									Switch off
								</Confirm>
							)
						}
					>
						<div className="grid gap-5 sm:grid-cols-2">
							<Select
								label="Provider"
								options={PROVIDERS}
								value={provider}
								onChange={(v) => {
									setProvider(v as Provider);
									setWhere("");
									set({ name: NAMES[v as Provider] });
								}}
							/>
							<Input
								label="Name on the button"
								hint={`People see “Continue with ${s.name || "…"}”.`}
								required
								maxLength={40}
								value={s.name}
								onChange={(name) => set({ name })}
							/>
						</div>
						{provider === "microsoft" && (
							<Input
								label="Directory (tenant) ID"
								hint="On the overview page of the app you made."
								placeholder="00000000-0000-0000-0000-000000000000"
								autoComplete="off"
								required
								value={where}
								onChange={setWhere}
							/>
						)}
						{provider === "other" && (
							<Input
								label="Address of the provider"
								hint="Often called the issuer. Vowtro reads the rest from there."
								type="url"
								placeholder="https://company.okta.com"
								autoComplete="off"
								required
								value={where}
								onChange={setWhere}
							/>
						)}
						<div className="grid gap-5 sm:grid-cols-2">
							<Input
								label="Client ID"
								autoComplete="off"
								required
								value={s.client_id}
								onChange={(client_id) => set({ client_id })}
							/>
							<Input
								label="Client secret"
								hint={
									saved.on ? "Stored. Leave it empty to keep it." : "Encrypted before it is stored."
								}
								type="password"
								autoComplete="off"
								required={!saved.on}
								value={s.secret}
								onChange={(secret) => set({ secret })}
							/>
						</div>
						<fieldset>
							<legend className="mb-1 font-semibold">How strict</legend>
							<Check
								label="The provider asks everyone for a second step"
								hint="Vowtro then does not ask approvers and admins for a code of its own. Tick it only if your provider really insists on one."
								checked={s.second_step}
								onChange={(second_step) => set({ second_step })}
							/>
							<Check
								label="No more passwords"
								hint={
									saved.on && user.by_sso
										? "Everyone has to come in with the provider. Whoever runs the server can undo this."
										: "Save first and sign in this way yourself, so that nobody gets locked out."
								}
								checked={s.only}
								disabled={!s.only && !(saved.on && user.by_sso)}
								onChange={(only) => set({ only })}
							/>
						</fieldset>
					</Form>
				</div>
			</div>
		</Card>
	);
}
