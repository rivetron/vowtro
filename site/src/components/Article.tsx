import type { ReactNode } from "react";
import { Headline } from "@/components/animated/Headline";

/** A page of text: a headline, a first line, and parts with their names on the left. */
export function Article({
	label,
	title,
	lead,
	children,
}: {
	label: string;
	title: string;
	lead: ReactNode;
	children: ReactNode;
}) {
	return (
		<article className="page pt-[clamp(7rem,12vw,10rem)] pb-[clamp(3.5rem,6.5vw,6rem)]">
			<p className="label mb-5">{label}</p>
			<Headline as="h1" text={title} immediate className="text-[clamp(2.5rem,7vw,6rem)]" />
			<p className="lead mt-5 max-w-[32em]">{lead}</p>
			<div className="mt-[clamp(2rem,5vw,4rem)] border-t border-border">{children}</div>
		</article>
	);
}

export function Part({ title, children }: { title: string; children: ReactNode }) {
	return (
		<section className="grid gap-x-10 gap-y-4 border-b border-border py-[clamp(1.5rem,3vw,2.5rem)] lg:grid-cols-[minmax(0,1fr)_minmax(0,2fr)]">
			<h2 className="font-display text-[clamp(1.5rem,2.4vw,2rem)] leading-[1.05] font-extrabold tracking-[-0.05em]">
				{title}
			</h2>
			<div className="min-w-0 max-w-[70ch] leading-relaxed">{children}</div>
		</section>
	);
}

export const Points = ({ items }: { items: readonly string[] }) => (
	<ul className="space-y-2.5">
		{items.map((item) => (
			<li
				key={item}
				className="relative pl-6 before:absolute before:top-[0.55em] before:left-0 before:size-2 before:bg-accent"
			>
				{item}
			</li>
		))}
	</ul>
);
