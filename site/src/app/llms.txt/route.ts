import { factsText } from "@/data/facts";

export const dynamic = "force-static";

export const GET = () =>
	new Response(factsText(), { headers: { "Content-Type": "text/plain; charset=utf-8" } });
