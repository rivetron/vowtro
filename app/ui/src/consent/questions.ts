/** What the server sends for the consent page, a private link and the form on a customer's website. */
export type Use = { key: string; name: string; description: string };
/** Every public page comes in one language, with the names of the others it has. */
export type Spoken = { language: string; languages: string[]; words: Record<string, string> };
export type Questions = Spoken & {
	uses: Use[];
	/** Names the exact words above, so an answer proves what was read. */
	wording: string;
	notice_url: string;
	mark: boolean;
	by_email: boolean;
	whatsapp: string;
};

const RTL = ["ar", "fa", "he", "ks", "sd", "ur"];
export const direction = (code: string) => (RTL.includes(code) ? "rtl" : "ltr");

/** Languages of India that some browsers have no name for. They would show the bare code. */
const UNNAMED: Record<string, string> = {
	brx: "Bodo",
	ks: "Kashmiri",
	mni: "Manipuri",
	sat: "Santali",
};

/** A language's name, in itself unless told otherwise. */
export function languageName(code: string, inLanguage = code) {
	try {
		const name = new Intl.DisplayNames([inLanguage], { type: "language" }).of(code);
		return !name || name === code ? (UNNAMED[code] ?? code) : name;
	} catch {
		return code;
	}
}
