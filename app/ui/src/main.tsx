import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { BrowserRouter } from "react-router";
import { App } from "./App.tsx";
import { Panel } from "./panel/Panel.tsx";
import { measureScrollbar } from "./theme.ts";
import "./index.css";

measureScrollbar();
createRoot(document.getElementById("root") as HTMLElement).render(
	<StrictMode>
		{window.location.pathname === "/panel" ? (
			<Panel />
		) : (
			<BrowserRouter>
				<App />
			</BrowserRouter>
		)}
	</StrictMode>
);
