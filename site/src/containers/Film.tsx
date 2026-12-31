"use client";

import { useEffect, useRef, useState } from "react";
import { Spinner } from "@/components/icons/Spinner";
import { cx } from "@/utils/tailwind";

const FILM = `${process.env.NEXT_PUBLIC_BASE_PATH ?? ""}/film`;

/** The film about how it all works. Its files are made by docs/explainer/src/web.mjs, and none but the cover loads before play. */
export function Film() {
	const video = useRef<HTMLVideoElement>(null);
	const [started, setStarted] = useState(false);
	const [loading, setLoading] = useState(false);
	const [words, setWords] = useState("");
	useEffect(() => {
		const track = video.current?.textTracks[0];
		if (!started || !track) return;
		// The play button goes away, so whoever used it from the keyboard lands on the controls.
		video.current?.focus();
		// Captions over the film would cover its own words, so they go under it. The player can still show them, for full screen.
		track.mode = "hidden";
		const read = () => setWords((track.activeCues?.[0] as VTTCue | undefined)?.text ?? "");
		track.addEventListener("cuechange", read);
		return () => track.removeEventListener("cuechange", read);
	}, [started]);
	return (
		<div data-reveal className="mt-[clamp(2.5rem,5vw,4rem)]">
			<div className="flex flex-wrap items-baseline gap-x-6 gap-y-2">
				<h3 className="font-display text-[clamp(1.6rem,3.2vw,2.5rem)] leading-none font-extrabold tracking-[-0.06em]">
					Watch it work
				</h3>
				<p className="min-w-0 flex-1 basis-72 leading-relaxed text-pretty">
					One request from start to finish, and the rest of Vowtro, in under four minutes. Every
					screen is from the demo, with made-up people.
				</p>
			</div>
			<div className="relative mt-6 overflow-hidden rounded-card border border-border">
				<video
					ref={video}
					// The cover is a picture from the film. Its progress line would be cut by the round corners.
					className={cx("block aspect-video w-full origin-top bg-card", !started && "scale-[1.02]")}
					src={`${FILM}/how-vowtro-works.mp4`}
					poster={`${FILM}/cover.webp`}
					preload="none"
					playsInline
					controls={started}
					aria-label="How Vowtro works"
					onPlaying={() => setStarted(true)}
				>
					<track kind="captions" src={`${FILM}/captions.vtt`} srcLang="en" label="English" />
				</video>
				{!started && (
					<button
						type="button"
						className="group absolute inset-0 grid cursor-pointer place-items-end p-3 sm:p-4"
						onClick={() => {
							setLoading(true);
							// If the browser will not start it, its own controls take over.
							video.current?.play().catch(() => setStarted(true));
						}}
					>
						{/* The cover is pale in both themes, so the button stays dark. */}
						<span className="pill dark:border-background dark:bg-background dark:text-foreground">
							{loading ? "Loading the film" : "Play the film"}
							<span className="disc transition-transform group-hover:scale-110">
								{loading ? (
									<Spinner />
								) : (
									<svg
										viewBox="0 0 16 16"
										width="1em"
										height="1em"
										fill="currentColor"
										aria-hidden="true"
									>
										<path d="M5 2.8v10.4L13 8z" />
									</svg>
								)}
							</span>
						</span>
					</button>
				)}
			</div>
			<p
				className={cx(
					"mt-4 min-h-[4.5em] leading-relaxed text-pretty sm:min-h-[3.25em]",
					started ? "text-foreground" : "text-sm text-muted-foreground"
				)}
			>
				{started ? words : "With sound and captions. The voice is computer generated."}
			</p>
		</div>
	);
}
