import { useState } from "react";
import { call, type Stamps as Kept, type Stamp, sentence, useLoad } from "../../api.ts";
import { useCan } from "../../session.ts";
import {
	Badge,
	Button,
	Card,
	Dialog,
	Download,
	Form,
	Input,
	Loaded,
	Problem,
	Secret,
	useAction,
} from "../../ui.tsx";
import { time } from "../../words.ts";

const EXAMPLES = ["http://timestamp.digicert.com", "https://freetsa.org/tsr"];

/** Proof from outside that the evidence is as old as it says. */
export function Stamps() {
	const admin = useCan("admin");
	const kept = useLoad<Kept>("/evidence/stamps");
	const { busy, error, run } = useAction();
	const [open, setOpen] = useState<"service" | Stamp | null>(null);
	return (
		<>
			<Loaded from={kept}>
				{({ service, stamps }) => {
					const [last] = stamps;
					if (!service.url && !last && !admin) return null;
					return (
						<Card
							title="Outside timestamps"
							action={
								admin && (
									<div className="flex flex-wrap gap-2">
										{service.url && (
											<Button
												look="plain"
												busy={busy}
												onClick={() =>
													run(async () => {
														// The page shows why it failed as well, so it reloads either way.
														await call("POST", "/evidence/stamps").finally(kept.reload);
													})
												}
											>
												Get one now
											</Button>
										)}
										<Button look="plain" onClick={() => setOpen("service")}>
											{service.url ? "Change" : "Set up"}
										</Button>
									</div>
								)
							}
						>
							<Problem text={error} />
							{last ? (
								<div className="flex flex-wrap items-center gap-x-3 gap-y-1">
									<Badge tone={service.error ? "warn" : service.url ? "good" : "quiet"}>
										{service.error ? "Not working" : service.url ? "Every day" : "Off"}
									</Badge>
									<p className="min-w-0 break-words">
										{last.signer} signed that entry #{last.seq} existed on {time(last.at)}.
									</p>
									<button
										type="button"
										className="font-semibold text-link underline underline-offset-4 hover:no-underline"
										onClick={() => setOpen(last)}
									>
										Check it yourself
									</button>
								</div>
							) : (
								<p className="max-w-prose text-quiet">
									A service outside your company can sign, once a day, that the evidence existed.
									Then nobody can change it afterwards, not even whoever runs this server. The
									service only gets a fingerprint, and never what the evidence says.
								</p>
							)}
							{service.error && !error && (
								<p className="mt-2 text-sm text-warn">
									The last try failed: {sentence(service.error)}
								</p>
							)}
						</Card>
					);
				}}
			</Loaded>
			{open === "service" && kept.data && (
				<Service
					url={kept.data.service.url}
					onDone={() => {
						setOpen(null);
						return kept.reload();
					}}
					onClose={() => setOpen(null)}
				/>
			)}
			{open && open !== "service" && <Proof s={open} onClose={() => setOpen(null)} />}
		</>
	);
}

function Service({
	url: before,
	onDone,
	onClose,
}: {
	url: string;
	onDone: () => Promise<unknown>;
	onClose: () => void;
}) {
	const [url, setUrl] = useState(before);
	return (
		<Dialog title="Outside timestamps" onClose={onClose}>
			<Form
				submit={url ? "Try it and save" : "Switch off"}
				onSubmit={async () => {
					await call("PUT", "/evidence/stamps/service", { url });
					await onDone();
				}}
			>
				<Input
					label="Address of the timestamp service"
					hint="Any service that follows RFC 3161. The two suggestions are free; read their terms first. Leave it empty to switch this off."
					placeholder={EXAMPLES[0]}
					list="time-services"
					value={url}
					onChange={setUrl}
				/>
				<datalist id="time-services">
					{EXAMPLES.map((x) => (
						<option key={x} value={x} />
					))}
				</datalist>
			</Form>
		</Dialog>
	);
}

/** Everything someone needs who does not want to take Vowtro's word for it. */
function Proof({ s, onClose }: { s: Stamp; onClose: () => void }) {
	const file = `vowtro-evidence-${s.seq}.tst`;
	return (
		<Dialog title={`Timestamp of entry #${s.seq}`} onClose={onClose}>
			<div className="grid gap-4">
				<p>
					{s.signer} signed this on {time(s.at)}.{" "}
					{s.trusted
						? "This server knows the authority behind them."
						: "This server does not know the authority behind them, so compare their certificate with the one they publish."}
				</p>
				<div>
					<Download path={`/evidence/stamps/${s.seq}/token`} look="plain">
						Download the signed answer
					</Download>
				</div>
				<Secret
					label="Check it with OpenSSL, next to the file"
					value={`printf %s ${s.hash} > entry.txt\nopenssl ts -verify -data entry.txt -in ${file} -token_in -CAfile authority.pem`}
				/>
				<p className="text-sm text-quiet">
					authority.pem is the root certificate that the service publishes. The export of the
					evidence has the same fingerprint at entry #{s.seq}.
				</p>
			</div>
		</Dialog>
	);
}
