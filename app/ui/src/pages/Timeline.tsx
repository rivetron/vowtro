import type { Evidence } from "../api.ts";
import { time } from "../words.ts";

/** What happened, one entry under the other. */
export function Timeline({ rows, when }: { rows: Evidence[]; when: (at: string) => string }) {
	return (
		<ol className="grid grid-cols-1 gap-3">
			{rows.map((e) => (
				<li key={e.seq} className="relative pl-5">
					<span
						aria-hidden="true"
						className="absolute top-2 left-0 size-2 rounded-full border-2 border-link"
					/>
					<p className="leading-snug break-words">{e.summary}</p>
					<p className="text-sm text-quiet">
						{e.actor},{" "}
						<time dateTime={e.at} title={time(e.at)}>
							{when(e.at)}
						</time>
					</p>
				</li>
			))}
		</ol>
	);
}
