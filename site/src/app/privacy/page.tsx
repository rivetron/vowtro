import type { Metadata } from "next";
import { Article, Part, Points } from "@/components/Article";
import { DATA } from "@/data/data";

export const metadata: Metadata = {
	title: "Privacy",
	description: "What this website and our inbox do with your data.",
};

export default function Privacy() {
	const mail = (
		<a href={`mailto:${DATA.email}`} className="underline underline-offset-4">
			{DATA.email}
		</a>
	);
	return (
		<Article
			label="Privacy · 29 December 2026"
			title="We keep *very little.*"
			lead="This page is about this website and our inbox. A company that uses Vowtro runs it on its own server, and nothing from there reaches us."
		>
			<Part title="When you visit">
				<Points
					items={[
						"No cookies, no tracking and no analytics scripts",
						"Your answers in the readiness check stay in your browser",
						"If you choose a region for the prices, your browser remembers it. We never see it",
						"Cloudflare delivers this website. It handles your network address to do that, and to stop attacks. It shows us totals, such as how many pages were opened, and not who opened them",
					]}
				/>
			</Part>
			<Part title="When you write to us">
				<Points
					items={[
						"We get your address, your name if you give it, and what you wrote. We use it to answer you, and to follow up on what you asked",
						"Cloudflare forwards our mail, and Google keeps our inbox. Both may handle it outside your country",
						"We never sell it, and we do not add you to a mailing list",
						"If nothing came of it, we delete it after a year. If you become a customer, we keep what tax law asks for",
					]}
				/>
			</Part>
			<Part title="What you can ask for">
				<p>
					Ask us to show, correct or delete what we have about you, or take back your consent. Write
					to {mail}, also if something went wrong. A person answers within two working days. If you
					are not happy with the answer, you can complain to the data protection authority where you
					live.
				</p>
			</Part>
			<Part title="Who we are">
				<p>Vowtro is made by Rivetron, in India. We decide what happens with this data.</p>
			</Part>
		</Article>
	);
}
