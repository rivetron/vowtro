"use client";

import Link from "next/link";
import { usePathname } from "next/navigation";
import type { ReactNode } from "react";
import { cx } from "@/utils/tailwind";

const FACTS_PAGE = "/ai-info/";

const COLUMNS = [
	{
		title: "Product",
		links: [
			{ href: "/#how", label: "How it works" },
			{ href: "/#map", label: "Data map" },
			{ href: "/#plans", label: "Plans" },
			{ href: "/#modules", label: "Laws and standards" },
		],
	},
	{
		title: "Trust",
		links: [
			{ href: "/security/", label: "Security" },
			{ href: "/privacy/", label: "Privacy" },
			{ href: "/#questions", label: "Questions" },
			{ href: FACTS_PAGE, label: "Hey AI, learn about us" },
		],
	},
];

/** The footer's links, next to the question for an assistant. The facts page has that question itself, so it is left out there. */
export function FooterLinks({ children }: { children: ReactNode }) {
	const onFacts = usePathname().startsWith(FACTS_PAGE.slice(0, -1));
	return (
		<div
			className={cx(
				"mt-[clamp(2.5rem,5vw,4rem)] border-t border-border",
				onFacts
					? "py-[clamp(1.75rem,3vw,2.5rem)]"
					: "grid gap-x-16 gap-y-12 py-[clamp(2.5rem,5vw,4rem)] lg:grid-cols-[minmax(0,1.6fr)_minmax(0,1fr)]"
			)}
		>
			{!onFacts && <div>{children}</div>}
			<nav aria-label="Footer" className="grid grid-cols-2 gap-8">
				{COLUMNS.map((column) => (
					<div key={column.title}>
						<h2 className="label">{column.title}</h2>
						<ul className={cx("mt-3", onFacts && "lg:flex lg:flex-wrap lg:gap-x-7")}>
							{column.links
								.filter((link) => !(onFacts && link.href === FACTS_PAGE))
								.map((link) => (
									<li key={link.href}>
										<Link
											href={link.href}
											className="inline-block py-1.5 text-[0.9375rem] text-muted-foreground transition-colors duration-300 hover:text-foreground"
										>
											{link.label}
										</Link>
									</li>
								))}
						</ul>
					</div>
				))}
			</nav>
		</div>
	);
}
