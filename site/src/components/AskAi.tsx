import type { CSSProperties } from "react";
import { Points } from "@/components/Article";
import { Arrow } from "@/components/icons/Arrow";
import { LOGOS } from "@/components/icons/logos";
import { ASK, ASSISTANTS } from "@/data/facts";

const step = (i: number) => ({ "--i": i }) as CSSProperties;

/**
 * Links that open an assistant with a question filled in. The whole question can be read first.
 * With `factsAbove` the question points at the facts on the page instead of repeating them.
 */
export function AskAi({ factsAbove, className }: { factsAbove?: boolean; className?: string }) {
	return (
		<div className={className}>
			<p className="max-w-[80ch] text-sm text-pretty leading-relaxed text-muted-foreground">
				Each link opens an assistant and asks for a business case, including what could go wrong.
			</p>
			<ul className="mt-5 grid grid-cols-2 gap-2 sm:grid-cols-4">
				{ASSISTANTS.map((a) => (
					<li key={a.name}>
						<a
							href={a.href}
							target="_blank"
							rel="noreferrer"
							className="group flex h-full flex-col justify-between gap-6 rounded-inner border border-border bg-card p-3.5 text-sm font-medium transition-[border-color,transform] duration-300 ease-out-expo hover:border-foreground/60 active:scale-[0.98]"
						>
							<span className="flex items-start justify-between">
								<svg
									viewBox="0 0 24 24"
									className="size-6 fill-current transition-colors duration-300 group-hover:fill-accent group-focus-visible:fill-accent"
									aria-hidden="true"
								>
									<path d={LOGOS[a.logo]} />
								</svg>
								<span className="text-muted-foreground transition-colors duration-300 group-hover:text-foreground">
									<Arrow />
								</span>
							</span>
							<span>
								{a.name}
								<span className="sr-only"> (opens in a new tab)</span>
							</span>
						</a>
					</li>
				))}
			</ul>
			<details className="fold mt-2 overflow-hidden rounded-inner border border-border bg-card text-sm transition-colors duration-300 hover:border-foreground/60">
				<summary className="min-h-12 px-3.5 font-medium -outline-offset-4">
					Read the question first
				</summary>
				<div>
					{/* biome-ignore lint/a11y/noNoninteractiveTabindex: it scrolls, so the keyboard has to reach it */}
					<section aria-label="The question" tabIndex={0} className="letter -outline-offset-4">
						<div className="space-y-3 border-t border-border px-3.5 pt-4 leading-relaxed">
							{ASK.opening.map((text) => (
								<p key={text}>{text}</p>
							))}
						</div>
						<div style={step(1)} className="px-3.5 py-4 leading-relaxed text-muted-foreground">
							{factsAbove ? (
								<p className="border-l-2 border-accent pl-4">{ASK.from}</p>
							) : (
								<Points items={ASK.facts} />
							)}
						</div>
						<p style={step(2)} className="px-3.5 pb-10 leading-relaxed">
							{ASK.closing}
						</p>
					</section>
				</div>
			</details>
		</div>
	);
}
