import type {
	ControlState,
	Handling,
	Kind,
	LegalBasis,
	Role,
	Safeguard,
	Status,
	Task,
} from "./api.ts";

export const KIND: Record<Kind, string> = {
	withdrawal: "Consent withdrawal",
	erasure: "Deletion",
	access: "Access",
	correction: "Correction",
	grievance: "Grievance",
	nomination: "Nomination",
	restriction: "Restriction",
	portability: "Portability",
	objection: "Objection",
};

/** Rights that only GDPR gives. */
const GDPR_KINDS: string[] = ["restriction", "portability", "objection"];
/** Leaves out what only one law offers, unless its module is on. */
export const kindsFor = (words: Record<Kind, string>, on: Record<string, boolean>) =>
	Object.fromEntries(
		Object.entries(words).filter(([k]) =>
			GDPR_KINDS.includes(k) ? on.gdpr : k !== "nomination" || on.dpdp
		)
	);
/** These stop some uses of the data, so a person can say which. */
export const namesUses = (k: Kind) => ["withdrawal", "restriction", "objection"].includes(k);

export const BASIS: Record<LegalBasis, string> = {
	"": "Not decided yet",
	consent: "Consent",
	contract: "A contract with the person",
	legal_obligation: "A law requires it",
	vital_interests: "Protecting someone’s life",
	public_task: "A task in the public interest",
	legitimate_interests: "Legitimate interests",
};

export const SAFEGUARD: Record<Safeguard, string> = {
	"": "None yet",
	adequacy: "Adequacy decision",
	contract_clauses: "Standard contractual clauses",
	binding_rules: "Binding corporate rules",
	other: "Something else, in the contract",
};

export const CONTROL: Record<ControlState, string> = {
	in_place: "In place",
	gap: "Gap",
	due: "Review due",
	todo: "Not looked at",
	not_used: "Does not apply",
	off: "Not checked",
};

export const STATUS: Record<Status, string> = {
	received: "Needs identity check",
	working: "Checking systems",
	awaiting_approval: "Needs approval",
	deleting: "Deleting",
	monitoring: "Watching for returns",
	in_review: "Needs an answer",
	completed: "Completed",
	closed: "Closed",
};

export const TASK: Record<Task["status"], string> = {
	pending: "Waiting",
	done: "Done",
	failed: "Failed",
	needs_person: "Needs a person",
	kept: "Kept",
	cancelled: "Not needed",
};

export const HANDLING: Record<Handling | "", string> = {
	delete: "Deleted with its row",
	empty: "Emptied",
	mask: "Masked",
	keep: "Kept",
	"": "Not covered. A deletion leaves it behind",
};

export const IDENTITY = {
	email: "Email address",
	phone: "Phone number",
	external_id: "Your own ID",
};

export const ROLE: Record<Role, string> = {
	viewer: "Viewer",
	approver: "Approver",
	admin: "Admin",
};

export const SOURCE: Record<string, string> = {
	public: "Request form",
	staff: "Your team",
	api: "API",
	restore: "Restore check",
	page: "Consent page",
	choices: "My choices",
	email: "Email",
	whatsapp: "WhatsApp",
	import: "Older list",
};

export const count = (n: number, one: string, many = `${one}s`) => `${n} ${n === 1 ? one : many}`;

const dateOnly = new Intl.DateTimeFormat("en-IN", {
	day: "numeric",
	month: "short",
	year: "numeric",
});
const dateTime = new Intl.DateTimeFormat("en-IN", {
	day: "numeric",
	month: "short",
	year: "numeric",
	hour: "numeric",
	minute: "2-digit",
});
export const day = (s: string) => dateOnly.format(new Date(s));
export const time = (s: string) => dateTime.format(new Date(s));

/** A length of time in words, such as 1 hour. */
export const span = (seconds: number) =>
	seconds % 3600 === 0
		? count(seconds / 3600, "hour")
		: seconds % 60 === 0
			? count(seconds / 60, "minute")
			: count(seconds, "second");

/** Time left, such as 59:07. */
export const clock = (seconds: number) =>
	[Math.floor(seconds / 3600), Math.floor(seconds / 60) % 60, seconds % 60]
		.slice(seconds < 3600 ? 1 : 0)
		.map((n) => String(n).padStart(2, "0"))
		.join(":");

const relative = new Intl.RelativeTimeFormat("en", { numeric: "auto" });
export function away(s: string) {
	const minutes = (Date.parse(s) - Date.now()) / 60_000;
	if (Math.abs(minutes) < 60) return relative.format(Math.round(minutes), "minute");
	if (Math.abs(minutes) < 48 * 60) return relative.format(Math.round(minutes / 60), "hour");
	return relative.format(Math.round(minutes / 1440), "day");
}
