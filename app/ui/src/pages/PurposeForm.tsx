import { useState } from "react";
import { call, type Purpose } from "../api.ts";
import { useSession } from "../session.ts";
import { Dialog, Form, Input, Select, TextArea } from "../ui.tsx";
import { BASIS } from "../words.ts";

export const BLANK_PURPOSE: Purpose = {
	id: "",
	key: "",
	name: "",
	description: "",
	legal_basis: "",
	basis_note: "",
	people: "",
	assessment: "",
	assessment_note: "",
};

export const ASSESSMENT = {
	"": "Not decided yet",
	not_needed: "Not needed, the risk is low",
	done: "Done",
};

/** What the note under each legal basis should say. */
const NOTE: Partial<Record<Purpose["legal_basis"], string>> = {
	legal_obligation: "Which law?",
	public_task: "Which task, and under which law?",
	legitimate_interests: "Which interest, and why it does not harm people",
};

export function PurposeForm({
	purpose,
	onClose,
	onDone,
}: {
	purpose: Purpose;
	onClose: () => void;
	onDone: () => void;
}) {
	const { modules } = useSession();
	const [p, setP] = useState(purpose);
	const set = (next: Partial<Purpose>) => setP({ ...p, ...next });
	const key =
		purpose.key ||
		p.key ||
		p.name
			.toLowerCase()
			.replace(/[^a-z0-9]+/g, "-")
			.replace(/^-|-$/g, "");
	return (
		<Dialog title={purpose.key ? `Edit ${purpose.name}` : "Add a purpose"} onClose={onClose}>
			<Form
				submit="Save"
				onSubmit={async () => {
					await call("PUT", "/purposes", { ...p, key });
					onDone();
				}}
			>
				<Input
					label="Name"
					placeholder="Marketing"
					required
					value={p.name}
					onChange={(name) => set({ name })}
				/>
				<Input
					label="Key"
					hint="Your website uses this in API calls. It cannot change later."
					disabled={!!purpose.key}
					value={key}
					onChange={(k) => set({ key: k })}
				/>
				<TextArea
					label="What does it cover?"
					value={p.description}
					onChange={(description) => set({ description })}
				/>
				{modules.gdpr && (
					<>
						<Input
							label="Whose data is it?"
							placeholder="Customers and people on the newsletter"
							value={p.people}
							onChange={(people) => set({ people })}
						/>
						<Select
							label="Legal basis"
							hint="GDPR allows a use only for one of these reasons (Article 6)."
							value={p.legal_basis}
							onChange={(v) => set({ legal_basis: v as Purpose["legal_basis"] })}
							options={BASIS}
						/>
						{NOTE[p.legal_basis] && (
							<Input
								label={NOTE[p.legal_basis] as string}
								hint="People read this in your privacy notice."
								value={p.basis_note}
								onChange={(basis_note) => set({ basis_note })}
							/>
						)}
						<Select
							label="Risk assessment (DPIA)"
							hint="Needed first when a use is likely to be a high risk for people, such as profiling or health data on a large scale (Article 35)."
							value={p.assessment}
							onChange={(v) => set({ assessment: v as Purpose["assessment"] })}
							options={ASSESSMENT}
						/>
						{p.assessment && (
							<Input
								label={p.assessment === "done" ? "Where is it?" : "Why not?"}
								value={p.assessment_note}
								onChange={(assessment_note) => set({ assessment_note })}
							/>
						)}
					</>
				)}
			</Form>
		</Dialog>
	);
}
