import { useState } from "react";
import { Link } from "react-router";
import { call, useLoad } from "../api.ts";
import { useSession } from "../session.ts";
import { Badge, Button, Card, Empty, Form, Input, Loaded, Secret } from "../ui.tsx";
import { time } from "../words.ts";
import { SwitchOn } from "./SwitchOn.tsx";

const CAN = [
	"Count what needs attention now",
	"Read the data map: systems, kinds of data, reasons and where data goes",
	"List the latest requests with their status and due date",
	"Follow each step of a request, system by system",
];
const CANNOT = [
	"See who a request is about, or what they wrote",
	"See the data in your systems",
	"Approve a deletion, or change anything else",
];

/** Everything needed to let Claude or another assistant read the map and the requests. */
export function AssistantSetup() {
	const { modules } = useSession();
	return (
		<>
			<Card title="Ask an AI assistant about your privacy work" action={<SwitchOn module="ai" />}>
				<p className="max-w-prose text-quiet">
					Claude and other assistants can look things up in Vowtro. Ask “Which requests are due this
					week?” or “Where do we keep phone numbers?” and the answer comes from here. They connect
					through MCP.
				</p>
				<div className="mt-5 grid gap-x-8 gap-y-5 sm:grid-cols-2">
					<Points title="It can" items={CAN} />
					<Points title="It cannot" items={CANNOT} />
				</div>
				<p className="mt-5 max-w-prose text-sm text-quiet">
					What it reads goes to the company that runs the assistant, so pick one you trust with the
					names of your systems.
				</p>
			</Card>
			{modules.ai && <Connect />}
		</>
	);
}

const Points = ({ title, items }: { title: string; items: string[] }) => (
	<section>
		<h3 className="text-base">{title}</h3>
		<ul className="mt-1.5 grid list-disc gap-1 ps-5">
			{items.map((i) => (
				<li key={i}>{i}</li>
			))}
		</ul>
	</section>
);

type Key = {
	id: string;
	name: string;
	scopes: string[];
	last_used_at: string | null;
	revoked_at: string | null;
};

function Connect() {
	const list = useLoad<{ keys: Key[] }>("/keys");
	const [name, setName] = useState("Claude");
	const [secret, setSecret] = useState("");
	const address = `${window.location.origin}/mcp`;
	return (
		<>
			<Card title="Connect one">
				{secret ? (
					<div className="grid gap-5">
						<p className="max-w-prose">The key below is only shown now. Keep it like a password.</p>
						<Secret
							label="Claude Code: run this once in a terminal."
							value={`claude mcp add --transport http vowtro ${address} --header "Authorization: Bearer ${secret}"`}
						/>
						<Secret
							label="Any other assistant: add a remote MCP server with this address and header."
							value={`${address}\nAuthorization: Bearer ${secret}`}
						/>
						<div>
							<Button look="plain" onClick={() => setSecret("")}>
								Connect another
							</Button>
						</div>
					</div>
				) : (
					<Form
						submit="Create its key"
						onSubmit={async () => {
							const key = await call<{ secret: string }>("POST", "/keys", {
								name,
								scopes: ["ai:read"],
							});
							setSecret(key.secret);
							await list.reload();
						}}
					>
						<Input
							label="Which assistant, or whose?"
							hint="Give each its own key, so you can take one back without the others."
							required
							value={name}
							onChange={setName}
						/>
						<p className="max-w-prose text-sm text-quiet">
							It has to be able to send a key. Assistants that only connect by signing in cannot use
							Vowtro yet.
						</p>
					</Form>
				)}
			</Card>
			<Card
				title="Connected"
				action={
					<Link className="text-link underline underline-offset-4" to="/settings?tab=keys">
						Take a key back
					</Link>
				}
			>
				<Loaded from={list}>
					{({ keys }) => {
						const theirs = keys.filter((k) => !k.revoked_at && k.scopes.includes("ai:read"));
						if (!theirs.length) return <Empty title="No assistant yet" />;
						return (
							<ul className="divide-y">
								{theirs.map((k) => (
									<li
										key={k.id}
										className="flex flex-wrap items-center justify-between gap-x-4 gap-y-1 py-3"
									>
										<span className="font-semibold">{k.name}</span>
										{k.last_used_at ? (
											<Badge tone="good">Last asked {time(k.last_used_at)}</Badge>
										) : (
											<Badge tone="quiet">Has not asked anything yet</Badge>
										)}
									</li>
								))}
							</ul>
						);
					}}
				</Loaded>
			</Card>
		</>
	);
}
