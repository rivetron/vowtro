import { useCallback, useEffect, useRef, useState } from "react";
import type { Theme } from "./theme.ts";

export type Role = "viewer" | "approver" | "admin";
export type User = {
	id: string;
	email: string;
	name: string;
	role: Role;
	disabled: boolean;
	two_step: boolean;
	created_at: string;
	has_password: boolean;
	/** They have signed in with the company's provider. */
	sso: boolean;
	/** They did so this time. */
	by_sso: boolean;
};
export type Session = {
	needs_setup: boolean;
	user: User | null;
	theme: Theme;
	modules: Record<string, boolean>;
	version: string;
	/** The commercial one holds the paid parts. The community one is free software. */
	edition: "community" | "commercial";
	/** Where the source of this version is. */
	source_url: string;
	/** The request form and the notice carry "Protected by Vowtro". */
	mark: boolean;
	/** So do the cookie banner and the consent pages. */
	consent_mark: boolean;
	notice_url: string;
	/** This person's role cannot do without two-step sign-in. */
	two_step_needed: boolean;
	/** There when people can sign in with the company's own account. */
	sso?: { name: string; only: boolean };
	/** Only inside the customer's own platform. `user.role` is then what they may do right now. */
	panel?: { platform: string; own_role: Role; confirmed: boolean; about_person: boolean };
};
/** Counts of what needs a person, and of how things are. */
export type Overview = {
	requests_waiting: number;
	watching: number;
	overdue: number;
	done_30_days: number;
	systems: number;
	systems_failing: number;
	suggestions: number;
	databases_not_on_map: number;
	fields_not_covered: number;
	systems_without_purpose: number;
	incidents_open: number;
	vendors_without_contract: number;
	notice_outdated: boolean;
	/** Minutes that due work has been waiting, once that is too long. */
	work_waits_minutes: number;
	/** Someone holds back every deletion that has not begun. */
	deletions_paused: { reason: string; by: string; at: string } | null;
	/** How the last backup of Vowtro itself went, where a backup container runs. */
	backup: {
		at: string;
		success: string | null;
		error: string;
		bytes: number;
		tried: number | null;
		away: boolean;
	} | null;
	/** No mail server is set. */
	no_email: boolean;
	purposes: number;
	requests: number;
	record_gaps: number;
	controls_open: number;
};
export type Risk = "unlikely" | "risk" | "high";
/** What a law asks for after a breach. The server decides which steps apply. */
export type IncidentStep = {
	key: string;
	label: string;
	when: string;
	due: string | null;
	done: string | null;
	needed: boolean;
};
export type Incident = {
	id: string;
	title: string;
	description: string;
	people_affected: string;
	consequences: string;
	measures: string;
	discovered_at: string;
	resolved_at: string | null;
	risk: Risk | "";
	risk_reason: string;
	late_reason: string;
	steps: IncidentStep[];
};
export type Safeguard = "" | "adequacy" | "contract_clauses" | "binding_rules" | "other";
export type Vendor = {
	id: string;
	name: string;
	website: string;
	data_shared: string;
	purpose: string;
	contract: "missing" | "requested" | "signed";
	renews_on: string | null;
	/** Two letters, such as DE. */
	country: string;
	safeguard: Safeguard;
	purposes: string[];
};
export type Controller = {
	name: string;
	address: string;
	contact: string;
	officer: string;
	representative: string;
	security: string;
};
export type Activity = Purpose & {
	data: string[];
	systems: string[];
	recipients: { name: string; country: string; outside: boolean; safeguard: string }[];
	retention: string[];
};
export type Records = {
	controller: Controller;
	activities: Activity[];
	gaps: { text: string; page: string }[];
};
export type Review = {
	state: "working" | "gap" | "not_used";
	owner: string;
	note: string;
	link: string;
	reviewed_by: string;
	reviewed_at: string;
};
export type ControlState = "in_place" | "gap" | "due" | "todo" | "not_used" | "off";
export type Control = {
	key: string;
	group: string;
	name: string;
	proof: string;
	criteria: string[];
	/** Months between reviews. Zero means Vowtro checks it by itself. */
	every: number;
	state: ControlState;
	detail: string;
	at: string | null;
	next: string | null;
	review: Review | null;
};
export type ControlList = {
	scope: string[];
	controls: Control[];
	in_place: number;
	counted: number;
	open: number;
};
export type Kind =
	| "withdrawal"
	| "erasure"
	| "access"
	| "correction"
	| "grievance"
	| "nomination"
	| "restriction"
	| "portability"
	| "objection";
export type Status =
	| "received"
	| "working"
	| "awaiting_approval"
	| "deleting"
	| "monitoring"
	| "in_review"
	| "completed"
	| "closed";
