import { Headline } from "@/components/animated/Headline";
import { PixelEdge } from "@/components/animated/PixelEdge";
import { Film } from "@/containers/Film";
import { FlowDemo } from "@/containers/FlowDemo";
import { Hero } from "@/containers/Hero";
import { Machine } from "@/containers/Machine";
import { MapDemo } from "@/containers/MapDemo";
import { Plans } from "@/containers/Plans";
import { Questions } from "@/containers/Questions";
import { ReadinessCheck } from "@/containers/ReadinessCheck";
import { Screens } from "@/containers/Screens";
import { Stores } from "@/containers/Stores";
import { Trust } from "@/containers/Trust";
import { BASICS, MODULES, PROMISES } from "@/data/data";

const SECTION = "page scroll-mt-8 md:scroll-mt-0 py-[clamp(3.5rem,6.5vw,6rem)]";
const HEADING = "text-[clamp(2.5rem,7vw,6rem)]";

export default function Home() {
	return (
		<>
			<Hero />
			<PixelEdge kind="to-paper" />

			<section id="example" className={SECTION}>
				<div className="grid items-center gap-x-16 gap-y-10 lg:grid-cols-[minmax(0,1.1fr)_minmax(0,1fr)]">
					<div>
						<Headline text="One request. *Seen through.*" className={HEADING} />
						<p className="lead mt-5 max-w-[24em]">
							Take back Ravi’s consent and watch the next 30 days, including the moment their data
							comes back.
						</p>
					</div>
					<div data-reveal>
						<FlowDemo />
					</div>
				</div>
			</section>
			<PixelEdge kind="line" />
			<section id="how" className={SECTION}>
				<Headline text="One machine. *Every step.*" className={HEADING} />
				<Machine />
				<Film />
			</section>
			<PixelEdge kind="line" />
			<section id="inside" className={SECTION}>
				<Headline text="Open it. *Know what to do.*" className={HEADING} />
				<Screens />
				<p className="mt-4 text-sm leading-relaxed text-muted-foreground">
					Pictures of the current build, with made-up people.
				</p>
			</section>
			<PixelEdge kind="to-ink" />
			<section id="why" className="inv bg-background text-foreground">
				<div className={SECTION}>
					<Headline text="Less by hand. *More on record.*" className={HEADING} />
					<ul className="mt-[clamp(2rem,5vw,4rem)] border-t border-border">
						{PROMISES.map((promise) => (
							<li
								key={promise.title}
								data-reveal
								className="grid gap-x-10 gap-y-5 border-b border-border py-[clamp(1.75rem,3.5vw,3rem)] lg:grid-cols-[minmax(0,1.2fr)_minmax(0,1fr)_minmax(0,1fr)]"
							>
								<h3 className="max-w-[12em] font-display text-[clamp(1.8rem,3.2vw,2.75rem)] leading-none font-extrabold tracking-[-0.06em]">
									{promise.title}
								</h3>
								<div>
									<p className="label">By hand</p>
									<p className="mt-2 leading-relaxed text-muted-foreground">{promise.today}</p>
								</div>
								<div>
									<p className="label text-accent!">With Vowtro</p>
									<p className="mt-2 leading-relaxed">{promise.vowtro}</p>
								</div>
							</li>
						))}
					</ul>
					<div data-reveal className="mt-[clamp(2rem,4vw,3rem)]">
						<h3 className="font-display text-xl font-extrabold tracking-[-0.03em]">
							The basics are in there too
						</h3>
						<ul className="mt-4 flex flex-wrap gap-2">
							{BASICS.map((basic) => (
								<li key={basic} className="rounded-full border border-border px-4 py-2 text-sm">
									{basic}
								</li>
							))}
						</ul>
					</div>
				</div>
			</section>
			<PixelEdge kind="to-paper" />
			<section id="map" className={SECTION}>
				<Headline text="Every database. *One map.*" className={HEADING} />
				<p className="lead mt-5 max-w-[32em]">
					Small services, each with its own database. New AI tools every month. Vowtro looks for new
					databases and fields every day, and asks you about each one.
				</p>
				<div data-reveal className="mt-[clamp(1.75rem,4vw,2.75rem)]">
					<MapDemo />
				</div>
				<p className="mt-4 max-w-[70ch] text-sm leading-relaxed text-muted-foreground">
					An example you can play with. Vowtro finds databases on the servers you connect. It cannot
					see tools you have not told it about, so there is a list to pick them from.
				</p>
				<Stores />
			</section>
			<PixelEdge kind="line" />
			<section id="check" className={SECTION}>
				<Headline text="Where do you *stand?*" className={HEADING} />
				<p className="lead mt-5 max-w-[30em]">
					Eight questions on the basics of India's DPDP Act and Europe's GDPR. You get a list of
					what to do next.
				</p>
				<ReadinessCheck />
			</section>
			<PixelEdge kind="line" />
			<section id="plans" className={SECTION}>
				<Headline text="Start free. *Add more later.*" className={HEADING} />
				<p className="lead mt-5 max-w-[32em]">
					Every plan has the whole map, every request, all the evidence, and{" "}
					<span className="whitespace-nowrap">sign-in</span> with Google or Microsoft. Pick one to
					see what your visitors see.
				</p>
				<Plans />
			</section>
			<PixelEdge kind="line" />
			<section id="modules" className={SECTION}>
				<Headline text="One engine, *more rules.*" className={HEADING} />
				<ul data-reveal className="mt-[clamp(1.75rem,4vw,2.75rem)] border-t border-border">
					{MODULES.map((module) => (
						<li
							key={module.title}
							className="grid gap-x-10 gap-y-2 border-b border-border py-[clamp(1.25rem,2.6vw,2rem)] lg:grid-cols-[9rem_minmax(0,1fr)_minmax(0,1.1fr)] lg:items-center"
						>
							<span className="label">{module.stage}</span>
							<h3 className="font-display text-[clamp(1.6rem,3.2vw,2.5rem)] leading-none font-extrabold tracking-[-0.06em]">
								{module.title}
							</h3>
							<p className="max-w-[58ch] leading-relaxed text-muted-foreground">{module.desc}</p>
						</li>
					))}
				</ul>
			</section>
			<PixelEdge kind="line" />
			<section id="trust" className={SECTION}>
				<Headline text="Built to be *questioned.*" className={HEADING} />
				<p className="lead mt-5 max-w-[32em]">
					A tool that can delete data has to answer to your security team first.
				</p>
				<Trust />
			</section>
			<PixelEdge kind="line" />
			<section id="questions" className={SECTION}>
				<Headline text="Asked before *you sign.*" className={HEADING} />
				<Questions />
			</section>
		</>
	);
}
