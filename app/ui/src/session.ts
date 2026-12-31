import { createContext, useContext, useSyncExternalStore } from "react";
import type { Overview, Role, Session, User } from "./api.ts";
import type { Look } from "./theme.ts";

type SignedIn = Session & {
	user: User;
	refresh: () => Promise<void>;
	look: Look;
	setLook: (l: Look) => void;
	signOut: () => void;
};

export const SessionContext = createContext<SignedIn | null>(null);

export function useSession() {
	const s = useContext(SessionContext);
	if (!s) throw new Error("not signed in");
	return s;
}

const order: Role[] = ["viewer", "approver", "admin"];
export function useCan(role: Role) {
	return order.indexOf(useSession().user.role) >= order.indexOf(role);
}

/** What waits for a person, loaded once for the sidebar and the overview. */
export const CountsContext = createContext<{
	data: Overview | null;
	error: string;
	reload: () => Promise<void>;
}>({ data: null, error: "", reload: async () => {} });
export const useCounts = () => useContext(CountsContext);

/** Follows a media query, such as the width of the window or the device's dark mode. */
export function useMedia(query: string) {
	return useSyncExternalStore(
		(changed) => {
			const list = window.matchMedia(query);
			list.addEventListener("change", changed);
			return () => list.removeEventListener("change", changed);
		},
		() => window.matchMedia(query).matches
	);
}
