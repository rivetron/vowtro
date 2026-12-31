import type { MetadataRoute } from "next";
import { DATA } from "@/data/data";

export const dynamic = "force-static";

export default function sitemap(): MetadataRoute.Sitemap {
	return ["/", "/security/", "/privacy/", "/ai-info/"].map((path) => ({ url: DATA.url + path }));
}
