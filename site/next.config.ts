import path from "node:path";
import type { NextConfig } from "next";

// "/vowtro" on GitHub Pages; empty on our own domain
const basePath = process.env.BASE_PATH ?? "";

const nextConfig: NextConfig = {
	// The machine on the page is the one from the film, in docs/explainer/src.
	turbopack: { root: path.join(import.meta.dirname, "..") },
	output: "export",
	trailingSlash: true,
	basePath,
	// next/image does not add it to a file from public
	env: { NEXT_PUBLIC_BASE_PATH: basePath },
	images: {
		unoptimized: true,
	},
};

export default nextConfig;
