// Prints the licence of every package that ends up in the web pages. cmd/notices adds the ones in the program.
import { execFileSync } from "node:child_process";
import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";

console.log("Vowtro contains the open source software below. Thank you to everyone who wrote it.");
const here = import.meta.dirname;
const list = (...args) =>
	execFileSync("npm", ["ls", "--parseable", ...args], { cwd: here, encoding: "utf8" })
		.trim()
		.split("\n")
		.filter((path) => path !== here);
// The rest of the tools stay behind, but Tailwind writes its own styles into ours.
for (const path of new Set([...list("--omit=dev", "--all"), join(here, "node_modules/tailwindcss")])) {
	const { name, version } = JSON.parse(readFileSync(join(path, "package.json"), "utf8"));
	// Descriptions of types, which are gone once the pages are built.
	if (name.startsWith("@types/") || name === "csstype") continue;
	const files = readdirSync(path).filter((f) => /^(licen[cs]e|copying|notice)/i.test(f));
	if (!files.length) throw new Error(`${name} has no licence file; look at it before you ship it`);
	console.log(
		`\n${"=".repeat(80)}\n${name} ${version}\nSource: https://www.npmjs.com/package/${name}/v/${version}\n`
	);
	for (const f of files) console.log(readFileSync(join(path, f), "utf8").trim());
}