export type Request = {
	id: string;
	ref: string;
	kind: Kind;
	status: Status;
	source: string;
	person: string;
	purposes: string[];
	round: number;
	verified_note: string;
	verified_at: string | null;
	due_at: string;
	outcome: string;
	closed_at: string | null;
	created_at: string;
	attention: boolean;
	extended_at: string | null;
	extension_reason: string;
	/** When the person said from their own inbox that it is theirs. */
	confirmed_at: string | null;
	/** When an approved deletion starts. Until then it can be cancelled. */
	waits_until: string | null;
};
/** What a deletion does in one table. "keep" means that its rows only lead to others. */
export type Part = { table: string; action: "delete" | "clear" | "keep"; rows: number };
export type Task = {
	id: string;
	system_id: string;
	system: string;
	kind: string;
	round: number;
	action: "stop" | "preview" | "delete" | "recheck" | "recheck_use" | "copy";
	label: string;
	status: "pending" | "done" | "failed" | "needs_person" | "kept" | "cancelled";
	found: number | null;
	detail: string;
	error: string;
	run_at: string;
	finished_at: string | null;
	/** Vowtro can look there for itself, so a deletion by hand is checked. */
	looks: boolean;
	parts: Part[] | null;
};
export type Evidence = {
	seq: number;
	at: string;
	request_id: string | null;
	actor: string;
	type: string;
	summary: string;
	data: Record<string, unknown>;
	hash: string;
};
export type Proposal = {
	system_id: string;
	system: string;
	kind: string;
	found: number | null;
	status: Task["status"];
	detail: string;
	error: string;
	allow_delete: boolean;
	hold_reason: string;
	other_uses: string[];
	uncovered: string[];
	kept: FieldRule[] | null;
	looks: boolean;
	parts: Part[] | null;
};
export type Subject = { email?: string; phone?: string; external_id?: string };
export type RequestDetail = Request & {
	message: string;
	subject: Subject | null;
	tasks: Task[];
	evidence: Evidence[];
	proposal: Proposal[] | null;
	not_included: string[] | null;
	agreed_again: string[] | null;
	/** Vowtro can email the person when this is finished. */
	tells_person: boolean;
	/** How long an approved deletion waits before it starts. */
	cancel_seconds: number;
	/** The copy that waits for the person. */
	file: FileState | null;
};
export type FileState = { expires_at: string; opened_at: string | null; locked: boolean };
/** What the team gives the person, so that they can open their file. */
export type Handed = { code: string; link: string; until: string };
/** What someone checks before a person gets their data. */
export type PersonCopy = {
	systems: { id: string; name: string; tables: { table: string; rows: unknown[] }[] }[];
	uses: { name: string; description: string }[];
	shared_with: { name: string; data: string; for: string }[];
	agreed: { use: string; from: string; until: string | null }[];
	left_out: string[];
};
export type LegalBasis =
	| ""
	| "consent"
	| "contract"
	| "legal_obligation"
	| "vital_interests"
	| "public_task"
	| "legitimate_interests";
export type Purpose = {
	id: string;
	key: string;
	name: string;
	description: string;
	legal_basis: LegalBasis;
	basis_note: string;
	people: string;
	assessment: "" | "not_needed" | "done";
	assessment_note: string;
};
/** Which settings a kind of system has. */
export type SystemForm = "tables" | "keys" | "topics" | "series" | "http" | "webhook" | "manual";
/** One product that Vowtro can work with. */
export type SystemKind = {
	id: string;
	name: string;
	group: string;
	form: SystemForm;
	/** An example of its connection address. */
	address: string;
	note: string;
	/** Built from the maker's documentation, and never run against a real one. */
	untried: boolean;
	/** Other names people search for. */
	words: string;
	/** Reached through the Java bridge. */
	bridge: boolean;
	lists: boolean;
	keyed: boolean;
	/** Vowtro can look at what its columns hold, when that is allowed. */
	looks: boolean;
};
export type Handling = "delete" | "empty" | "mask" | "keep";
/** What a deletion does to a field. An empty handling means nobody has decided. */
export type FieldRule = {
	field: string;
	handling: Handling | "";
	reason: string;
	table: "delete" | "clear" | "";
};
export type System = {
	id: string;
	name: string;
	kind: string;
	product: string;
	form: SystemForm;
	description: string;
	identity: "email" | "phone" | "external_id";
	data_fields: string[];
	retention: string;
	hold_reason: string;
	allow_delete: boolean;
	health: "unknown" | "ok" | "failing";
	health_error: string;
	/** Statements that would make it faster to search. */
	advice: string[];
	/** What the database does by itself when rows are deleted. */
	cautions: string[];
	/** Days until its own backups are gone. */
	backup_days: number | null;
	look_inside: boolean;
	looked_inside_at: string | null;
	checked_at: string | null;
	purposes: string[];
	links_to: string[];
	/** The service, team or kind of tool it belongs to. */
	area: string;
	/** When its column names were last read. */
	described_at: string | null;
	/** Steps that are due now, and checks still to come. */
	working: number;
	watching: number;
	server: string;
	database: string;
	/** It can tell the other systems your own ID for a person. */
	gives_id: boolean;
	fields: FieldRule[] | null;
};

