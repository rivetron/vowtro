import type { SystemInput } from "../SystemForm.tsx";

type Recipe = {
	/** What to paste, and where the tool shows it. */
	ask: string;
	config: (key: string) => NonNullable<SystemInput["config"]>;
	/** Something the person should know before it deletes. */
	note?: string;
};
export type Tool = { name: string; data: string[]; recipe?: Recipe };

const bearer = (key: string) => ({ Authorization: `Bearer ${key}` });
const json = (v: unknown) => JSON.stringify(v);

/**
 * Tools companies commonly share personal data with. A recipe follows the tool's public API documentation as
 * read on 2026-12-26. None has been run against a real account yet, and the form says so.
 */
export const TOOLS: Record<string, Tool[]> = {
	"AI tools": [
		{ name: "ChatGPT", data: ["whatever people paste or upload"] },
		{ name: "Claude", data: ["whatever people paste or upload"] },
		{ name: "Gemini", data: ["whatever people paste or upload"] },
		{ name: "Microsoft Copilot", data: ["whatever people paste or upload"] },
		{ name: "Perplexity", data: ["whatever people paste or upload"] },
		{ name: "Cursor", data: ["code and test data"] },
		{ name: "AI meeting notes", data: ["voices", "transcripts"] },
		{ name: "AI support bot", data: ["conversations"] },
		{ name: "OpenAI API", data: ["prompts your product sends"] },
		{ name: "Claude API", data: ["prompts your product sends"] },
	],
	"Email and messages": [
		{
			name: "Brevo",
			data: ["email", "phone"],
			recipe: {
				ask: "An API key",
				config: (key) => ({
					base_url: "https://api.brevo.com/v3",
					headers: { "api-key": key },
					find: { method: "GET", path: "/contacts/{{email}}" },
					id_field: "id",
					stop: {
						method: "PUT",
						path: "/contacts/{{email}}",
						body: json({ emailBlacklisted: true }),
					},
					stop_field: "emailBlacklisted",
					stop_value: "true",
					delete: { method: "DELETE", path: "/contacts/{{email}}" },
				}),
			},
		},
		{ name: "Mailchimp", data: ["email", "name"] },
		{ name: "Amazon SES", data: ["email"] },
		{ name: "MSG91", data: ["phone"] },
		{ name: "Twilio", data: ["phone", "messages"] },
		{ name: "WhatsApp Business", data: ["phone", "messages"] },
	],
	"Customers and sales": [
		{
			name: "HubSpot",
			data: ["email", "phone", "name", "notes"],
			recipe: {
				ask: "A private app token that can read and write contacts",
				config: (key) => ({
					base_url: "https://api.hubapi.com",
					headers: bearer(key),
					find: {
						method: "POST",
						path: "/crm/v3/objects/contacts/search",
						body: json({
							filterGroups: [
								{ filters: [{ propertyName: "email", operator: "EQ", value: "{{email}}" }] },
							],
							properties: ["email"],
							sorts: [],
							limit: 10,
							after: "0",
						}),
					},
					items_path: "results",
					id_field: "id",
					delete: {
						method: "POST",
						path: "/crm/v3/objects/contacts/gdpr-delete",
						body: json({ objectId: "{{id}}" }),
					},
				}),
				note: "It finds people by their main address only, not by extra ones on the same contact.",
			},
		},
		{ name: "Salesforce", data: ["email", "phone", "name", "notes"] },
		{ name: "Zoho CRM", data: ["email", "phone", "name", "notes"] },
		{ name: "Google Sheets", data: ["whatever is in the sheets"] },
	],
	Support: [
		{
			name: "Intercom",
			data: ["email", "name", "conversations"],
			recipe: {
				ask: "An access token",
				config: (key) => ({
					base_url: "https://api.intercom.io",
					headers: bearer(key),
					find: {
						method: "POST",
						path: "/contacts/search",
						body: json({ query: { field: "email", operator: "=", value: "{{email}}" } }),
					},
					items_path: "data",
					id_field: "id",
					delete: { method: "DELETE", path: "/contacts/{{id}}" },
				}),
			},
		},
		{ name: "Freshdesk", data: ["email", "phone", "conversations"] },
		{ name: "Zendesk", data: ["email", "phone", "conversations"] },
		{ name: "Slack", data: ["names", "messages"] },
	],
	"Analytics and ads": [
		{ name: "Google Analytics", data: ["device identifiers", "pages visited"] },
		{ name: "Mixpanel", data: ["user ID", "events"] },
		{ name: "PostHog", data: ["user ID", "events", "session recordings"] },
		{ name: "Microsoft Clarity", data: ["session recordings"] },
		{ name: "Meta ads", data: ["hashed email", "device identifiers"] },
		{ name: "Google Ads", data: ["hashed email", "device identifiers"] },
		{ name: "Sentry", data: ["IP address", "user ID"] },
	],
	"Payments and money": [
		{
			name: "Stripe",
			data: ["email", "name", "billing address"],
			recipe: {
				ask: "A restricted key that can read and write customers",
				config: (key) => ({
					base_url: "https://api.stripe.com/v1",
					headers: bearer(key),
					find: { method: "GET", path: "/customers?email={{email}}&limit=10" },
					items_path: "data",
					id_field: "id",
					delete: { method: "DELETE", path: "/customers/{{id}}" },
				}),
				note: "Deleting a customer also ends their subscriptions at once. Stripe’s search is case-sensitive.",
			},
		},
		{ name: "Razorpay", data: ["email", "phone", "payments"] },
		{ name: "Cashfree", data: ["email", "phone", "payments"] },
		{ name: "Zoho Books", data: ["name", "billing address"] },
		{ name: "Tally", data: ["name", "billing address"] },
	],
	"Your team": [
		{ name: "Google Workspace", data: ["email", "files"] },
		{ name: "Microsoft 365", data: ["email", "files"] },
		{ name: "Notion", data: ["whatever is in the pages"] },
		{ name: "Keka", data: ["employee records"] },
		{ name: "Zoho People", data: ["employee records"] },
	],
};
