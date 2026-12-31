import Link from "next/link";
import { Headline } from "@/components/animated/Headline";
import { Arrow } from "@/components/icons/Arrow";

export default function NotFound() {
	return (
		<section className="page grid min-h-[80svh] content-center justify-items-start py-32">
			<p className="label mb-5">404 · Deleted, or never here</p>
			<Headline
				as="h1"
				text="Nothing here. *We checked twice.*"
				immediate
				className="text-[clamp(3rem,7.2vw,6.4rem)]"
			/>
			<Link href="/" className="pill mt-8">
				Back to the start
				<span className="disc">
					<Arrow />
				</span>
			</Link>
		</section>
	);
}
