import tailwindcss from "@tailwindcss/vite";
import react from "@vitejs/plugin-react";
import { defineConfig } from "vite";

export default defineConfig({
	plugins: [react(), tailwindcss()],
	build: {
		outDir: "../internal/web/dist",
		emptyOutDir: true,
		// The content security policy only allows files from this server, not data: fonts or scripts.
		assetsInlineLimit: 0,
	},
	server: { proxy: { "/api": process.env.VOWTRO_URL ?? "http://localhost:8080" } },
});
