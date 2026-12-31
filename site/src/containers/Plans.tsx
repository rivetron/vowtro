"use client";

import { useEffect, useState } from "react";
import { LiveSwap } from "@/components/Swap";
import { ADD_ONS, PLANS, REGIONS } from "@/data/data";
import { cx } from "@/utils/tailwind";

const CHOICES = [
	{ name: "Necessary", note: "Always on" },
	{ name: "Analytics", note: "Off until you say yes" },
	{ name: "Marketing", note: "Off until you say yes" },
];

type Region = (typeof REGIONS)[number];
const money = (r: Region, n: number) => r.sign + n.toLocaleString("en-US");

const KEY = "vowtro-region";
const remembered = () => {
	try {
		return localStorage.getItem(KEY);
	} catch {
		return null;
	}
};

/** The plans, next to the banner that visitors would see on each one. */
export function Plans() {
	const [chosen, setChosen] = useState(0);
	const plan = PLANS[chosen] as (typeof PLANS)[number];
	const [region, setRegion] = useState(REGIONS[0] as Region);
	const [picked, setPicked] = useState(false);
	// What they picked before, or a first guess from the device's time zone. Nothing is sent anywhere.
	useEffect(() => {
		const before = REGIONS.find((r) => r.key === remembered());
		const { timeZone } = Intl.DateTimeFormat().resolvedOptions();
		const home = before ?? REGIONS.find((r) => r.zones.some((z) => timeZone?.startsWith(z)));
		if (home) setRegion(home);
		setPicked(!!before);
	}, []);
	const pick = (r: Region) => {
		setRegion(r);
		setPicked(true);
		try {
			localStorage.setItem(KEY, r.key);
		} catch {
			// Without storage the choice lasts until the page is closed.
		}
	};
	return (
		<div className="mt-[clamp(1.75rem,4vw,2.75rem)] grid grid-cols-1 items-start gap-8 lg:grid-cols-[minmax(0,1.5fr)_minmax(0,1fr)] lg:gap-12">
			<div className="-mb-2 flex flex-wrap items-center gap-x-4 gap-y-2 lg:col-span-2">
				<label className="flex max-w-full items-center gap-3 font-medium">
					<span className="shrink-0">Prices for</span>
					<select
						value={region.key}
						onChange={(e) => pick(REGIONS.find((r) => r.key === e.target.value) ?? region)}
						className="picker"
					>
						{REGIONS.map((r) => (
							<option key={r.key} value={r.key}>
								{r.name} ({r.sign.trim()})
							</option>
						))}
					</select>
				</label>
				<p aria-live="polite" className="text-sm text-muted-foreground">
					{picked
						? "Your choice. Only this browser remembers it."
						: "Our guess from your device's time zone. Change it if it is wrong."}
				</p>
			</div>
			<div className="grid gap-8">
				<fieldset className="grid gap-3">
					<legend className="sr-only">Choose a plan to see its cookie banner</legend>
					{PLANS.map((p, i) => (
						<label
							key={p.name}
							className="grid cursor-pointer grid-cols-[1.25rem_minmax(0,1fr)] gap-x-4 gap-y-3 rounded-card border border-border p-5 transition-[background-color,border-color,box-shadow] duration-300 hover:border-foreground/40 has-checked:border-accent has-checked:bg-card has-checked:shadow-[inset_0_0_0_1px_hsl(var(--accent))] has-focus-visible:outline-2 has-focus-visible:outline-offset-2 sm:grid-cols-[1.25rem_minmax(0,1fr)_auto] sm:gap-x-5"
						>
							<input
								type="radio"
								name="plan"
								className="choice mt-1.5"
								checked={i === chosen}
								onChange={() => setChosen(i)}
							/>
							<span>
								<span className="block font-display text-[clamp(1.5rem,2.6vw,2rem)] leading-none font-extrabold tracking-[-0.05em]">
									{p.name}
								</span>
								<span className="mt-2 block max-w-[44ch] leading-relaxed text-muted-foreground">
									{p.desc}
								</span>
							</span>
							<Price tier={p.tier} region={region} />
						</label>
					))}
				</fieldset>
				<AddOns region={region} />
			</div>

			<div className="max-lg:order-first lg:sticky lg:top-6">
				<div className="fig px-4 pt-24 pb-4 sm:px-6 sm:pb-6">
					<div aria-hidden="true" className="absolute inset-x-6 top-6 grid gap-3">
						<span className="h-3 w-24 rounded-full bg-foreground/15" />
						<span className="h-8 w-2/3 rounded-lg bg-foreground/10" />
					</div>
					<div className="relative rounded-inner border border-border bg-background p-5 shadow-[0_20px_45px_-25px_hsl(262_60%_20%/0.6)]">
						<p className="font-display text-lg font-extrabold tracking-[-0.03em]">
							Cookies on this site
						</p>
						<ul className="mt-3 grid gap-1.5 text-sm">
							{CHOICES.map((c) => (
								<li key={c.name} className="flex justify-between gap-4">
									<span className="font-medium">{c.name}</span>
									<span className="text-muted-foreground">{c.note}</span>
								</li>
							))}
						</ul>
						<div
							aria-hidden="true"
							className="mt-4 grid grid-cols-2 gap-2 text-center text-sm font-semibold"
						>
							<span className="rounded-[0.625rem] bg-accent py-2.5 text-[hsl(var(--on-accent))]">
								Reject all
							</span>
							<span className="rounded-[0.625rem] bg-accent py-2.5 text-[hsl(var(--on-accent))]">
								Accept all
							</span>
						</div>
						<div className={cx("mark-slot", !plan.mark && "is-gone")}>
							<p className="pt-3 text-[0.8125rem] text-muted-foreground" aria-hidden={!plan.mark}>
								Protected by <strong className="text-foreground">Vowtro</strong>
							</p>
						</div>
					</div>
				</div>
				<LiveSwap
					all={PLANS.map((p) => p.seen)}
					shown={plan.seen}
					className="mt-4 text-sm leading-relaxed text-muted-foreground"
				/>
			</div>
			<Regions region={region} onPick={pick} />
		</div>
	);
}

