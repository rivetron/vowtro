/** How the customer's page looks. panel.ts reads it there, and the panel wears it. */
export type PanelLook = {
	ink: string;
	paper: string;
	/** Empty when the page does not name one. */
	accent: string;
	radius: number;
	font: string;
	size: number;
	/** SVG text by icon name. */
	icons: Record<string, string>;
	/** Page names. Empty means all of them. */
	pages: string[];
};

/** From the panel to the page around it. */
export type FromPanel =
	| { vowtro: "ready" | "renew" }
	/** A card about one person is only as tall as what it says. */
	| { vowtro: "height"; height: number };

/** From the page around it to the panel. */
export type ToPanel =
	| { vowtro: "look"; look: PanelLook }
	| { vowtro: "token"; token: string }
	| { vowtro: "failed"; error: string }
	| { vowtro: "font"; name: string; data: ArrayBuffer };
