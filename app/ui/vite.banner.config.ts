import { defineConfig } from "vite";

const SCRIPTS = {
	banner: { entry: "src/banner/banner.ts", name: "VowtroBanner" },
	panel: { entry: "src/panel/panel.ts", name: "VowtroPanel" },
	consent: { entry: "src/consent/embed.ts", name: "VowtroConsent" },
};

// Plain scripts for customers' websites, next to the app's own files. One is built at a time, named by --mode.
export default defineConfig(({ mode }) => {
	const { entry, name } = SCRIPTS[mode as keyof typeof SCRIPTS];
	return {
		publicDir: false,
		define: { "process.env.NODE_ENV": '"production"' },
		build: {
			outDir: "../internal/web/dist",
			emptyOutDir: false,
			target: "es2022",
			lib: { entry, name, formats: ["iife"], fileName: () => `${mode}.js` },
		},
	};
});
