// What Vowtro is, who made it and under which licence. "Protected by Vowtro" and the staff pages lead here. These are
// the Appropriate Legal Notices of the AGPL, so a changed version has to keep them: see LICENSING.md.
import { type ReactNode, useEffect } from "react";
import type { Session } from "../api.ts";
import { BrandMark } from "../ui.tsx";

export function About({ session }: { session: Session }) {
	const { theme, edition, source_url, user, version } = session;
	const open = edition === "community";
	useEffect(() => {
		document.title = "About Vowtro";
	}, []);
	const link = (href: string, text: string) => (
		<a className="text-link underline underline-offset-4" href={href}>
			{text}
		</a>
	);
	return (
		<main lang="en" className="mx-auto max-w-2xl px-5 py-10 sm:py-16">
			<div className="flex min-w-0 items-center gap-3">
				<BrandMark logo={theme.logo} name={theme.name} />
				<span className="font-display text-xl font-extrabold tracking-tight">{theme.name}</span>
			</div>
			<h1 className="mt-10 text-4xl leading-tight sm:text-5xl sm:leading-tight">About Vowtro</h1>
			<p className="mt-4 text-lg text-pretty">
				Vowtro is software for keeping promises about personal data. {theme.name} uses it to ask for
				consent, answer requests, delete data and check that it stays deleted.
			</p>
			<Part title="Who has your data">
				<p>
					{theme.name} runs this copy and decides what happens with your data. Rivetron makes the
					software. For anything about your data, write to {theme.name}
					{theme.contact && (
						<>
							: <bdi>{theme.contact}</bdi>
						</>
					)}
					.
				</p>
			</Part>
			<Part title="Licence">
				<p>© 2026 Rivetron</p>
				{open ? (
					<>
						<p>
							Vowtro is free software. You may use, study, share and change it under{" "}
							{link("/licences/agpl-3.0.txt", "version 3 of the GNU Affero General Public License")}{" "}
							and {link("/licences/additional-terms.txt", "additional terms")}. It comes with no
							warranty, as far as the law allows.
						</p>
						<p>{link(source_url, "Get the source of this version")}</p>
					</>
				) : (
					<>
						<p>
							This is the commercial edition, under{" "}
							{link("/licences/commercial.txt", "a commercial licence")}. It comes with no warranty,
							as far as the law allows and unless a signed agreement says otherwise.
						</p>
						<p>
							There is also a community edition, which is free software:{" "}
							{link(source_url, "get its source")}.
						</p>
					</>
				)}
				<p>{link("/notices.txt", "Software by others inside Vowtro")}</p>
			</Part>
			{user && (
				<p className="mt-10 border-t pt-5 text-sm text-quiet">
					VTO-02, version {version}, {edition} edition
				</p>
			)}
		</main>
	);
}

function Part({ title, children }: { title: string; children: ReactNode }) {
	return (
		<section className="mt-10 grid gap-3">
			<h2 className="text-2xl">{title}</h2>
			{children}
		</section>
	);
}
