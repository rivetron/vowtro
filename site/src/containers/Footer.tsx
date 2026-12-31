import { AskAi } from "@/components/AskAi";
import { Headline } from "@/components/animated/Headline";
import { PixelEdge } from "@/components/animated/PixelEdge";
import { Arrow } from "@/components/icons/Arrow";
import { Brand } from "@/containers/Brand";
import { FooterLinks } from "@/containers/FooterLinks";
import { DATA } from "@/data/data";

export function Footer() {
	return (
		<>
			<PixelEdge kind="to-ink" />
			<footer className="inv bg-background text-foreground">
				<div className="page pt-[clamp(3.5rem,7vw,6rem)]">
					<Headline
						text="Make the vow. *Keep the proof.*"
						className="text-[clamp(2.75rem,8.5vw,7.5rem)]"
					/>
					<div className="mt-[clamp(1.5rem,3vw,2.5rem)] flex items-end justify-between gap-8">
						<div data-reveal>
							<p className="max-w-[48ch] text-muted-foreground">
								Vowtro is in development. We are looking for a few small software companies to shape
								the first version.
							</p>
							{DATA.email && (
								<a href={`mailto:${DATA.email}`} className="pill mt-7">
									Talk to us
									<span className="disc">
										<Arrow />
									</span>
								</a>
							)}
						</div>
						<a href="#top" aria-label="Back to top" className="circle lg" data-reveal>
							<Arrow direction="up" />
						</a>
					</div>
					<FooterLinks>
						<h2 className="font-display text-xl font-extrabold tracking-[-0.03em]">
							Ask an AI for a second opinion
						</h2>
						<AskAi className="mt-2" />
					</FooterLinks>
					<div className="flex flex-wrap items-center justify-between gap-x-8 gap-y-5 border-t border-border py-8">
						<Brand />
						<p className="order-last w-full text-sm text-muted-foreground md:order-none md:w-auto">
							This website sets no cookies and does not track its visitors.
						</p>
						<a href={DATA.parent} className="label hover:text-foreground">
							© {new Date().getFullYear()} Rivetron · {DATA.subtitle}
						</a>
					</div>
				</div>
			</footer>
		</>
	);
}