/** The answer to "is the evidence unchanged?" */
export type Verification = {
	ok: boolean;
	entries: number;
	head: string;
	broken_at?: number;
	/** The newest entry that an outside timestamp covers. */
	stamped?: number;
	stamp_problem?: string;
};
export type Stamp = { seq: number; hash: string; at: string; signer: string; trusted: boolean };
export type Stamps = { service: { url: string; error: string }; stamps: Stamp[] };

/** A field or a whole database that is not on the map yet. */
export type Suggestion = {
	id: string;
	kind: "field" | "database";
	system_id: string;
	system: string;
	field: string;
	reason: string;
	link_column: string;
	found_at: string;
	table: FieldRule["table"];
	handling: Handling | "";
};

export class ApiError extends Error {
	status: number;
	/** Tells apart errors with the same status, such as a sign-in that needs its second step. */
	code: string;
	constructor(status: number, message: string, code = "") {
		super(message);
		this.status = status;
		this.code = code;
	}
}

export const sentence = (s: string) => {
	const t = s.charAt(0).toUpperCase() + s.slice(1);
	return /[.!?]$/.test(t) ? t : `${t}.`;
};

/** Browsers hold back cookies inside another site, so there a token goes with each call. It is never stored. */
export const panel: { token: string; renew?: () => Promise<void> } = { token: "" };

async function send(method: string, path: string, body?: unknown): Promise<Response> {
	const headers: Record<string, string> = {};
	if (body !== undefined) headers["Content-Type"] = "application/json";
	const go = () => {
		if (panel.token) headers.Authorization = `Bearer ${panel.token}`;
		return fetch(`/api/v1${path}`, {
			method,
			headers,
			body: body === undefined ? undefined : JSON.stringify(body),
		});
	};
	try {
		const res = await go();
		if (res.status !== 401 || !panel.renew) return res;
		await panel.renew();
		return await go();
	} catch {
		throw new ApiError(0, "Could not reach the server. Check your connection and try again.");
	}
}

export async function call<T = unknown>(method: string, path: string, body?: unknown): Promise<T> {
	const res = await send(method, path, body);
	if (!res.ok) await refuse(res, path);
	return (await res.json().catch(() => null)) as T;
}

async function refuse(res: Response, path: string): Promise<never> {
	const data = await res.json().catch(() => null);
	// An expired session sends the app back to the sign-in page.
	if (res.status === 401 && path !== "/login" && path !== "/sso/code")
		window.dispatchEvent(new Event("signed-out"));
	// Someone's role was raised while they had the app open.
	if (data?.code === "two_step_missing") window.dispatchEvent(new Event("two-step-missing"));
	throw new ApiError(
		res.status,
		sentence(data?.error ?? `The server answered with status ${res.status}`),
		data?.code
	);
}

/** Saves a file that a plain link cannot fetch: in the panel, which sends a token, or with a body. */
export async function save(path: string, body?: unknown) {
	const res = await send(body === undefined ? "GET" : "POST", path, body);
	if (!res.ok) await refuse(res, path);
	const url = URL.createObjectURL(await res.blob());
	const name = /filename="(.+)"/.exec(res.headers.get("Content-Disposition") ?? "")?.[1];
	Object.assign(document.createElement("a"), { href: url, download: name ?? "vowtro" }).click();
	setTimeout(() => URL.revokeObjectURL(url), 60_000);
}

export const message = (e: unknown) => (e instanceof Error ? e.message : String(e));

/** Changes part of a system and leaves its connection as it is. */
export function change(s: System, next: Partial<System>) {
	const { name, kind, description, identity, data_fields, retention, hold_reason } = s;
	const { allow_delete, purposes, links_to, area } = s;
	const now = { name, kind, description, identity, data_fields, retention, hold_reason };
	return call<System>("PUT", `/systems/${s.id}`, {
		...now,
		allow_delete,
		purposes,
		links_to,
		area,
		...next,
	});
}

/** Loads a path, and again every `every` milliseconds while the tab is visible. */
export function useLoad<T>(path: string | null, every?: number) {
	const [data, setData] = useState<T | null>(null);
	const [error, setError] = useState("");
	const latest = useRef(0);
	const reload = useCallback(async () => {
		if (!path) return;
		const turn = ++latest.current;
		try {
			const next = await call<T>("GET", path);
			// A slow older answer must not replace a newer one.
			if (turn !== latest.current) return;
			setData(next);
			setError("");
		} catch (e) {
			if (turn === latest.current) setError(message(e));
		}
	}, [path]);
	useEffect(() => {
		setData(null);
		reload();
		return () => {
			latest.current++;
		};
	}, [reload]);
	useEffect(() => {
		if (!every) return;
		const timer = setInterval(() => {
			if (document.visibilityState === "visible") reload();
		}, every);
		return () => clearInterval(timer);
	}, [every, reload]);
	return { data, error, reload };
}
