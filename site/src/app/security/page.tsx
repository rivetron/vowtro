import type { Metadata } from "next";
import { Article, Part, Points } from "@/components/Article";
import { DATA } from "@/data/data";
import { FACTS_DATE } from "@/data/facts";

export const metadata: Metadata = {
	title: "Security",
	description:
		"How Vowtro protects what it can reach, who is responsible for what, and what is still open.",
};

/** The full version is docs/security.md. Change both together. */
const DUTIES = [
	["The server, its updates and its firewall", "You"],
	["The secret key and the backups", "You"],
	["Web address and certificate", "You"],
	["Fixes for Vowtro itself", "Us. You install them"],
	["Who may sign in, and with which role", "You"],
	["Approving a deletion", "You"],
];

export default function Security() {
	return (
		<Article
			label={`Security · checked ${FACTS_DATE}`}
			title="Ask us *the hard part.*"
			lead="Vowtro can delete data, so it should be harder to misuse than anything it connects to. No system is impossible to break into. We make it hard, keep the damage small, and make sure it shows."
		>
			<Part title="What we do not have yet">
				<Points
					items={[
						"A security test by someone outside. So far the people who built it are the ones who checked it",
						"A SOC 2 report, an ISO 27001 certificate, or a review by a lawyer",
						"SAML sign-in, or accounts that are added and removed by themselves. People who only view may skip the second step",
						"A guard that is on from the start against someone with the database removing the newest evidence. Edits always show. A cut-off end shows only after you choose an outside timestamp service",
					]}
				/>
			</Part>
			<Part title="Kept apart">
				<Points
					items={[
						"You run your own copy, with its own database, network and key. No other customer is on it, and neither are we",
						"Its database answers only the app and cannot reach the internet",
						"Your systems can stay read-only. Vowtro finds the data, your own team deletes it, and Vowtro checks",
						"The app cannot change the tables of its own database, or alter evidence in it",
					]}
				/>
			</Part>
			<Part title="Who can do what">
				<Points
					items={[
						"Viewers see requests, but not who they are about. Approvers can approve deletions. Admins can change settings",
						"An approved deletion waits an hour, or as long as you choose. Until then an approver can cancel it",
						"An API key gets only the permissions chosen for it. None of them can approve a deletion",
						"An AI assistant can read the state of things without seeing a person's details. It cannot change anything",
						"People can sign in with their Google, Microsoft or other company account. It says who they are, and never what they may do",
						"A test calls every address in the app as a stranger, a key, a viewer and an approver, and fails if one of them gets too far",
					]}
				/>
			</Part>
			<Part title="Locked">
				<Points
					items={[
						"Connections, open requests and two-step secrets are encrypted with a key that is not in the database",
						"Backups are encrypted as they are made",
						"If someone may have seen the key, one command changes it and locks everything again with a new one",
						"Each release is signed and lists every part in it. A script refuses one that was changed",
						"A request from the form waits until its sender confirms it from their own inbox, or a person has checked them",
						"A person's details are wiped from a request when it closes",
						"Passwords are stored as slow hashes. Links sent to people end by themselves",
						"If you connect Slack, Teams or another team tool, messages there carry a reference and a link, never a person's name or data",
						"Vowtro sends us nothing. There is no tracking in the product, and none on this website",
					]}
				/>
			</Part>
			<Part title="Who looks after what">
				<div className="overflow-x-auto rounded-card border border-border">
					<table className="w-full text-left text-sm sm:text-[0.9375rem]">
						<thead className="bg-card">
							<tr>
								<th scope="col" className="label px-3 py-3 sm:px-4">
									Task
								</th>
								<th scope="col" className="label px-3 py-3 sm:px-4">
									Who
								</th>
							</tr>
						</thead>
						<tbody>
							{DUTIES.map(([task, who]) => (
								<tr key={task} className="border-t border-border align-top">
									<th scope="row" className="px-3 py-3 sm:px-4 font-medium">
										{task}
									</th>
									<td className="px-3 py-3 sm:px-4 text-muted-foreground">{who}</td>
								</tr>
							))}
						</tbody>
					</table>
				</div>
			</Part>
			<Part title="SOC 2, plainly">
				<p>
					A SOC 2 report is an independent auditor's opinion on a service that a company runs. You
					run Vowtro yourself, so it is part of your systems and your audit, and a report of ours
					would not cover it. The readiness module helps you prepare for your own audit. It does not
					produce a report, and it says which controls a person still has to check.
				</p>
			</Part>
			{DATA.email && (
				<Part title="Found a weakness?">
					<p>
						Write to{" "}
						<a href={`mailto:${DATA.email}`} className="underline underline-offset-4">
							{DATA.email}
						</a>
						. If you test in good faith and leave other people's data alone, we will not take legal
						steps.
					</p>
				</Part>
			)}
		</Article>
	);
}
