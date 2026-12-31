// Cloudflare sends a static file only as a whole, and Safari plays no video that it cannot ask for in parts:
// https://developers.cloudflare.com/workers/static-assets/billing-and-limitations/#range-requests
// So the film goes through here. Every other address is served without this code.
import film from "./film.json" with { type: "json" };

/** The first and last byte that were asked for, or nothing if the whole file should be sent */
export function rangeOf(header, size) {
	const [, first, last] = /^bytes=(\d*)-(\d*)$/.exec(header ?? "") ?? [];
	if (!first && !last) return;
	const start = first ? Number(first) : Math.max(0, size - Number(last));
	const end = first && last ? Math.min(Number(last), size - 1) : size - 1;
	return { start, end };
}

/** Lets through the bytes from start to end, and stops reading after them */
function cut(body, start, end) {
	const reader = body.getReader();
	let at = 0;
	return new ReadableStream({
		async pull(controller) {
			while (at <= end) {
				const { done, value } = await reader.read();
				if (done) break;
				const from = Math.max(0, start - at);
				const part = value.subarray(from, end + 1 - at);
				at += value.length;
				if (from < value.length) return controller.enqueue(part);
			}
			controller.close();
			await reader.cancel();
		},
		cancel: (reason) => reader.cancel(reason),
	});
}

export default {
	async fetch(request, env) {
		const whole = await env.ASSETS.fetch(new Request(request.url, { method: request.method }));
		// The stored file does not say how long it is, so the script that makes the film writes it down.
		if (whole.status !== 200) return whole;
		const { size } = film;

		const headers = new Headers(whole.headers);
		headers.set("Accept-Ranges", "bytes");
		headers.set("X-Content-Type-Options", "nosniff");
		const range = request.method === "GET" && rangeOf(request.headers.get("Range"), size);
		if (!range) return new Response(whole.body, { headers });
		const { start, end } = range;
		if (start > end) {
			await whole.body.cancel();
			return new Response(null, { status: 416, headers: { "Content-Range": `bytes */${size}` } });
		}
		headers.set("Content-Range", `bytes ${start}-${end}/${size}`);
		headers.set("Content-Length", String(end + 1 - start));
		return new Response(cut(whole.body, start, end), { status: 206, headers });
	},
};
