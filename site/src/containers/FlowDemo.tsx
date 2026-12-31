"use client";

import { useEffect, useState } from "react";
import { Spinner } from "@/components/icons/Spinner";
import { LiveSwap, Swap } from "@/components/Swap";
import { WorkButton } from "@/components/WorkButton";
import { cx } from "@/utils/tailwind";

type Status = "In use" | "Stopped" | "Kept for tax" | "Deleted" | "It is back" | "Still gone";

const SYSTEMS = ["Product database", "Email tool", "Support desk", "Invoices"];

/** What the visitor can expect, before it has happened. */
const STEPS = [
	{ day: "Today", plan: "Stop using the data" },
	{ day: "Today", plan: "Delete it, once you approve" },
	{ day: "Day 7", plan: "Check that it is gone" },
	{ day: "Day 30", plan: "Check once more" },
];

type Scene = {
	/** What is going on, in one or two short sentences */
	say: string;
	/** One for each system */
	now: Status[];
	/** What came of each step so far */
	done: string[];
	/** The button. Without one, the next scene follows by itself */
	ask?: string;
	/** What the button says while Vowtro is at work */
	doing?: string;
	/** The system it is working on */
	at?: number;
	/** Milliseconds until the next scene */
	wait?: number;
};

const STOPPING = { say: "Vowtro tells each system to stop.", doing: "Stopping", done: [] };
const STOPPED = "Stopped in 3 systems";
const DELETING = {
	say: "Vowtro deletes Ravi from one system after the other.",
	doing: "Deleting",
	done: [STOPPED],
};
const DELETED = "Deleted from 3, invoices kept";
const RETURNED = "The email tool has Ravi again";
const AGAIN = "Came back once, deleted again";
const SCENES: Scene[] = [
	{
		say: "Ravi no longer wants your marketing. See what happens to their data in your four systems.",
		now: ["In use", "In use", "In use", "In use"],
		done: [],
		ask: "Withdraw Ravi’s consent",
	},
	{ ...STOPPING, now: ["In use", "In use", "In use", "In use"], at: 0 },
	{ ...STOPPING, now: ["Stopped", "In use", "In use", "In use"], at: 1 },
	{ ...STOPPING, now: ["Stopped", "Stopped", "In use", "In use"], at: 2 },
	{
		say: "Nobody uses it for marketing now. Invoices have to stay, for tax. Delete the rest?",
		now: ["Stopped", "Stopped", "Stopped", "Kept for tax"],
		done: [STOPPED],
		ask: "Approve the deletion",
	},
	{ ...DELETING, now: ["Stopped", "Stopped", "Stopped", "Kept for tax"], at: 0 },
	{ ...DELETING, now: ["Deleted", "Stopped", "Stopped", "Kept for tax"], at: 1 },
	{ ...DELETING, now: ["Deleted", "Deleted", "Stopped", "Kept for tax"], at: 2 },
	{
		say: "Deleted. Most tools stop here. Vowtro looks again after a week.",
		now: ["Deleted", "Deleted", "Deleted", "Kept for tax"],
		done: [STOPPED, DELETED],
		doing: "Waiting for day 7",
		wait: 2600,
	},
	{
		say: "An old mailing list brought Ravi back into the email tool. Vowtro noticed.",
		now: ["Deleted", "It is back", "Deleted", "Kept for tax"],
		done: [STOPPED, DELETED, RETURNED],
		ask: "Delete it again",
	},
	{
		say: "Vowtro deletes Ravi from the email tool once more.",
		now: ["Deleted", "It is back", "Deleted", "Kept for tax"],
		done: [STOPPED, DELETED, RETURNED],
		doing: "Deleting",
		at: 1,
	},
	{
		say: "Deleted again. Vowtro looks once more after a month.",
		now: ["Deleted", "Deleted", "Deleted", "Kept for tax"],
		done: [STOPPED, DELETED, AGAIN],
		doing: "Waiting for day 30",
		wait: 2600,
	},
	{
		say: "Still gone after 30 days, and every step is on record.",
		now: ["Still gone", "Still gone", "Still gone", "Kept for tax"],
		done: [STOPPED, DELETED, AGAIN, "Still gone from all 3"],
	},
];
const label = (s: Scene) => s.doing ?? s.ask ?? "Start again";
const LAST = SCENES.length - 1;

