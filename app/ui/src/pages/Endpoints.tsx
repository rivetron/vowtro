import { type ReactNode, useState } from "react";
import { Link } from "react-router";
import { call, useLoad } from "../api.ts";
import {
	Badge,
	Button,
	Card,
	Choices,
	Confirm,
	Dialog,
	Empty,
	Form,
	Input,
	Loaded,
	Problem,
	Secret,
	Select,
	useAction,
} from "../ui.tsx";

type Endpoint = {
	id: string;
	/** "webhook", or the key of a team tool. */
	kind: string;
	name: string;
	/** For a team tool this is only the host. */
	url: string;
	events: string[];
	last_status: string;
};
type Field = {
	key: string;
	label: string;
	hint: string;
	secret: boolean;
	options: string[] | null;
};
type Tool = {
	key: string;
	name: string;
	does: string;
	setup: string;
	fields: Field[];
	suggested: string[];
};
type Endpoints = {
	endpoints: Endpoint[];
	events: string[];
	/** The events in words, for people who never see the API. */
	event_names: Record<string, string>;
	tools: Tool[];
	tools_in_plan: boolean;
};

const useEndpoints = () => useLoad<Endpoints>("/endpoints");

/** Tools the team already works in: Vowtro posts there, and people come back here to decide. */
export function TeamTools() {
	const list = useEndpoints();
	const [adding, setAdding] = useState<Tool | null>(null);
	return (
		<Loaded from={list}>
			{(data) => {
				const connected = data.endpoints.filter((e) => e.kind !== "webhook");
				const does = [...new Set(data.tools.map((t) => t.does))];
				return (
					<>
						<Card title="Connected tools">
							<p className="mb-3 max-w-prose text-quiet">
								Your team hears about requests, incidents and broken systems where it already works.
								A message has the reference and a link, never a person’s name or data. Approving
								always happens here, after signing in.
							</p>
							{connected.length ? (
								<ul className="divide-y">
									{connected.map((e) => (
										<Row
											key={e.id}
											endpoint={e}
											title={`${data.tools.find((t) => t.key === e.kind)?.name ?? "A tool"}, ${e.name}`}
											what={`${e.events.length} of ${data.events.length} events · ${e.url}`}
											question="Disconnect this tool?"
											remove="Disconnect"
											reload={list.reload}
										/>
									))}
								</ul>
							) : (
								<Empty title="No tools yet" />
							)}
						</Card>
						<Card
							title="Connect a tool"
							action={
								!data.tools_in_plan && (
									<Badge tone="quiet">With Growth, or as an add-on to Starter</Badge>
								)
							}
						>
							{data.tools.length === 0 && (
								<p className="max-w-prose">
									Posting to Slack, Microsoft Teams and others is part of the commercial edition.
								</p>
							)}
							<div className="grid gap-5">
								{does.map((d) => (
									<div key={d}>
										<p className="text-quiet">{d}</p>
										<div className="mt-2 flex flex-wrap gap-2">
											{data.tools
												.filter((t) => t.does === d)
												.map((t) => (
													<Button
														key={t.key}
														look="plain"
														disabled={!data.tools_in_plan}
														onClick={() => setAdding(t)}
													>
														{t.name}
													</Button>
												))}
										</div>
									</div>
								))}
							</div>
							<p className="mt-5 max-w-prose text-sm text-quiet">
								Your team uses something else? Zapier, Make and n8n can start from one of our{" "}
								<Link to="?tab=webhooks" className="text-link underline underline-offset-4">
									webhooks
								</Link>
								, which every plan has.
							</p>
						</Card>
						{adding && (
							<Connect
								tool={adding}
								names={data.event_names}
								events={data.events}
								onClose={() => setAdding(null)}
								onDone={list.reload}
							/>
						)}
					</>
				);
			}}
		</Loaded>
	);
}

