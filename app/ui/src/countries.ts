const names = new Intl.DisplayNames("en", { type: "region", fallback: "none" });
const letters = [..."ABCDEFGHIJKLMNOPQRSTUVWXYZ"];
/** Codes the browser can name that are not countries, or no longer are. */
const NOT_COUNTRIES =
	"AC AN BU CP CQ CS DD DG EA EU EZ FX IC NT QO SU TA TP UK UN XA XB YD YU ZR ZZ".split(" ");

/** Every country by its two-letter code, sorted by name. */
export const COUNTRIES: Record<string, string> = Object.fromEntries(
	letters
		.flatMap((a) => letters.map((b) => a + b))
		.filter((code) => !NOT_COUNTRIES.includes(code))
		.map((code) => [code, names.of(code)] as const)
		.filter((x): x is [string, string] => !!x[1])
		.sort((a, b) => a[1].localeCompare(b[1]))
);
export const countryName = (code: string) => COUNTRIES[code] ?? code;

/** The EU with Iceland, Liechtenstein and Norway. The server has the same list in records.go. */
const EEA =
	"AT BE BG HR CY CZ DK EE FI FR DE GR HU IE IT LV LT LU MT NL PL PT RO SK SI ES SE IS LI NO".split(
		" "
	);
export const outsideEEA = (code: string) => !!code && !EEA.includes(code);
