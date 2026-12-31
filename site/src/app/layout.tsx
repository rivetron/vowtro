import "./globals.css";

import { GeistPixelSquare } from "geist/font/pixel";
import type { Metadata, Viewport } from "next";
import { DM_Sans, Geist_Mono, Manrope } from "next/font/google";

import { EasterEggs } from "@/components/animated/EasterEggs";
import { Reveal } from "@/components/animated/Reveal";
import { ThemeProvider } from "@/components/theme/ThemeProvider";

import { Footer } from "@/containers/Footer";
import { Header } from "@/containers/Header";

import { DATA } from "@/data/data";

import { cx } from "@/utils/tailwind";

// Manrope for display, DM Sans for text, Geist Mono for labels and
// code, Geist Pixel Square for the one emphasis phrase per headline
const manrope = Manrope({
	subsets: ["latin"],
	variable: "--font-manrope",
	display: "swap",
});

const dmSans = DM_Sans({
	subsets: ["latin"],
	variable: "--font-dm-sans",
	display: "swap",
});

const geistMono = Geist_Mono({
	subsets: ["latin"],
	variable: "--font-geist-mono",
	display: "swap",
});

export const viewport: Viewport = {
	themeColor: [
		{ media: "(prefers-color-scheme: light)", color: "#f2eee7" },
		{ media: "(prefers-color-scheme: dark)", color: "#120d1c" },
	],
};

export const metadata: Metadata = {
	metadataBase: new URL(DATA.url),
	// The same pages are also on workers.dev, which search engines should not list.
	alternates: { canonical: "./" },
	title: {
		default: `${DATA.name}: privacy that runs itself, with proof`,
		template: `%s | ${DATA.name}`,
	},
	description: DATA.description,
	openGraph: {
		title: DATA.name,
		description: DATA.description,
		siteName: DATA.name,
		locale: "en_IN",
		type: "website",
	},
	// The picture is app/opengraph-image.png
	twitter: { card: "summary_large_image" },
	robots: {
		index: true,
		follow: true,
	},
};

export default function RootLayout({
	children,
}: Readonly<{
	children: React.ReactNode;
}>) {
	return (
		<html
			lang="en"
			id="top"
			data-scroll-behavior="smooth"
			suppressHydrationWarning
			className={cx(
				manrope.variable,
				dmSans.variable,
				geistMono.variable,
				GeistPixelSquare.variable
			)}
		>
			<head>
				<script
					// biome-ignore lint/security/noDangerouslySetInnerHtml: one static line, no input
					dangerouslySetInnerHTML={{ __html: "document.documentElement.classList.add('js')" }}
				/>
			</head>
			<body className="antialiased">
				<ThemeProvider attribute="class" defaultTheme="light">
					<a
						href="#main"
						className="sr-only rounded-inner bg-foreground px-4 py-3 text-background focus:not-sr-only focus:fixed focus:top-3 focus:left-3 focus:z-40"
					>
						Skip to the content
					</a>
					<Header />
					<main id="main" tabIndex={-1} className="outline-none">
						{children}
					</main>
					<Footer />
					<Reveal />
					<EasterEggs />
				</ThemeProvider>
			</body>
		</html>
	);
}
