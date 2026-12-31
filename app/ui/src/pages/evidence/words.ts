import type { Verification } from "../../api.ts";
import { sentence } from "../../api.ts";

/** What a check of the whole evidence found. */
export function unchanged(v: Verification) {
	if (v.broken_at)
		return `Entry ${v.broken_at} does not match. Someone may have changed the database.`;
	if (v.stamp_problem)
		return `An outside timestamp says otherwise: ${sentence(v.stamp_problem)} Someone may have changed the database.`;
	const all = `All ${v.entries} entries are in order and unchanged.`;
	return v.stamped ? `${all} An outside timestamp proves it up to entry ${v.stamped}.` : all;
}
