import { useState } from "react";
import { Link } from "react-router";
import { call, useLoad } from "../api.ts";
import { useSession } from "../session.ts";
import { Badge, Card, Form, Loaded, Secret, TextArea } from "../ui.tsx";
import { count } from "../words.ts";
import { SwitchOn } from "./SwitchOn.tsx";

type Saved = { sites: string[] };

/** Everything needed to show Vowtro inside the customer's own CRM or internal tool. */
export function PanelSetup() {
	const { modules } = useSession();
	const status = useLoad<{ plan: { panel: boolean } }>("/plan");
	const included = status.data?.plan.panel;
	return (
		<>
			<Card
				title="Vowtro inside your own platform"
				action={
					included ? (
						<SwitchOn module="panel" />
					) : (
						included === false && <Badge tone="quiet">With Growth and Enterprise</Badge>
					)
				}
			>
				{included === false && (
					<p className="mb-4 max-w-prose">
						Your plan does not include this. Everything else in Vowtro works as before.{" "}
						<Link className="text-link underline" to="/settings?tab=plan">
							See the plans
						</Link>
					</p>
				)}
				<p className="max-w-prose text-quiet">
					Your team works in your CRM or internal tool. The panel shows Vowtro there as one more
					section, in your colours, font and icons. Setting Vowtro up still happens here.
				</p>
				<div className="mt-4 overflow-x-auto">
					<table className="w-full text-left">
						<thead className="text-sm text-quiet">
							<tr className="border-b">
								<th className="py-2 pr-4 font-normal">Role under Team</th>
								<th className="py-2 pr-4 font-normal">In the panel, at once</th>
								<th className="py-2 font-normal">After their own two-step code</th>
							</tr>
						</thead>
						<tbody>
							{[
								["Viewer", "Look", "The same"],
								["Approver", "Look", "Approve and change, for an hour"],
								["Admin", "Look", "The same as an approver"],
							].map(([role, first, then]) => (
								<tr key={role} className="border-b last:border-0">
									<th className="py-2 pr-4 font-semibold">{role}</th>
									<td className="py-2 pr-4">{first}</td>
									<td className="py-2">{then}</td>
								</tr>
							))}
						</tbody>
					</table>
				</div>
				<p className="mt-3 max-w-prose text-sm text-quiet">
					Your platform only says who is there. It cannot give anyone a higher role, and nobody can
					approve a deletion with your key alone.
				</p>
			</Card>
			{modules.panel && (
				<>
					<Sites />
					<Install />
				</>
			)}
		</>
	);
}

function Sites() {
	const saved = useLoad<Saved>("/panel");
	return <Loaded from={saved}>{(s) => <SitesForm saved={s} onSaved={saved.reload} />}</Loaded>;
}

function SitesForm({ saved, onSaved }: { saved: Saved; onSaved: () => Promise<void> }) {
	const [sites, setSites] = useState(saved.sites.join("\n"));
	return (
		<Card
			title="Where it may be shown"
			action={
				<Badge tone={saved.sites.length ? "good" : "warn"}>
					{saved.sites.length ? count(saved.sites.length, "site") : "Nowhere yet"}
				</Badge>
			}
		>
			<Form
				submit="Save"
				onSubmit={async () => {
					await call("PUT", "/panel", { sites: sites.split("\n").filter((s) => s.trim()) });
					await onSaved();
				}}
			>
				<TextArea
					label="Addresses of your platform"
					hint="One on each line. Browsers refuse to show the panel anywhere else."
					placeholder="https://crm.example.com"
					value={sites}
					onChange={setSites}
				/>
			</Form>
		</Card>
	);
}

function Install() {
	const here = window.location.origin;
	return (
		<Card title="Put it in your platform">
			<div className="grid gap-5">
				<p className="max-w-prose">
					First create a key under{" "}
					<Link className="text-link underline" to="/settings?tab=keys">
						API keys
					</Link>{" "}
					that may open the panel. Name it after your platform, because the evidence says so: “Asha
					in Our CRM”. Everyone who uses the panel also needs to be under{" "}
					<Link className="text-link underline" to="/settings?tab=team">
						Team
					</Link>
					, with the same email address.
				</p>
				<Secret
					label="1. On your server, for people who are signed in. Take the address from your own session, never from the page."
					value={`app.post("/vowtro-token", signedIn, async (req, res) => {\n  const answer = await fetch("${here}/api/v1/panel/sessions", {\n    method: "POST",\n    headers: { Authorization: \`Bearer \${process.env.VOWTRO_KEY}\` },\n    body: JSON.stringify({ email: req.user.email }),\n  });\n  res.status(answer.status).json(await answer.json());\n});`}
				/>
				<Secret
					label="2. Where the section goes on your page."
					value={`<script src="${here}/panel.js" defer></script>\n<vowtro-panel token-url="/vowtro-token"></vowtro-panel>`}
				/>
				<Secret
					label="3. In your style sheet. Text, background and font come from the page by themselves."
					value={
						"vowtro-panel {\n  accent-color: var(--your-brand);\n  border-radius: 6px;\n  height: 100%;\n}"
					}
				/>
				<p className="max-w-prose text-quiet">
					Your own icons, single pages and web fonts are explained in the integration guide.
				</p>
			</div>
		</Card>
	);
}
