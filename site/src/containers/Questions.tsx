import { QUESTIONS } from "@/data/data";

export function Questions() {
	return (
		<div data-reveal className="mt-[clamp(1.75rem,4vw,2.75rem)] border-t border-border">
			{QUESTIONS.map((item) => (
				<details key={item.q} name="questions" className="fold border-b border-border">
					<summary className="py-[clamp(1rem,2vw,1.5rem)] font-display text-[clamp(1.15rem,2vw,1.5rem)] leading-tight font-extrabold tracking-[-0.035em] transition-colors duration-300 hover:text-accent">
						{item.q}
					</summary>
					<div>
						<p className="max-w-[68ch] pb-[clamp(1.25rem,2.4vw,1.75rem)] leading-relaxed text-muted-foreground">
							{item.a}
						</p>
					</div>
				</details>
			))}
		</div>
	);
}