function Price({ tier, region }: { tier: (typeof PLANS)[number]["tier"]; region: Region }) {
	const month = tier === "free" ? 0 : tier === "quote" ? null : region[tier];
	return (
		<span
			key={region.key}
			className="max-sm:col-start-2 motion-safe:animate-[shot-in_0.45s_var(--ease-out-expo)] sm:w-40 sm:text-right"
		>
			<span className="block font-display text-2xl leading-tight font-extrabold tracking-[-0.03em] tabular-nums">
				{month === null ? "By quote" : money(region, month)}
			</span>{" "}
			<span className="block text-sm text-muted-foreground">
				{month === null ? "a yearly licence" : month === 0 ? "forever" : "a month"}
			</span>
			{!!month && (
				<span className="block text-sm text-muted-foreground">
					{money(region, month * 12)} billed yearly
				</span>
			)}
		</span>
	);
}

function AddOns({ region }: { region: Region }) {
	return (
		<section aria-labelledby="add-ons">
			<h3
				id="add-ons"
				className="font-display text-[clamp(1.6rem,3.2vw,2.5rem)] leading-none font-extrabold tracking-[-0.06em]"
			>
				Add-ons for Starter
			</h3>
			<p className="mt-3 max-w-[52ch] leading-relaxed text-muted-foreground">
				Growth and Enterprise already have both. If you need team tools and four more websites,
				Growth costs less.
			</p>
			<ul className="panel mt-5 divide-y divide-border">
				{ADD_ONS.map((a) => (
					<li key={a.name} className="grid gap-x-6 gap-y-3 p-5 sm:grid-cols-[minmax(0,1fr)_auto]">
						<div>
							<h4 className="text-lg font-semibold">{a.name}</h4>
							<p className="mt-1 max-w-[52ch] leading-relaxed text-muted-foreground">{a.desc}</p>
						</div>
						<p
							key={region.key}
							className="motion-safe:animate-[shot-in_0.45s_var(--ease-out-expo)] sm:w-32 sm:text-right"
						>
							<span className="block font-display text-2xl leading-tight font-extrabold tracking-[-0.03em] tabular-nums">
								{money(region, region[a.price])}
							</span>{" "}
							<span className="block text-sm text-muted-foreground">{a.each}</span>
						</p>
					</li>
				))}
			</ul>
		</section>
	);
}

/** Every price in one table, so no currency hides behind a switch. Picking a row changes the plans above. */
function Regions({ region, onPick }: { region: Region; onPick: (r: Region) => void }) {
	const cell = "py-3 pl-3 text-right font-medium whitespace-nowrap tabular-nums";
	return (
		<div className="mt-4 grid gap-x-12 gap-y-6 lg:col-span-2 lg:grid-cols-[minmax(0,1fr)_minmax(0,1.5fr)]">
			<div>
				<h3 className="font-display text-[clamp(1.6rem,3.2vw,2.5rem)] leading-none font-extrabold tracking-[-0.06em] text-balance">
					A local price, wherever you are
				</h3>
				<p className="mt-4 max-w-[52ch] text-sm leading-relaxed text-muted-foreground">
					Prices are for a month and billed yearly, by the country your company is billed in. Local
					tax, such as GST or VAT, is added where the law asks for it.
				</p>
				<p className="mt-3 max-w-[52ch] text-sm leading-relaxed text-muted-foreground">
					Lower-income countries are those that the{" "}
					<a
						href="https://datahelpdesk.worldbank.org/knowledgebase/articles/906519"
						className="text-foreground underline underline-offset-4"
					>
						World Bank
					</a>{" "}
					lists as low or lower-middle income. India has its own price. Vowtro is not on sale yet,
					so prices may change before launch.
				</p>
			</div>
			<div className="panel">
				<table className="w-full">
					<caption className="sr-only">The price of a month, by country</caption>
					<thead>
						<tr className="bg-card text-sm text-muted-foreground">
							<th scope="col" className="py-3 pl-4 text-left font-normal sm:pl-5">
								Billed in
							</th>
							<th scope="col" className="py-3 pl-3 text-right font-normal">
								Starter
							</th>
							<th scope="col" className="py-3 pr-4 pl-3 text-right font-normal sm:pr-5">
								Growth
							</th>
						</tr>
					</thead>
					<tbody>
						{REGIONS.map((r) => (
							<tr
								key={r.key}
								className="border-t border-border transition-colors hover:bg-card/60 has-checked:bg-accent/10 has-focus-visible:outline-2 has-focus-visible:-outline-offset-4"
							>
								<th scope="row" className="p-0 text-left font-normal">
									<label className="flex cursor-pointer items-center gap-3 py-3 pl-4 leading-snug sm:pl-5">
										<input
											type="radio"
											name="region"
											className="choice"
											checked={r === region}
											onChange={() => onPick(r)}
										/>
										{r.name}
									</label>
								</th>
								<td className={cell}>{money(r, r.starter)}</td>
								<td className={cx(cell, "pr-4 sm:pr-5")}>{money(r, r.growth)}</td>
							</tr>
						))}
					</tbody>
				</table>
			</div>
		</div>
	);
}
