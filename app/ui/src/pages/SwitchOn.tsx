import { call, type Session } from "../api.ts";
import { useSession } from "../session.ts";
import { Badge, Button, Problem, useAction } from "../ui.tsx";

/** Turns a module on where it is set up, so nobody has to look for it in the list of modules. */
export function SwitchOn({ module }: { module: keyof Session["modules"] }) {
	const { modules, refresh } = useSession();
	const { busy, error, run } = useAction();
	if (modules[module]) return <Badge tone="good">On</Badge>;
	return (
		<div className="grid gap-2">
			<Button
				busy={busy}
				onClick={() =>
					run(async () => {
						await call("PUT", `/modules/${module}`, { enabled: true });
						await refresh();
					})
				}
			>
				Switch it on
			</Button>
			<Problem text={error} />
		</div>
	);
}