function Connect({
	tool,
	events,
	names,
	onClose,
	onDone,
}: {
	tool: Tool;
	events: string[];
	names: Record<string, string>;
	onClose: () => void;
	onDone: () => Promise<void>;
}) {
	const [name, setName] = useState("");
	const [fields, setFields] = useState<Record<string, string>>(
		Object.fromEntries(tool.fields.map((f) => [f.key, f.options?.[0] ?? ""]))
	);
	const [chosen, setChosen] = useState(tool.suggested);
	const set = (key: string) => (v: string) => setFields((now) => ({ ...now, [key]: v }));
	return (
		<Dialog title={`Connect ${tool.name}`} onClose={onClose}>
			<Form
				submit="Connect"
				onSubmit={async () => {
					await call("POST", "/endpoints", { kind: tool.key, name, fields, events: chosen });
					await onDone();
					onClose();
				}}
			>
				<p className="max-w-prose text-quiet">{tool.setup}</p>
				{tool.fields.map((f) =>
					f.options ? (
						<Select
							key={f.key}
							label={f.label}
							options={Object.fromEntries(f.options.map((o) => [o, o]))}
							value={fields[f.key]}
							onChange={set(f.key)}
						/>
					) : (
						<Input
							key={f.key}
							label={f.label}
							hint={f.hint}
							type={f.secret ? "password" : "text"}
							autoComplete="off"
							required
							value={fields[f.key]}
							onChange={set(f.key)}
						/>
					)
				)}
				<Input
					label="Name"
					hint="How you will recognise it in this list, such as #privacy."
					required
					maxLength={80}
					value={name}
					onChange={setName}
				/>
				<Choices
					legend="Send when"
					required
					options={Object.fromEntries(events.map((e) => [e, names[e] ?? e]))}
					value={chosen}
					onChange={setChosen}
				/>
				<p className="max-w-prose text-sm text-quiet">
					We built this from {tool.name}’s documentation and have not run it on a live account yet.
					Send a test after connecting.
				</p>
			</Form>
		</Dialog>
	);
}

export function Webhooks() {
	const list = useEndpoints();
	const [adding, setAdding] = useState(false);
	const [url, setUrl] = useState("");
	const [events, setEvents] = useState<string[]>([]);
	const [secret, setSecret] = useState("");
	const close = () => {
		setAdding(false);
		setSecret("");
		setUrl("");
		setEvents([]);
	};
	return (
		<Card title="Webhooks" action={<Button onClick={() => setAdding(true)}>New webhook</Button>}>
			<p className="mb-3 max-w-prose text-quiet">
				Vowtro calls these addresses when something happens. The messages carry request references,
				never personal data.
			</p>
			<Loaded from={list}>
				{(data) => {
					const hooks = data.endpoints.filter((e) => e.kind === "webhook");
					return (
						<>
							{hooks.length ? (
								<ul className="divide-y">
									{hooks.map((e) => (
										<Row
											key={e.id}
											endpoint={e}
											title={e.url}
											what={e.events.join(", ")}
											question="Remove this webhook?"
											remove="Remove"
											reload={list.reload}
										/>
									))}
								</ul>
							) : (
								<Empty title="No webhooks yet" />
							)}
							{adding && (
								<Dialog title="New webhook" onClose={close}>
									{secret ? (
										<Secret
											label="Copy this signing secret now. It is not shown again."
											value={secret}
										/>
									) : (
										<Form
											submit="Add webhook"
											onSubmit={async () => {
												setSecret(
													(await call<{ secret: string }>("POST", "/endpoints", { url, events }))
														.secret
												);
												await list.reload();
											}}
										>
											<Input
												label="Address"
												type="url"
												placeholder="https://example.com/vowtro-events"
												required
												value={url}
												onChange={setUrl}
											/>
											<Choices
												legend="Send when"
												required
												options={Object.fromEntries(data.events.map((e) => [e, e]))}
												value={events}
												onChange={setEvents}
											/>
										</Form>
									)}
								</Dialog>
							)}
						</>
					);
				}}
			</Loaded>
		</Card>
	);
}

function Row({
	endpoint: e,
	title,
	what,
	question,
	remove,
	reload,
}: {
	endpoint: Endpoint;
	title: string;
	what: ReactNode;
	question: string;
	remove: string;
	reload: () => Promise<void>;
}) {
	return (
		<li className="flex flex-wrap items-center justify-between gap-3 py-3">
			<div className="min-w-0">
				<p className="font-semibold wrap-anywhere">{title}</p>
				<p className="text-sm wrap-anywhere text-quiet">
					{what} · {e.last_status || "nothing sent yet"}
				</p>
			</div>
			<div className="flex flex-wrap items-center gap-2">
				<TryIt id={e.id} onDone={reload} />
				<Confirm
					question={question}
					onYes={async () => {
						await call("DELETE", `/endpoints/${e.id}`);
						await reload();
					}}
				>
					{remove}
				</Confirm>
			</div>
		</li>
	);
}

/** Sends an event called "test" and says at once how the other side answered. */
function TryIt({ id, onDone }: { id: string; onDone: () => Promise<void> }) {
	const { busy, error, run } = useAction();
	return (
		<>
			<Problem text={error} />
			<Button
				look="plain"
				busy={busy}
				onClick={() =>
					run(async () => {
						await call("POST", `/endpoints/${id}/test`);
						await onDone();
					})
				}
			>
				Send a test
			</Button>
		</>
	);
}
