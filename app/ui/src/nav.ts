import type { IconName } from "./icons.tsx";

type NavItem = {
	to: string;
	label: string;
	/** Also the page's name in usage analytics. */
	page: IconName;
	/** Hidden while this module is off. */
	module?: string;
};
type NavGroup = { name: string; items: NavItem[] };

export const NAV: NavGroup[] = [
	{
		name: "Work",
		items: [
			{ to: "/", label: "Overview", page: "overview" },
			{ to: "/requests", label: "Requests", page: "requests" },
			{ to: "/incidents", label: "Incidents", page: "incidents", module: "incidents" },
		],
	},
	{
		name: "Data",
		items: [
			{ to: "/map", label: "Data map", page: "map" },
			{ to: "/consent", label: "Consent", page: "consent", module: "consent" },
			{ to: "/vendors", label: "Vendors", page: "vendors", module: "vendors" },
		],
	},
	{
		name: "Website",
		items: [
			{ to: "/cookies", label: "Cookie banner", page: "cookies", module: "cookies" },
			{ to: "/privacy-notice", label: "Privacy notice", page: "notice", module: "notice" },
			{ to: "/languages", label: "Languages", page: "languages" },
		],
	},
	{
		name: "Proof",
		items: [
			{ to: "/evidence", label: "Evidence", page: "evidence" },
			{ to: "/records", label: "GDPR records", page: "records", module: "gdpr" },
			{ to: "/controls", label: "SOC 2 readiness", page: "controls", module: "soc2" },
		],
	},
	{
		name: "Setup",
		items: [
			{ to: "/flags", label: "Feature flags", page: "flags", module: "flags" },
			{ to: "/settings", label: "Settings", page: "settings" },
		],
	},
];

const at = (pathname: string) => `/${pathname.split("/")[1] ?? ""}`;

export const groupOf = (pathname: string) =>
	NAV.find((g) => g.items.some((n) => n.to === at(pathname)))?.name;

/** The name a page is counted under. Record IDs never leave the address bar. */
export function pageOf(pathname: string) {
	if (pathname.startsWith("/requests/")) return "request";
	return NAV.flatMap((g) => g.items).find((n) => n.to === pathname)?.page;
}
