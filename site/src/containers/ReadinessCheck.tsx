"use client";

import { useState } from "react";
import { useGlide } from "@/components/animated/useGlide";
import { Swap } from "@/components/Swap";
import { CHECKS } from "@/data/data";
import { cx } from "@/utils/tailwind";

const ANSWERS = ["Yes", "Partly", "No"] as const;
type Answer = (typeof ANSWERS)[number];

/** One square for each question, filled the way the product marks its systems. */
const SQUARE: Record<Answer, string> = {
	Yes: "border-foreground bg-foreground",
	Partly: "border-accent bg-accent/35",
	No: "border-accent bg-accent",
};

function Choice({
	name,
	value,
	onChange,
}: {
	name: string;
	value?: Answer;
	onChange: (answer: Answer) => void;
}) {
	const ref = useGlide<HTMLDivElement>(value);
	return (
		<div
			ref={ref}
			className="glide flex w-fit gap-0.5 rounded-full border border-border bg-card/70 p-1"
		>
			{ANSWERS.map((answer) => (
				<label
					key={answer}
					className="flex min-h-9 cursor-pointer items-center rounded-full px-4 text-sm font-medium text-muted-foreground transition-colors duration-300 hover:text-foreground has-checked:bg-foreground has-checked:text-background has-focus-visible:outline-2 has-focus-visible:outline-offset-2"
				>
					<input
						type="radio"
						name={name}
						className="sr-only"
						checked={value === answer}
						onChange={() => onChange(answer)}
					/>
					{answer}
				</label>
			))}
		</div>
	);
}

export function ReadinessCheck() {
	const [answers, setAnswers] = useState<Record<number, Answer>>({});
	const [copied, setCopied] = useState(false);

	const answered = Object.keys(answers).length;
	const gaps = CHECKS.filter((_, i) => answers[i] === "No" || answers[i] === "Partly");

	async function copy() {
		await navigator.clipboard.writeText(gaps.map((gap) => `- ${gap.action}`).join("\n"));
		setCopied(true);
	}

	return (
		<div className="mt-[clamp(1.75rem,4vw,2.75rem)] grid items-start gap-8 lg:grid-cols-[minmax(0,1.5fr)_minmax(0,1fr)] lg:gap-12">
			<div className="border-t border-border">
				{CHECKS.map((check, i) => (
					<fieldset
						key={check.question}
						className="grid gap-x-6 gap-y-3 border-b border-border py-5 sm:grid-cols-[minmax(0,1fr)_auto] sm:items-center"
					>
						<legend className="sr-only">{check.question}</legend>
						<div aria-hidden="true">
							<p className="font-medium text-pretty">{check.question}</p>
							<p className="mt-1 text-sm text-muted-foreground">{check.basis}</p>
						</div>
						<Choice
							name={`check-${i}`}
							value={answers[i]}
							onChange={(answer) => {
								setAnswers({ ...answers, [i]: answer });
								setCopied(false);
							}}
						/>
					</fieldset>
				))}
			</div>

			<div className="panel bg-card p-6 lg:sticky lg:top-6">
				<div aria-hidden="true" className="mb-5 grid grid-cols-8 gap-1.5">
					{CHECKS.map((check, i) => {
						const answer = answers[i];
						return (
							<span
								key={check.question}
								className={cx(
									"aspect-square border border-foreground/30 transition-colors duration-300",
									answer && SQUARE[answer]
								)}
							/>
						);
					})}
				</div>
				<div aria-live="polite">
					<p className="label">
						{answered} of {CHECKS.length} answered
					</p>
					<p className="display mt-3 text-5xl">
						{answered === 0
							? "Your list"
							: gaps.length === 0
								? "No gaps yet"
								: `${gaps.length} ${gaps.length === 1 ? "gap" : "gaps"}`}
					</p>
				</div>
				{gaps.length > 0 ? (
					<>
						<ul className="mt-5 space-y-2.5 text-sm leading-relaxed">
							{gaps.map((gap) => (
								<li
									key={gap.action}
									className="letter-in relative pl-5 before:absolute before:top-[0.45em] before:left-0 before:size-2 before:bg-accent"
								>
									{gap.action}
								</li>
							))}
						</ul>
						<button type="button" onClick={copy} className="pill ghost mt-6 px-5! py-3!">
							<Swap
								all={["Copy this list", "Copied"]}
								shown={copied ? "Copied" : "Copy this list"}
							/>
							{copied && <span aria-hidden="true" className="tick letter-in" />}
						</button>
					</>
				) : (
					<p className="mt-4 text-sm leading-relaxed text-muted-foreground">
						{answered === CHECKS.length
							? "Nothing to fix from these eight questions. They cover the basics, not every duty."
							: "Each “No” or “Partly” adds a next step here."}
					</p>
				)}
				<p className="mt-6 border-t border-border pt-4 text-sm leading-relaxed text-muted-foreground">
					Your answers stay in this browser tab. This is a starting point, not legal advice.
				</p>
			</div>
		</div>
	);
}
