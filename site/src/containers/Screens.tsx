"use client";

import Image from "next/image";
import { useState } from "react";
import { Spinner } from "@/components/icons/Spinner";
import { Pills } from "@/components/Pills";
import { LiveSwap } from "@/components/Swap";
import { SCREENS } from "@/data/data";
import { cx } from "@/utils/tailwind";

const BASE = process.env.NEXT_PUBLIC_BASE_PATH ?? "";
const plus = (list: number[], i: number) => (list.includes(i) ? list : [...list, i]);

/** The real product, photographed from the demo by scripts/shots.mjs. */
export function Screens() {
	const [chosen, setChosen] = useState(0);
	// A picture is asked for when someone comes near its button, and slides in once it is here.
	const [asked, setAsked] = useState([0]);
	const [here, setHere] = useState([0]);
	const [shown, setShown] = useState(0);
	const next = here.includes(chosen) ? chosen : shown;
	if (next !== shown) setShown(next);
	return (
		<div className="mt-[clamp(1.75rem,4vw,2.75rem)]">
			<fieldset className="flex flex-wrap items-center gap-x-6 gap-y-3">
				<legend className="sr-only">Choose a screen</legend>
				<Pills
					names={SCREENS.map((s) => s.name)}
					chosen={chosen}
					onChoose={(i) => {
						setAsked(plus(asked, i));
						setChosen(i);
					}}
					onNear={(i) => setAsked(plus(asked, i))}
				/>
				<LiveSwap
					all={SCREENS.map((s) => s.text)}
					shown={(SCREENS[chosen] as (typeof SCREENS)[number]).text}
					className="min-w-0 flex-1 basis-72 leading-relaxed"
				/>
			</fieldset>
			<div className="relative mt-6 grid overflow-hidden rounded-card border border-border bg-card shadow-[0_40px_80px_-50px_hsl(262_60%_20%/0.7)]">
				{asked.map((i) => {
					const screen = SCREENS[i] as (typeof SCREENS)[number];
					return (
						<div
							key={screen.key}
							inert={i !== shown}
							// Those before the shown one wait on the left, those after it on the right.
							className={cx("shot", i < shown && "is-before", i > shown && "is-after")}
						>
							{(["light", "dark"] as const).map((look) =>
								(["", "-phone"] as const).map((size) => (
									// Hidden ones are lazy, so a visitor only loads the one they see.
									<Image
										key={`${look}${size}`}
										src={`${BASE}/product/${screen.key}-${look}${size}.webp`}
										alt={screen.alt}
										width={size ? 780 : 2720}
										height={size ? 1400 : 1700}
										onLoad={() => setHere((list) => plus(list, i))}
										className={cx(
											"h-auto w-full",
											size ? "sm:hidden" : "max-sm:hidden",
											look === "light" ? "dark:hidden" : "not-dark:hidden"
										)}
									/>
								))
							)}
						</div>
					);
				})}
				{chosen !== shown && (
					<span className="loading absolute top-4 right-4 grid size-9 place-items-center rounded-full border border-border bg-background text-accent">
						<Spinner />
					</span>
				)}
			</div>
		</div>
	);
}
