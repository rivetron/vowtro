import { Headline } from "@/components/animated/Headline";
import { Arrow } from "@/components/icons/Arrow";
import { Magnifier } from "@/components/magnifier/Magnifier";
import { DATA } from "@/data/data";

/** Ink from the top to the first edge: the promise on the left, and next to it a lens that finds one
    person's records. */
export function Hero() {
	return (
		<section id="hero" className="inv relative overflow-hidden bg-background text-foreground">
			<div className="page grid items-center gap-x-10 gap-y-10 pt-[clamp(6.5rem,9vw,8rem)] pb-[clamp(1.5rem,3vw,2.5rem)] lg:grid-cols-[minmax(0,1fr)_minmax(0,1.12fr)]">
				<div>
					<p className="label mb-5">{DATA.subtitle} · Keeps its word</p>
					<h1 className="text-[clamp(3rem,6.4vw,5.75rem)]">
						<Headline as="span" text="Privacy that runs itself." immediate className="block" />
						<Headline as="span" text="*With proof.*" immediate className="mt-1 block" />
					</h1>
					<p className="lead mt-6 max-w-[25em]">
						When someone withdraws consent, Vowtro stops the use, deletes what you approve, and
						keeps checking that it stays deleted.
					</p>
					<p className="mt-4 max-w-[46ch] text-muted-foreground">
						For software companies in any country that sell to banks and enterprises. Built for
						India's DPDP Act and Europe's GDPR, and to get you ready for SOC 2. Now looking for its
						first pilots.
					</p>
					<a href="#check" className="pill mt-8">
						Check your readiness
						<span className="disc">
							<Arrow direction="down" />
						</span>
					</a>
				</div>
				<Magnifier className="mx-auto w-full max-w-[42rem] lg:-mx-5 lg:w-auto" />
			</div>
		</section>
	);
}