export function FlowDemo() {
	const [at, setAt] = useState(0);
	const scene = SCENES[at];
	const { say, now, done, doing, wait = 800 } = scene;
	const working = !!doing;

	useEffect(() => {
		if (!working) return;
		const timer = setTimeout(() => setAt(at + 1), wait);
		return () => clearTimeout(timer);
	}, [at, working, wait]);

	return (
		<div className="panel shadow-[0_30px_60px_-40px_hsl(262_60%_20%/0.5)]">
			<div className="flex items-center justify-between gap-3 border-b border-border px-5 py-3">
				<p className="font-display font-extrabold tracking-[-0.03em]">Try it with Ravi’s data</p>
				<p className="label">Example</p>
			</div>

			<LiveSwap
				all={SCENES.map((s) => s.say)}
				shown={say}
				className="px-5 pt-4 leading-snug font-medium"
			/>

			<ul className="space-y-1.5 px-4 pt-4 sm:px-5">
				{SYSTEMS.map((system, i) => (
					<li
						key={system}
						className={cx(
							"flex items-center justify-between rounded-inner border px-4 py-2 text-sm font-medium transition-colors duration-300",
							now[i] === "It is back" ? "border-accent bg-accent/10" : "border-border bg-card/50"
						)}
					>
						<span
							className={cx(
								"transition-colors duration-300",
								(now[i] === "Deleted" || now[i] === "Still gone") &&
									"text-muted-foreground line-through"
							)}
						>
							{system}
						</span>
						<span className="flex items-center gap-2 font-mono text-xs">
							{scene.at === i ? doing : now[i]}
							{scene.at === i ? (
								<Spinner className="size-2.5 text-accent" />
							) : (
								<span
									aria-hidden="true"
									className={cx("size-2.5 border transition-colors duration-300", LOOK[now[i]])}
								/>
							)}
						</span>
					</li>
				))}
			</ul>

			<ol className="mx-5 mt-4 space-y-1 border-t border-border pt-3.5 text-sm leading-snug">
				{STEPS.map((step, i) => {
					const current = i === Math.min(done.length, STEPS.length - 1) && at < LAST;
					return (
						<li
							key={step.day + step.plan}
							className={cx(
								"grid grid-cols-[3.75rem_minmax(0,1fr)_1rem] items-baseline gap-2 transition-colors duration-300",
								!done[i] && !current && "text-muted-foreground"
							)}
						>
							<span className="font-mono text-xs">{step.day}</span>
							<Swap
								all={[step.plan, ...SCENES.flatMap((s) => s.done[i] ?? [])]}
								shown={done[i] ?? step.plan}
							/>
							<span className="flex justify-end font-semibold text-accent">
								{done[i] === RETURNED ? "!" : done[i] && <span className="tick self-center" />}
							</span>
						</li>
					);
				})}
			</ol>

			<div className="p-4 sm:px-5">
				<WorkButton
					labels={SCENES.map(label)}
					label={label(scene)}
					working={working}
					onClick={() => setAt(at === LAST ? 0 : at + 1)}
					className="w-full"
				/>
			</div>
		</div>
	);
}

/** The square next to each system: full while the data is used, empty when it is gone. */
const LOOK: Record<Status, string> = {
	"In use": "border-foreground bg-foreground",
	Stopped: "border-foreground bg-foreground/25",
	"Kept for tax": "border-foreground bg-foreground/25",
	Deleted: "border-muted-foreground",
	"It is back": "border-accent bg-accent",
	"Still gone": "border-muted-foreground",
};
