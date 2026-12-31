import { sentence } from "../api.ts";
import { useCounts } from "../session.ts";
import { Badge, Card, Empty, Loaded } from "../ui.tsx";
import { away, count, time } from "../words.ts";

const size = new Intl.NumberFormat("en-IN", { maximumFractionDigits: 1 });

/** How the backups of Vowtro's own database go. The container that makes them has its settings on the server. */
export function Backups() {
	const counts = useCounts();
	return (
		<Loaded from={counts}>
			{({ backup: b }) => (
				<Card title="Backups of Vowtro">
					{!b ? (
						<Empty title="No backup container is running">
							Whoever runs the server can turn it on with{" "}
							<code className="font-mono">./setup.sh backup</code>. It saves this database every
							night, encrypted, and restores each copy once to prove that it works.
						</Empty>
					) : (
						<div className="grid gap-4">
							<div className="flex flex-wrap items-center gap-x-3 gap-y-1">
								<Badge tone={b.error ? "bad" : "good"}>{b.error ? "Failed" : "Working"}</Badge>
								<p>
									Last tried {away(b.at)}
									{b.success
										? `, last good one on ${time(b.success)}.`
										: ". There is no good one yet."}
								</p>
							</div>
							{b.error && <p className="break-words text-bad">{sentence(b.error)}</p>}
							{!b.error && (
								<dl className="grid gap-2.5">
									{Object.entries({
										Size: `${size.format(b.bytes / 1e6)} MB, encrypted`,
										"Tried out":
											b.tried === null
												? "No, this is switched off on the server"
												: b.tried
													? `Restored into an empty database, where all ${count(b.tried, "evidence entry", "evidence entries")} checked out`
													: "Restored into an empty database. There was no evidence in it yet",
										"Copy elsewhere": b.away
											? "Sent to your storage"
											: "No. It is only on this server, so losing the server loses it too",
									}).map(([k, v]) => (
										<div key={k} className="grid grid-cols-[8.5rem_1fr] gap-3">
											<dt className="text-quiet">{k}</dt>
											<dd className="min-w-0 break-words">{v}</dd>
										</div>
									))}
								</dl>
							)}
						</div>
					)}
				</Card>
			)}
		</Loaded>
	);
}
