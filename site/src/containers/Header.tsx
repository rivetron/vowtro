"use client";

import Link from "next/link";
import { usePathname } from "next/navigation";
import { useEffect, useRef, useState } from "react";
import { useGlide } from "@/components/animated/useGlide";
import { ThemeToggle } from "@/components/theme/ThemeToggle";
import { Brand } from "@/containers/Brand";
import { NAV } from "@/data/data";
import { cx } from "@/utils/tailwind";

/** Same bar as workbench: a floating pill of links, with the part on screen filled with ink.
    It tucks away while scrolling down and comes back on the way up. */
export function Header() {
	const [open, setOpen] = useState(false);
	const [scrolled, setScrolled] = useState(false);
	const [hidden, setHidden] = useState(false);
	const [current, setCurrent] = useState("");
	// The home page opens on the hero, which is ink. The bar takes its colours while it is over it.
	const path = usePathname();
	const [onHero, setOnHero] = useState(path === "/");
	const last = useRef(0);
	const links = useGlide<HTMLUListElement>(current);

	useEffect(() => {
		const onScroll = () => {
			const y = window.scrollY;
			setScrolled(y > 8);
			if (y > 160 && y > last.current + 2) setHidden(true);
			else if (y < last.current - 2) setHidden(false);
			last.current = y;
			const hero = document.getElementById("hero");
			setOnHero(!!hero && hero.getBoundingClientRect().bottom > 72);
			// The last part whose top has passed the upper third of the screen.
			const passed = [...document.querySelectorAll<HTMLElement>("main section")].filter(
				(s) => s.getBoundingClientRect().top < window.innerHeight / 3
			);
			setCurrent(passed.at(-1)?.id ?? "");
		};
		onScroll();
		window.addEventListener("scroll", onScroll, { passive: true });
		return () => window.removeEventListener("scroll", onScroll);
	}, [path]);

	useEffect(() => {
		if (!open) return;
		const onKey = (e: KeyboardEvent) => e.key === "Escape" && setOpen(false);
		window.addEventListener("keydown", onKey);
		return () => window.removeEventListener("keydown", onKey);
	}, [open]);

	return (
		<header
			className={cx(
				"fixed inset-x-0 top-0 z-30 text-foreground transition-transform duration-500 ease-out-expo focus-within:translate-y-0",
				hidden && !open && "-translate-y-[110%]",
				onHero && "inv"
			)}
		>
			<div
				className={cx(
					"absolute inset-0 -z-10 border-b transition-[background-color,border-color] duration-500",
					scrolled || open
						? "border-border/70 bg-background/85 backdrop-blur-xl"
						: "border-transparent bg-transparent"
				)}
			/>
			<nav
				aria-label="Main"
				className="page grid grid-cols-[1fr_auto] items-center gap-3 py-3.5 lg:grid-cols-[1fr_auto_1fr]"
			>
				<div className="justify-self-start">
					<Brand />
				</div>
				<ul
					ref={links}
					className={cx(
						"glide hidden items-center gap-0.5 rounded-full border border-border p-1 lg:flex",
						// Solid over the hero, where the machine passes behind it
						onHero ? "bg-card" : "bg-card/70 backdrop-blur"
					)}
				>
					{NAV.map((n) => (
						<li key={n.id}>
							<Link
								href={`/#${n.id}`}
								aria-current={n.id === current ? "true" : undefined}
								className={cx(
									"block rounded-full px-3.5 py-2 text-[0.8125rem] leading-snug transition-colors duration-300",
									n.id === current
										? "bg-foreground text-background"
										: "text-muted-foreground hover:text-foreground"
								)}
							>
								{n.label}
							</Link>
						</li>
					))}
				</ul>
				<div className="flex items-center gap-2 justify-self-end">
					<ThemeToggle />
					<button
						type="button"
						onClick={() => setOpen(!open)}
						aria-expanded={open}
						aria-controls="site-menu"
						aria-label="Menu"
						className="grid size-11 place-items-center lg:hidden"
					>
						<span className="relative block h-3 w-6">
							<span
								className={cx(
									"absolute top-0 left-0 h-[1.5px] w-full bg-current transition-transform duration-300",
									open && "translate-y-[5.25px] rotate-45"
								)}
							/>
							<span
								className={cx(
									"absolute bottom-0 left-0 h-[1.5px] w-full bg-current transition-transform duration-300",
									open && "-translate-y-[5.25px] -rotate-45"
								)}
							/>
						</span>
					</button>
				</div>
			</nav>
			<div
				id="site-menu"
				inert={!open}
				className={cx(
					"page grid transition-[grid-template-rows,opacity] duration-500 ease-out-expo lg:hidden",
					open ? "grid-rows-[1fr] pb-5 opacity-100" : "grid-rows-[0fr] opacity-0"
				)}
			>
				<ul className="overflow-hidden">
					{NAV.map((n, i) => (
						<li key={n.id}>
							<Link
								href={`/#${n.id}`}
								onClick={() => setOpen(false)}
								className="flex items-baseline justify-between border-b border-border py-3"
							>
								<span className="font-display text-2xl font-extrabold tracking-[-0.04em]">
									{n.label}
								</span>
								<span className="label">{String(i + 1).padStart(2, "0")}</span>
							</Link>
						</li>
					))}
				</ul>
			</div>
		</header>
	);
}
