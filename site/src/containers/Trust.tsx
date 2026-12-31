import Link from "next/link";
import { Arrow } from "@/components/icons/Arrow";
import { Pixel } from "@/components/icons/Pixel";
import { TRUST } from "@/data/data";

/** Six cells in one frame. The lines are the gaps between the cells. */
export function Trust() {
	return (
		<div data-reveal className="mt-[clamp(1.75rem,4vw,2.75rem)]">
			<ul className="grid gap-px overflow-hidden rounded-card border border-border bg-border sm:grid-cols-2 lg:grid-cols-3">
				{TRUST.map((t) => (
					<li key={t.title} className="bg-background p-[clamp(1.25rem,2.6vw,2rem)]">
						<span className="grid size-14 place-items-center rounded-inner border border-border bg-card">
							<Pixel name={t.icon} className="size-[2.4375rem]" />
						</span>
						<h3 className="mt-6 font-display text-xl leading-tight font-extrabold tracking-[-0.035em]">
							{t.title}
						</h3>
						<p className="mt-2 leading-relaxed text-muted-foreground">{t.text}</p>
					</li>
				))}
			</ul>
			<Link href="/security/" className="pill mt-8">
				Read the security page
				<span className="disc">
					<Arrow />
				</span>
			</Link>
		</div>
	);
}
