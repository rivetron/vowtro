"use client";

import { useEffect, useState } from "react";

const PHRASE = "forget me";
const wait = (ms: number) => new Promise((done) => setTimeout(done, ms));

let greeted = false;

// Nothing here sends or stores anything. It would be a strange product to do that in.
function greet() {
	if (greeted) return;
	greeted = true;
	const say = (text: string, style = "") => console.log(`%c${text}`, style);
	say("VTO-02", "font: 800 48px system-ui; color: #6f3bd1; letter-spacing: -3px");
	say(
		"You opened the console. We noticed, then forgot. That is the whole product.\n\n" +
			'Try:  vowtro.forget("your ex")\n' +
			`Or type "${PHRASE}" anywhere on the page.\n\n` +
			"RVT-01 is over at https://rivetron.dev"
	);
	const forget = async (who = "you") => {
		const name = String(who);
		const steps = [
			`Stopping every use of ${name}…`,
			"Waiting for a person to approve. (You pressed Enter. Close enough.)",
			`Deleting ${name}…`,
			"Checking again after 1 day…  still gone.",
			`Checking again after 7 days…  ${name} is back. It was the newsletter tool. It is always the newsletter tool.`,
			`Deleting ${name} again, slightly annoyed…`,
			"Checking again after 30 days…  still gone.",
		];
		for (const step of steps) {
			say(step);
			await wait(900);
		}
		say(
			"Vow kept. Evidence saved. (Not really, this one is a joke.)",
			"color: #6f3bd1; font-weight: bold"
		);
	};
	Object.assign(window, { vowtro: { forget } });
}

export function EasterEggs() {
	const [note, setNote] = useState("");

	useEffect(() => {
		greet();
		let typed = "";
		let busy = false;
		const onKey = async (e: KeyboardEvent) => {
			if (
				busy ||
				e.key.length !== 1 ||
				(e.target as HTMLElement).closest("input, textarea, select")
			)
				return;
			typed = (typed + e.key.toLowerCase()).slice(-PHRASE.length);
			// Space would scroll the page halfway through the phrase.
			if (typed.endsWith("forget ")) e.preventDefault();
			if (typed !== PHRASE) return;
			busy = true;
			typed = "";
			const main = document.querySelector("main");
			const still = matchMedia("(prefers-reduced-motion: reduce)").matches;
			setNote("Forgotten.");
			if (!still) {
				await main?.animate(
					{ opacity: [1, 0], filter: ["blur(0)", "blur(24px)"] },
					{ duration: 900, easing: "ease-in", fill: "forwards" }
				).finished;
			}
			await wait(1100);
			for (const a of main?.getAnimations() ?? []) a.cancel();
			setNote("The page came back. This is why we check again.");
			await wait(4000);
			setNote("");
			busy = false;
		};
		window.addEventListener("keydown", onKey);
		return () => window.removeEventListener("keydown", onKey);
	}, []);

	return (
		<p
			role="status"
			className="pointer-events-none fixed inset-x-4 bottom-6 z-50 mx-auto w-fit rounded-full bg-[hsl(var(--deep))] px-5 py-3 text-center text-[hsl(var(--paper))] empty:hidden"
		>
			{note}
		</p>
	);
}
