import { useSearchParams } from "react-router";
import { useCan } from "../../session.ts";
import { Page, Segments } from "../../ui.tsx";
import { AskPeople } from "./AskPeople.tsx";
import { PageSetup } from "./PageSetup.tsx";
import { Records } from "./Records.tsx";
import { WhatsApp } from "./WhatsApp.tsx";

const PARTS = { records: "Records", ask: "Ask people", page: "Consent page", whatsapp: "WhatsApp" };
type Part = keyof typeof PARTS;

export function Consents() {
	const admin = useCan("admin");
	const [params, setParams] = useSearchParams();
	const { whatsapp: _, ...others } = PARTS;
	const parts: Partial<Record<Part, string>> = admin ? PARTS : others;
	const part = (Object.keys(parts) as Part[]).find((k) => k === params.get("show")) ?? "records";
	return (
		<Page
			title="Consent"
			intro="Ask people what you may use their data for, keep proof of each answer, and see what they took back."
		>
			<Segments
				label="Part of consent"
				value={part}
				options={parts as Record<Part, string>}
				onChange={(show) => setParams({ show }, { replace: true })}
			/>
			<div key={part} className="page-in grid grid-cols-1 gap-5">
				{part === "records" && <Records />}
				{part === "ask" && <AskPeople />}
				{part === "page" && <PageSetup />}
				{part === "whatsapp" && <WhatsApp />}
			</div>
		</Page>
	);
}
