"use client";

import { useState } from "react";
import { STORE_COUNT, STORES } from "@/data/data";
import { cx } from "@/utils/tailwind";

/** What most software companies run, shown before anyone types. The rest is one button away. */
const USUAL = [
	"PostgreSQL",
	"MySQL",
	"MongoDB",
	"Redis",
	"ClickHouse",
	"Apache Kafka",
	"SQL Server",
	"Oracle Database",
	"MariaDB",
	"Elasticsearch",
	"Google BigQuery",
	"Snowflake",
	"Amazon DynamoDB",
	"Apache Cassandra",
	"RabbitMQ",
	"Amazon SQS",
	"Qdrant",
	"SAP HANA",
];

const ALL = STORES.flatMap((s) => [
	...s.tried.map((name) => ({ name, group: s.group, tried: true })),
	...s.untried.map((name) => ({ name, group: s.group, tried: false })),
]);

const plain = (text: string) => text.toLowerCase().replace(/[^a-z0-9]/g, "");

/** Someone looks for the database they use, and sees honestly whether it was tried. */
export function Stores() {
	const [text, setText] = useState("");
	const [open, setOpen] = useState(false);
	const wanted = plain(text);
	const found = wanted
		? ALL.filter((s) => plain(s.name).includes(wanted) || plain(s.group).includes(wanted))
		: open
			? ALL
			: ALL.filter((s) => USUAL.includes(s.name));
	return (
		<div className="mt-[clamp(2.5rem,5vw,4rem)] border-t border-border pt-[clamp(1.5rem,3vw,2.25rem)]">
			<div className="flex flex-wrap items-end justify-between gap-x-10 gap-y-5">
				<div>
					<h3 className="font-display text-[clamp(1.6rem,3.2vw,2.5rem)] leading-none font-extrabold tracking-[-0.06em]">
						Is yours on the list?
					</h3>
					<p className="mt-3 max-w-[46ch] leading-relaxed text-muted-foreground">
						Vowtro connects to {STORE_COUNT} kinds of database, cache and queue by name.
					</p>
				</div>
				<label className="grid w-full gap-1.5 text-sm font-medium sm:w-72">
					What do you use?
					<input
						type="search"
						value={text}
						onChange={(e) => setText(e.target.value)}
						placeholder="Redis, Kafka, Snowflake"
						autoComplete="off"
						spellCheck={false}
						className="min-h-12 w-full rounded-full border border-border bg-card px-5 text-base font-normal placeholder:text-muted-foreground"
					/>
				</label>
			</div>
			<ul className="mt-6 flex flex-wrap gap-2">
				{found.map((s) => (
					<li
						key={s.name}
						className={cx(
							"rounded-full border px-4 py-2 text-sm",
							s.tried
								? "border-border bg-card"
								: "border-dashed border-muted-foreground/60 text-muted-foreground"
						)}
					>
						{s.name}
						{!s.tried && <span className="sr-only">, not tried yet</span>}
					</li>
				))}
			</ul>
			<p role="status" className="sr-only">
				{wanted ? `${found.length} found` : ""}
			</p>
			{wanted && !found.length && (
				<p className="leading-relaxed">
					Not by that name. If it has a JDBC driver or a web API, Vowtro can still reach it. If not,
					a small webhook of yours can.
				</p>
			)}
			<div className="mt-5 flex flex-wrap items-center justify-between gap-x-8 gap-y-3">
				<p className="max-w-[60ch] text-sm leading-relaxed text-muted-foreground">
					A dashed border means not tried yet: built from the maker's documentation, and never run
					against the real product. BigQuery, Spanner, DynamoDB and SQS were tried with emulators.
				</p>
				{!wanted && (
					<button
						type="button"
						aria-expanded={open}
						onClick={() => setOpen(!open)}
						className="min-h-10 text-sm font-medium underline underline-offset-4 transition-colors duration-300 hover:text-accent"
					>
						{open ? "Show fewer" : `Show all ${STORE_COUNT}`}
					</button>
				)}
			</div>
		</div>
	);
}
