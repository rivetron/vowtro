import { useState } from "react";
import { call, type Purpose, useLoad, type Vendor } from "../api.ts";
import { COUNTRIES, countryName, outsideEEA } from "../countries.ts";
import { useCan, useSession } from "../session.ts";
import { Table } from "../table.tsx";
import {
	Badge,
	Button,
	Choices,
	Dialog,
	Empty,
	Form,
	Input,
	Loaded,
	Menu,
	Page,
	Select,
} from "../ui.tsx";
import { day, SAFEGUARD } from "../words.ts";

const CONTRACT = {
	missing: "No contract",
	requested: "Contract requested",
	signed: "Contract signed",
};
const TONE = { missing: "bad", requested: "warn", signed: "good" } as const;
const BLANK: Vendor = {
	id: "",
	name: "",
	website: "",
	data_shared: "",
	purpose: "",
	contract: "missing",
	renews_on: null,
	country: "",
	safeguard: "",
	purposes: [],
};

/** What GDPR still asks about where this vendor handles the data. */
const unsafe = (v: Vendor) =>
	!v.country
		? "No country yet"
		: outsideEEA(v.country) && !v.safeguard
			? `${countryName(v.country)}, without a safeguard`
			: "";

export function Vendors() {
	const list = useLoad<Vendor[]>("/vendors");
	const can = useCan("approver");
	const { modules } = useSession();
	const [editing, setEditing] = useState<Vendor | null>(null);
	return (
		<Page
			title="Vendors"
			intro="Companies you share personal data with, and whether a contract covers it."
			action={can && <Button onClick={() => setEditing(BLANK)}>Add vendor</Button>}
		>
			<Loaded from={list}>
				{(rows) => (
					<Table
						name="vendors"
						rows={rows}
						text={(v) => `${v.name} ${v.data_shared} ${v.purpose} ${CONTRACT[v.contract]}`}
						filters={{
							"No contract": (v) => v.contract === "missing",
							Requested: (v) => v.contract === "requested",
							Signed: (v) => v.contract === "signed",
						}}
						empty={
							<Empty title="No vendors yet">
								Start with whoever hosts your database and sends your emails.
							</Empty>
						}
						columns={[
							{
								label: "Vendor",
								sort: (v) => v.name.toLowerCase(),
								cell: (v) => (
									<>
										<span className="block font-semibold">{v.name}</span>
										{v.website && (
											<a
												className="text-sm text-link underline-offset-4 hover:underline"
												href={v.website}
												target="_blank"
												rel="noreferrer"
											>
												{v.website.replace(/^https?:\/\/|\/$/g, "")}
											</a>
										)}
										<span className="block text-sm text-quiet md:hidden">
											{v.data_shared && `Gets ${v.data_shared}`}
										</span>
										{modules.gdpr && unsafe(v) && (
											<span className="block text-sm text-warn">{unsafe(v)}</span>
										)}
									</>
								),
							},
							{
								label: "Gets",
								wide: true,
								className: "text-quiet",
								cell: (v) => v.data_shared || "Not said",
							},
							{
								label: "What for",
								wide: true,
								className: "text-quiet",
								cell: (v) => v.purpose || "Not said",
							},
							{
								label: "Contract",
								sort: (v) => Object.keys(CONTRACT).indexOf(v.contract),
								cell: (v) => <Badge tone={TONE[v.contract]}>{CONTRACT[v.contract]}</Badge>,
							},
							{
								label: "Renews",
								wide: true,
								className: "whitespace-nowrap text-quiet",
								sort: (v) => v.renews_on ?? "~",
								cell: (v) => (v.renews_on ? day(v.renews_on) : "No date"),
							},
						]}
						start={["Vendor", false]}
						menu={
							can
								? (v) => (
										<Menu
											label={`Actions for ${v.name}`}
											items={[
												{ label: "Edit", run: () => setEditing(v) },
												{
													label: "Remove",
													danger: true,
													ask: `Remove ${v.name}?`,
													run: async () => {
														await call("DELETE", `/vendors/${v.id}`);
														await list.reload();
													},
												},
											]}
										/>
									)
								: undefined
						}
					/>
				)}
			</Loaded>
			{editing && (
				<Edit
					start={editing}
					onClose={() => setEditing(null)}
					onDone={() => {
						setEditing(null);
						list.reload();
					}}
				/>
			)}
		</Page>
	);
}

function Edit({
	start,
	onClose,
	onDone,
}: {
	start: Vendor;
	onClose: () => void;
	onDone: () => void;
}) {
	const [v, setV] = useState(start);
	const { modules } = useSession();
	const purposes = useLoad<Purpose[]>(modules.gdpr ? "/purposes" : null);
	const set = (next: Partial<Vendor>) => setV({ ...v, ...next });
	return (
		<Dialog title={start.id ? `Edit ${start.name}` : "Add a vendor"} onClose={onClose}>
			<Form
				submit="Save"
				onSubmit={async () => {
					await call("PUT", "/vendors", v);
					onDone();
				}}
			>
				<Input label="Name" required value={v.name} onChange={(name) => set({ name })} />
				<Input
					label="Personal data they get"
					placeholder="email addresses"
					value={v.data_shared}
					onChange={(data_shared) => set({ data_shared })}
				/>
				<Input
					label="What for?"
					placeholder="sending newsletters"
					value={v.purpose}
					onChange={(purpose) => set({ purpose })}
				/>
				{modules.gdpr && (
					<>
						{purposes.data && purposes.data.length > 0 && (
							<Choices
								legend="Which of your purposes do they work for?"
								options={Object.fromEntries(purposes.data.map((p) => [p.key, p.name]))}
								value={v.purposes}
								onChange={(p) => set({ purposes: p })}
							/>
						)}
						<div className="grid gap-5 sm:grid-cols-2">
							<Select
								label="Where do they handle it?"
								value={v.country}
								onChange={(country) => set({ country })}
								options={{ "": "Choose a country", ...COUNTRIES }}
							/>
							{outsideEEA(v.country) && (
								<Select
									label="What protects it there?"
									hint="GDPR asks for one of these outside the EEA."
									value={v.safeguard}
									onChange={(s) => set({ safeguard: s as Vendor["safeguard"] })}
									options={SAFEGUARD}
								/>
							)}
						</div>
					</>
				)}
				<div className="grid gap-5 sm:grid-cols-2">
					<Select
						label="Contract"
						value={v.contract}
						onChange={(c) => set({ contract: c as Vendor["contract"] })}
						options={CONTRACT}
					/>
					<Input
						label="Renewal date"
						type="date"
						value={v.renews_on ?? ""}
						onChange={(renews_on) => set({ renews_on: renews_on || null })}
					/>
				</div>
				<Input
					label="Website"
					type="url"
					placeholder="https://"
					value={v.website}
					onChange={(website) => set({ website })}
				/>
			</Form>
		</Dialog>
	);
}
