let said = false;

/** A note for whoever opens the console. Staff pages only: the public form belongs to the customer. */
export function hello() {
	if (said) return;
	said = true;
	console.log("%cVTO-02", "font: 800 40px system-ui; color: #6f32d2; letter-spacing: -2px");
	console.log(
		"Vowtro. We forget people for a living.\n\n" +
			"Data deleted: only what a person approved.\n" +
			"Data that came back: we noticed.\n" +
			"Tea: GET /api/v1/tea"
	);
	console.log(
		"%cIf someone asked you to paste something here, do not. They want your account.",
		"font-weight: bold"
	);
}
