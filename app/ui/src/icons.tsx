import { createContext, type ReactNode, useContext } from "react";

const PATHS = {
	overview: (
		<path d="M3.5 9.5 10 4l6.5 5.5V16a.8.8 0 0 1-.8.8H4.3a.8.8 0 0 1-.8-.8zM8 16.5v-4.5h4v4.5" />
	),
	requests: (
		<path d="M3 11.5h4l1.2 2h3.6l1.2-2h4M3 11.5 5.2 4.7a1 1 0 0 1 1-.7h7.6a1 1 0 0 1 1 .7L17 11.5V15a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1z" />
	),
	incidents: <path d="M10 3.5 17.5 16.5h-15zM10 8.5v3.5M10 14.3v.1" />,
	map: (
		<>
			<rect x="2.5" y="7.5" width="5" height="5" rx="1.2" />
			<rect x="12.5" y="3" width="5" height="5" rx="1.2" />
			<rect x="12.5" y="12" width="5" height="5" rx="1.2" />
			<path d="M7.5 10H10m2.5-4.5H11a1 1 0 0 0-1 1v7a1 1 0 0 0 1 1h1.5" />
		</>
	),
	consent: (
		<>
			<circle cx="10" cy="10" r="7" />
			<path d="m6.8 10.3 2.2 2.2 4.3-4.7" />
		</>
	),
	vendors: (
		<path d="M4 17V4.5a1 1 0 0 1 1-1h6a1 1 0 0 1 1 1V17M12 8.5h3a1 1 0 0 1 1 1V17M2.5 17h15M7 7h2M7 10h2M7 13h2" />
	),
	cookies: (
		<>
			<path d="M10 3a7 7 0 1 0 7 7 3 3 0 0 1-3.5-3.5A3 3 0 0 1 10 3z" />
			<path d="M7.5 8.5v.1M8 13v.1M12 12v.1" strokeWidth="2.2" />
		</>
	),
	notice: (
		<path d="M5 3h7l3.5 3.5V16a1 1 0 0 1-1 1H5.5a1 1 0 0 1-1-1V4a1 1 0 0 1 .5-1zM12 3v3.5h3.5M7.5 10h5M7.5 13h5" />
	),
	languages: (
		<>
			<circle cx="10" cy="10" r="7" />
			<path d="M3 10h14M10 3c2.2 2 3.2 4.4 3.2 7s-1 5-3.2 7c-2.2-2-3.2-4.4-3.2-7S7.8 5 10 3z" />
		</>
	),
	evidence: (
		<path d="M10 2.8 16 5v4.5c0 3.7-2.4 6.4-6 7.7-3.6-1.3-6-4-6-7.7V5zM7.3 9.8l2 2 3.5-3.8" />
	),
	records: (
		<path d="M4 4.5A1.5 1.5 0 0 1 5.5 3H16v14H5.5A1.5 1.5 0 0 1 4 15.5zM4 15.5A1.5 1.5 0 0 1 5.5 14H16M7.5 6.5h5M7.5 9.5h5" />
	),
	controls: (
		<path d="M3 5.5 4.3 7 7 4M3 11.5 4.3 13 7 10M10 5.5h7M10 11.5h7M10 16.5h7M3.5 16.5h3" />
	),
	flags: <path d="M4.5 17.5V3.5h9.8l-2 3.3 2 3.2H4.5" />,
	settings: (
		<>
			<path d="M3 6h7M14 6h3M3 14h3M10 14h7" />
			<circle cx="12" cy="6" r="2" />
			<circle cx="8" cy="14" r="2" />
		</>
	),
	search: (
		<>
			<circle cx="9" cy="9" r="5.5" />
			<path d="m13 13 4 4" />
		</>
	),
	menu: <path d="M3 6.5h14M3 13.5h14" />,
	more: <path d="M5 10v.1M10 10v.1M15 10v.1" strokeWidth="2.4" />,
	sidebar: (
		<>
			<rect x="3" y="4" width="14" height="12" rx="2" />
			<path d="M8 4v12" />
		</>
	),
	light: (
		<>
			<circle cx="10" cy="10" r="3.2" />
			<path d="M10 2.5v1.5M10 16v1.5M2.5 10H4M16 10h1.5M4.7 4.7l1 1M14.3 14.3l1 1M4.7 15.3l1-1M14.3 5.7l1-1" />
		</>
	),
	dark: <path d="M16.5 12A7 7 0 0 1 8 3.5 7 7 0 1 0 16.5 12z" />,
	device: <path d="M3.5 4h13a.5.5 0 0 1 .5.5V13H3V4.5a.5.5 0 0 1 .5-.5zM7.5 16.5h5M10 13v3.5" />,
	arrow: <path d="M4 10h12M11 5l5 5-5 5" />,
	plus: <path d="M10 4v12M4 10h12" />,
	user: (
		<>
			<circle cx="10" cy="6.8" r="3" />
			<path d="M4 16.5c.6-3.2 2.8-4.7 6-4.7s5.4 1.5 6 4.7" />
		</>
	),
	leave: <path d="M12 4H5a1 1 0 0 0-1 1v10a1 1 0 0 0 1 1h7M9 10h8M14 7l3 3-3 3" />,
	sort: <path d="m6.5 8 3.5-3.5L13.5 8M6.5 12l3.5 3.5 3.5-3.5" />,
	up: <path d="m5.5 12 4.5-4.5 4.5 4.5" />,
	system: (
		<>
			<ellipse cx="10" cy="5" rx="6" ry="2.5" />
			<path d="M4 5v10c0 1.4 2.7 2.5 6 2.5s6-1.1 6-2.5V5M4 10c0 1.4 2.7 2.5 6 2.5s6-1.1 6-2.5" />
		</>
	),
} satisfies Record<string, ReactNode>;

export type IconName = keyof typeof PATHS;

/** The customer's own icons in the panel, as SVG text by name. */
export const IconsContext = createContext<Record<string, string>>({});

export function Icon({ name, className = "size-5" }: { name: IconName; className?: string }) {
	const own = useContext(IconsContext)[name];
	// As a mask it takes the colour of the text around it, and nothing inside it can run.
	if (own) {
		const mask = `url("data:image/svg+xml,${encodeURIComponent(own)}") center / contain no-repeat`;
		return (
			<span
				aria-hidden="true"
				className={`inline-block shrink-0 bg-current ${className}`}
				style={{ mask }}
			/>
		);
	}
	return (
		<svg
			viewBox="0 0 20 20"
			className={`shrink-0 ${className}`}
			fill="none"
			stroke="currentColor"
			strokeWidth="1.6"
			strokeLinecap="round"
			strokeLinejoin="round"
			aria-hidden="true"
		>
			{PATHS[name]}
		</svg>
	);
}
