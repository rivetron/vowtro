import {
	type ButtonHTMLAttributes,
	type CSSProperties,
	createContext,
	type FormEvent,
	type InputHTMLAttributes,
	type ReactNode,
	type SelectHTMLAttributes,
	type TextareaHTMLAttributes,
	useContext,
	useEffect,
	useId,
	useLayoutEffect,
	useRef,
	useState,
} from "react";
import { createPortal, flushSync } from "react-dom";
import { Link, useLocation } from "react-router";
import { message, panel, type Status, save, type Task } from "./api.ts";
import { Icon, type IconName } from "./icons.tsx";
import { groupOf } from "./nav.ts";
import { STATUS, TASK } from "./words.ts";

export const cx = (...c: (string | false | undefined)[]) => c.filter(Boolean).join(" ");

type ButtonProps = ButtonHTMLAttributes<HTMLButtonElement> & {
	look?: keyof typeof buttonLook;
	/** Work is going on. The button keeps its place and size, and cannot be pressed again. */
	busy?: boolean;
};

const buttonLook = {
	main: "px-4.5 bg-accent text-on-accent hover:brightness-110",
	plain: "px-4.5 border bg-card hover:border-ink/40 hover:bg-soft",
	danger: "px-4.5 border border-bad text-bad hover:bg-soft",
	text: "px-1 text-link underline underline-offset-4 hover:no-underline",
	quiet: "px-2.5 text-quiet hover:bg-soft hover:text-ink",
};
/** For links that act as buttons. */
export const buttonClass = (look: keyof typeof buttonLook = "main") =>
	cx(
		"inline-flex min-h-10 items-center justify-center gap-2 rounded-button text-center font-semibold transition active:translate-y-px disabled:opacity-50 pointer-coarse:min-h-12",
		buttonLook[look]
	);

export function Button({
	look = "main",
	className,
	type = "button",
	busy = false,
	onClick,
	children,
	...rest
}: ButtonProps) {
	const shown = useSeen(busy);
	return (
		<button
			type={type}
			className={cx(buttonClass(look), shown && "relative cursor-progress!", className)}
			// Not `disabled`, or someone on a keyboard would lose their place.
			aria-disabled={busy || undefined}
			aria-busy={shown || undefined}
			onClick={busy ? undefined : onClick}
			{...rest}
		>
			{shown ? (
				<>
					<span className="inline-flex items-center gap-2 opacity-0">{children}</span>
					<Spinner className="absolute size-4.5" />
				</>
			) : (
				children
			)}
		</button>
	);
}

/** True while something is busy, and long enough for people to notice it when it takes no time at all. */
function useSeen(busy: boolean) {
	const [seen, setSeen] = useState(busy);
	const began = useRef(0);
	useEffect(() => {
		if (busy) {
			began.current = performance.now();
			setSeen(true);
			return;
		}
		const timer = setTimeout(
			() => setSeen(false),
			Math.max(0, began.current + 500 - performance.now())
		);
		return () => clearTimeout(timer);
	}, [busy]);
	return busy || seen;
}

const RING = [
	[0, 0],
	[4, 0],
	[8, 0],
	[8, 4],
	[8, 8],
	[4, 8],
	[0, 8],
	[0, 4],
] as const;

/** Eight pixels that light up in turn. What it waits for has to be said in words next to it. */
function Spinner({ className }: { className?: string }) {
	return (
		<svg
			viewBox="0 0 11 11"
			fill="currentColor"
			aria-hidden="true"
			className={cx("spin", className)}
		>
			{RING.map(([x, y], i) => (
				<rect
					key={`${x}${y}`}
					x={x}
					y={y}
					width="3"
					height="3"
					style={{ "--i": i } as CSSProperties}
				/>
			))}
		</svg>
	);
}

/** Runs an action once at a time and shows what went wrong. */
export function useAction() {
	const [busy, setBusy] = useState(false);
	const [error, setError] = useState("");
	const run = async (fn: () => Promise<unknown>) => {
		if (busy) return;
		setBusy(true);
		setError("");
		try {
			await fn();
		} catch (e) {
			setError(message(e));
		} finally {
			setBusy(false);
		}
	};
	return { busy, error, run, clear: () => setError("") };
}

/** What is wrong in a form, by the id or name of each field or group. */
type Faults = Record<string, string>;
const FaultsContext = createContext<Faults>({});

type Field = HTMLInputElement | HTMLTextAreaElement | HTMLSelectElement;

/** What a field lacks, in the browser's own words and language. */
function faultOf(el: Field) {
	if (!el.willValidate) return "";
	if (!el.validity.valid) return el.validationMessage;
	if (!el.required || el.type === "password" || el.value.trim()) return "";
	// The browser takes spaces for an answer. The server does not.
	const empty = el.cloneNode() as Field;
	empty.value = "";
	return empty.validationMessage;
}

/** Marks every field that still needs an answer, not only the first one as browsers do. */
export function useFaults() {
	const form = useRef<HTMLFormElement>(null);
	const [faults, setFaults] = useState<Faults>({});
	const look = () =>
		[...(form.current?.elements ?? [])].flatMap((e) => {
			const text = faultOf(e as Field);
			const key = e.id || (e as Field).name || e.closest("fieldset")?.id;
			return text && key ? [{ el: e as Field, key, text }] : [];
		});
	const byKey = (found: ReturnType<typeof look>): Faults =>
		Object.fromEntries(found.map((f) => [f.key, f.text]));

	// Looks again after every render, because an answer in one field can make another one optional.
	useEffect(() => {
		const marked = Object.keys(faults);
		if (!marked.length) return;
		const now = byKey(look());
		if (marked.some((k) => now[k] !== faults[k]))
			setFaults(Object.fromEntries(marked.flatMap((k) => (now[k] ? [[k, now[k]]] : []))));
	});

	return {
		form,
		faults,
		/** For the form's onChange. A field can change without a render of the form. */
		changed: () => setFaults((f) => (Object.keys(f).length ? { ...f } : f)),
		/** True if all is filled in. Otherwise it marks what is not, and goes to the first. */
		complete: () => {
			const found = look();
			// In the page before the focus moves, so that a screen reader says what is wrong.
			flushSync(() => setFaults(byKey(found)));
			const first = found[0]?.el;
			for (let e: Element | null = first ?? null; e; e = e.parentElement)
				if (e instanceof HTMLDetailsElement) e.open = true;
			first?.scrollIntoView({ block: "center" });
			first?.focus({ preventScroll: true });
			return !first;
		},
	};
}

export function Fault({ id, text }: { id: string; text?: string }) {
	if (!text) return null;
	return (
		<p id={`${id}-fault`} className="text-sm font-semibold text-bad">
			{text}
		</p>
	);
}

/** Below radios that share a name: says that one has to be chosen. */
export function RadioFault({ name }: { name: string }) {
	return <Fault id={name} text={useContext(FaultsContext)[name]} />;
}

export function Form({
	children,
	submit,
	onSubmit,
	extra,
	stay,
	look,
}: {
	children: ReactNode;
	submit: string;
	/** Of the button. A quieter one lets something else on the page lead. */
	look?: keyof typeof buttonLook;
	onSubmit: () => Promise<unknown>;
	extra?: ReactNode;
	/** For forms longer than a screen: the button stays in reach. Names what the form lies on. */
	stay?: "card" | "paper";
}) {
	const { busy, error, run, clear } = useAction();
	const { form, faults, changed, complete } = useFaults();
	return (
		<form
			ref={form}
			// The browser would point at one field at a time, in a bubble that goes away.
			noValidate
			className={stay ? "flex flex-col gap-5" : "grid grid-cols-1 gap-5"}
			// An error is about what was sent, so it goes once something in the form changes.
			onChange={() => {
				clear();
				changed();
			}}
			onSubmit={(e: FormEvent) => {
				e.preventDefault();
				// React events reach parent components even from a dialog. Without this, a form in a dialog
				// opened from another form would submit both, such as closing and approving a request.
				e.stopPropagation();
				if (complete()) run(onSubmit);
				else clear();
			}}
		>
			<FaultsContext value={faults}>{children}</FaultsContext>
			<Problem text={error} />
			<div
				className={cx(
					"flex flex-wrap items-center gap-3",
					stay && "stay",
					stay === "card" && "from-card",
					stay === "paper" && "from-paper"
				)}
			>
				<Button type="submit" look={look} busy={busy}>
					{submit}
				</Button>
				{extra}
			</div>
		</form>
	);
}

export function Problem({ text }: { text: string }) {
	if (!text) return null;
	return (
		<p role="alert" className="rounded-control border border-bad bg-card px-4 py-3 text-bad">
			{text}
		</p>
	);
}

type Labelled = { label: string; hint?: ReactNode };

/** What ties a field to its hint, and to what is wrong with it. */
function useField(hint: ReactNode) {
	const id = useId();
	const fault = useContext(FaultsContext)[id];
	const about = cx(fault && `${id}-fault`, !!hint && `${id}-hint`);
	return {
		fault,
		field: {
			id,
			className: "field",
			"aria-invalid": fault ? true : undefined,
			"aria-describedby": about || undefined,
		},
	};
}

function Labelled({
	label,
	hint,
	id,
	fault,
	children,
}: Labelled & { id: string; fault?: string; children: ReactNode }) {
	return (
		<div className="labelled grid content-start gap-1.5">
			<label htmlFor={id} className="font-semibold">
				{label}
			</label>
			{children}
			<Fault id={id} text={fault} />
			{hint && (
				<p id={`${id}-hint`} className="text-sm text-quiet">
					{hint}
				</p>
			)}
		</div>
	);
}

type Change = { onChange: (v: string) => void };

export function Input({
	label,
	hint,
	onChange,
	...rest
}: Labelled & {
	/** The field itself is for files, which are not in its value. */
	onChange: (v: string, field: HTMLInputElement) => void;
} & Omit<InputHTMLAttributes<HTMLInputElement>, "onChange">) {
	const { fault, field } = useField(hint);
	return (
		<Labelled label={label} hint={hint} id={field.id} fault={fault}>
			<input {...field} onChange={(e) => onChange(e.target.value, e.target)} {...rest} />
		</Labelled>
	);
}

export function TextArea({
	label,
	hint,
	onChange,
	...rest
}: Labelled & Change & Omit<TextareaHTMLAttributes<HTMLTextAreaElement>, "onChange">) {
	const { fault, field } = useField(hint);
	return (
		<Labelled label={label} hint={hint} id={field.id} fault={fault}>
			<textarea {...field} rows={3} onChange={(e) => onChange(e.target.value)} {...rest} />
		</Labelled>
	);
}

export function Select({
	label,
	hint,
	onChange,
	options,
	...rest
}: Labelled &
	Change & { options: Record<string, string> } & Omit<
		SelectHTMLAttributes<HTMLSelectElement>,
		"onChange"
	>) {
	const { fault, field } = useField(hint);
	return (
		<Labelled label={label} hint={hint} id={field.id} fault={fault}>
			<select {...field} onChange={(e) => onChange(e.target.value)} {...rest}>
				{Object.entries(options).map(([value, text]) => (
					<option key={value} value={value}>
						{text}
					</option>
				))}
			</select>
		</Labelled>
	);
}

export function Check({
	label,
	hint,
	checked,
	onChange,
	disabled,
	needed = "",
}: {
	label: ReactNode;
	hint?: ReactNode;
	checked: boolean;
	onChange: (v: boolean) => void;
	disabled?: boolean;
	/** What to say if the form cannot go out without this tick. */
	needed?: string;
}) {
	const id = useId();
	const input = useRef<HTMLInputElement>(null);
	const fault = useContext(FaultsContext)[id];
	useLayoutEffect(() => input.current?.setCustomValidity(checked ? "" : needed));
	return (
		<label className="flex min-h-11 items-start gap-3 py-2">
			<input
				ref={input}
				id={needed ? id : undefined}
				aria-invalid={fault ? true : undefined}
				aria-describedby={fault && `${id}-fault`}
				type="checkbox"
				className="mt-0.5 size-5 shrink-0"
				checked={checked}
				disabled={disabled}
				onChange={(e) => onChange(e.target.checked)}
			/>
			<span>
				<span className="font-semibold">{label}</span>
				{hint && <span className="block text-sm text-quiet">{hint}</span>}
				{fault && (
					<span id={`${id}-fault`} className="block text-sm font-semibold text-bad">
						{fault}
					</span>
				)}
			</span>
		</label>
	);
}

export function Radio({
	name,
	label,
	hint,
	checked,
	onChange,
	disabled,
}: {
	name: string;
	label: string;
	hint: string;
	checked: boolean;
	onChange: () => void;
	disabled?: boolean;
}) {
	const fault = useContext(FaultsContext)[name];
	return (
		<label
			className={cx(
				"flex min-h-11 items-start gap-3 rounded-control border p-3",
				checked && "border-link bg-tint",
				fault && "border-bad",
				disabled && "opacity-60"
			)}
		>
			<input
				type="radio"
				name={name}
				required
				aria-describedby={fault && `${name}-fault`}
				className="mt-0.5 size-5 shrink-0"
				checked={checked}
				disabled={disabled}
				onChange={onChange}
			/>
			<span>
				<span className="font-semibold">{label}</span>
				<span className="block text-sm text-quiet">{hint}</span>
			</span>
		</label>
	);
}

/** Boxes that belong together. */
export function Group({
	legend,
	needed = "",
	className,
	children,
}: {
	legend: ReactNode;
	/** What to say if nothing is ticked and something has to be. */
	needed?: string;
	className?: string;
	children: ReactNode;
}) {
	const id = useId();
	const group = useRef<HTMLFieldSetElement>(null);
	const fault = useContext(FaultsContext)[id];
	// A browser can ask for one box, not for one of several, so the first box speaks for all of them.
	useLayoutEffect(() => {
		const boxes = [...(group.current?.querySelectorAll("input") ?? [])];
		boxes[0]?.setCustomValidity(boxes.some((b) => b.checked) ? "" : needed);
	});
	return (
		<fieldset
			ref={group}
			id={id}
			aria-describedby={fault && `${id}-fault`}
			className={cx(
				"rounded-control",
				fault && "group-fault outline-2 outline-offset-8 outline-bad"
			)}
		>
			{legend}
			<div className={className}>{children}</div>
			<Fault id={id} text={fault} />
		</fieldset>
	);
}

export function Choices({
	legend,
	options,
	value,
	onChange,
	required,
}: {
	legend: string;
	options: Record<string, string>;
	value: string[];
	onChange: (v: string[]) => void;
	/** At least one. */
	required?: boolean;
}) {
	return (
		<Group
			legend={<legend className={cx("font-semibold", required && "starred")}>{legend}</legend>}
			needed={required ? "Choose at least one." : ""}
			className="mt-1 grid sm:grid-cols-2"
		>
			{Object.entries(options).map(([key, label]) => (
				<Check
					key={key}
					label={label}
					checked={value.includes(key)}
					onChange={(on) => onChange(on ? [...value, key] : value.filter((v) => v !== key))}
				/>
			))}
		</Group>
	);
}

/** Text people write, where lines that start with "- " are a list. Each line reads in its own direction. */
export function Prose({ text }: { text: string }) {
	const blocks: { list: boolean; lines: string[] }[] = [];
	for (const line of text.split("\n").filter((l) => l.trim())) {
		const list = line.startsWith("- ");
		const last = blocks.at(-1);
		if (list && last?.list) last.lines.push(line.slice(2));
		else blocks.push({ list, lines: [list ? line.slice(2) : line] });
	}
	return blocks.map((b, i) =>
		b.list ? (
			// biome-ignore lint/suspicious/noArrayIndexKey: the text is only shown, never reordered
			<ul key={i} className="my-3 grid list-disc gap-1.5 ps-5">
				{b.lines.map((l) => (
					<li key={l}>
						<bdi>{l}</bdi>
					</li>
				))}
			</ul>
		) : (
			// biome-ignore lint/suspicious/noArrayIndexKey: the text is only shown, never reordered
			<p key={i} className="my-3">
				<bdi>{b.lines[0]}</bdi>
			</p>
		)
	);
}

export function Card({
	title,
	action,
	children,
	className,
}: {
	title?: ReactNode;
	action?: ReactNode;
	children: ReactNode;
	className?: string;
}) {
	return (
		<section className={cx("rounded-box border bg-card p-4 sm:p-5", className)}>
			{(title || action) && (
				<div className="mb-3 flex flex-wrap items-center justify-between gap-3">
					<h2 className="text-lg">{title}</h2>
					{action}
				</div>
			)}
			{children}
		</section>
	);
}

/** Extra settings under one line, closed until someone needs them. */
export function Fold({
	summary,
	open,
	className,
	children,
}: {
	summary: ReactNode;
	open?: boolean;
	className?: string;
	children: ReactNode;
}) {
	return (
		<details open={open} className={cx("fold group/fold", className)}>
			<summary className="flex min-h-9 list-none items-center gap-2 rounded-control pointer-coarse:min-h-12 [&::-webkit-details-marker]:hidden">
				<Icon
					name="up"
					className="size-4 shrink-0 rotate-90 text-quiet transition-transform duration-300 ease-out-expo group-open/fold:rotate-180"
				/>
				{summary}
			</summary>
			<div>{children}</div>
		</details>
	);
}

export function Page({
	title,
	back,
	intro,
	action,
	children,
}: {
	title: ReactNode;
	/** Where a page inside another one goes back to. */
	back?: { to: string; label: string };
	intro?: ReactNode;
	action?: ReactNode;
	children: ReactNode;
}) {
	const text = typeof title === "string" ? title : undefined;
	const group = groupOf(useLocation().pathname);
	useEffect(() => {
		if (text) document.title = text;
	}, [text]);
	return (
		<div className="page-in grid grid-cols-1 gap-5">
			<header className="flex flex-wrap items-end justify-between gap-x-6 gap-y-4 md:flex-nowrap">
				<div className="min-w-0">
					{back ? (
						<Link
							to={back.to}
							state={{ back: true }}
							className="group mb-1 -ml-1 inline-flex min-h-9 items-center gap-1.5 rounded-button px-1 font-semibold text-link hover:underline underline-offset-4 pointer-coarse:min-h-12 print:hidden"
						>
							<Icon
								name="arrow"
								className="size-4.5 rotate-180 transition-transform group-hover:-translate-x-0.5"
							/>
							{back.label}
						</Link>
					) : (
						<p className="page-group label mb-1.5 print:hidden">{group}</p>
					)}
					<h1 className="text-[1.75rem] leading-tight break-words sm:text-4xl">{title}</h1>
					{intro && <p className="mt-1.5 max-w-3xl text-pretty text-quiet">{intro}</p>}
				</div>
				{action && <div className="md:shrink-0">{action}</div>}
			</header>
			{children}
		</div>
	);
}

export function Empty({ title, children }: { title: string; children?: ReactNode }) {
	return (
		<div className="rounded-box border border-dashed px-6 py-10 text-center">
			<p className="font-pixel text-2xl text-balance">{title}</p>
			{children && <div className="mx-auto mt-1 max-w-prose text-quiet">{children}</div>}
		</div>
	);
}

/** Who made this, on staff pages. The request form and reports belong to the customer. */
export function Credit({ className }: { className?: string }) {
	return (
		<p className={cx("font-mono text-xs text-quiet", className)}>
			<a href="/about" target="_blank" rel="noreferrer" className="hover:text-ink hover:underline">
				© {new Date().getFullYear()} Rivetron · VTO-02
			</a>
		</p>
	);
}

/**
 * The author attribution of Vowtro, which leads to its legal notices. Only the server can leave it out, for a plan
 * that goes without. Additional terms under section 7 of the AGPL are about it: see LICENSING.md.
 */
export function Mark({ className }: { className?: string }) {
	return (
		<p lang="en" className={cx("text-sm text-quiet", className)}>
			<a href="/about" target="_blank" rel="noreferrer" className="hover:underline">
				Protected by <span className="font-semibold text-ink">Vowtro</span>
			</a>
		</p>
	);
}

/** Shows the error, a loading line, or the loaded data. */
export function Loaded<T>({
	from,
	children,
}: {
	from: { data: T | null; error: string };
	children: (data: T) => ReactNode;
}) {
	if (from.data !== null)
		return (
			<>
				<Problem text={from.error} />
				{children(from.data)}
			</>
		);
	if (from.error) return <Problem text={from.error} />;
	return (
		<p className="loading flex items-center gap-3 py-10 text-quiet" role="status">
			<Spinner className="size-4 text-link" />
			Loading…
		</p>
	);
}

type Tone = "good" | "warn" | "bad" | "quiet" | "accent";
const tones: Record<Tone, string> = {
	good: "text-good border-good/45",
	warn: "text-warn border-warn/45",
	bad: "text-bad border-bad/45",
	quiet: "text-quiet border-line",
	accent: "text-link border-link/45",
};

export function Badge({
	tone,
	busy,
	children,
}: {
	tone: Tone;
	/** Vowtro is working on it right now. */
	busy?: boolean;
	children: ReactNode;
}) {
	return (
		<span
			className={cx(
				"inline-flex items-center gap-1.5 rounded-full border bg-card px-2.5 py-0.5 text-sm font-semibold whitespace-nowrap",
				tones[tone]
			)}
		>
			{busy ? (
				<Spinner className="size-3" />
			) : (
				<span aria-hidden="true" className="size-1.5 rounded-full bg-current" />
			)}
			{children}
		</span>
	);
}

const statusTone: Record<Status, Tone> = {
	received: "warn",
	working: "accent",
	awaiting_approval: "warn",
	deleting: "accent",
	monitoring: "accent",
	in_review: "warn",
	completed: "good",
	closed: "quiet",
};
export const StatusBadge = ({
	r: { status, waits_until },
}: {
	r: { status: Status; waits_until?: string | null };
}) => (
	<Badge
		tone={statusTone[status]}
		busy={status === "working" || (status === "deleting" && !waits_until)}
	>
		{waits_until ? "Deletion approved" : STATUS[status]}
	</Badge>
);

const taskTone: Record<Task["status"], Tone> = {
	pending: "accent",
	done: "good",
	failed: "bad",
	needs_person: "warn",
	kept: "quiet",
	cancelled: "quiet",
};
export const TaskBadge = ({ status }: { status: Task["status"] }) => (
	<Badge tone={taskTone[status]}>{TASK[status]}</Badge>
);

export function Dialog({
	title,
	onClose,
	children,
	side,
}: {
	title: string;
	onClose: () => void;
	children: ReactNode;
	/** Opens along an edge, so the page beside it stays in view. */
	side?: "left" | "right";
}) {
	const ref = useRef<HTMLDialogElement>(null);
	const id = useId();
	useEffect(() => {
		ref.current?.showModal();
	}, []);
	return createPortal(
		<dialog
			ref={ref}
			aria-labelledby={id}
			onClose={onClose}
			closedby={side ? "any" : undefined}
			className={cx(
				"flex-col overflow-hidden border bg-paper text-ink open:flex",
				side
					? "side-panel my-0 h-dvh max-h-none max-w-none"
					: "m-auto max-h-[90dvh] w-[min(42rem,calc(100vw-1.5rem))] rounded-box modal",
				side === "right" && "mr-0 ml-auto w-[min(29rem,100vw)]",
				side === "left" && "mr-auto ml-0 w-[min(20rem,calc(100vw-3rem))] [--from:-3rem]"
			)}
		>
			<div className="flex items-start justify-between gap-4 border-b px-5 py-3.5 sm:px-7">
				<h2 id={id} className="min-w-0 self-center text-xl break-words">
					{title}
				</h2>
				<Button look="plain" onClick={() => ref.current?.close()}>
					Close
				</Button>
			</div>
			{/* Only this part scrolls, so the title and Close stay in reach and the corners stay round. */}
			<div className="mt-1 mb-[calc(var(--vt-radius)/3)] flex min-h-0 flex-1 flex-col pr-(--edge) [--edge:1.25rem] sm:[--edge:1.75rem]">
				<div className="scroll-area min-h-0 flex-1 overscroll-contain py-5 pl-(--edge)">
					{children}
				</div>
			</div>
		</dialog>,
		document.body
	);
}

/** A link to a file from the API. */
export function Download({
	path,
	look,
	children,
}: {
	path: string;
	look?: keyof typeof buttonLook;
	children: ReactNode;
}) {
	const { error, run } = useAction();
	return (
		<>
			<a
				href={`/api/v1${path}`}
				download
				className={buttonClass(look)}
				onClick={(e) => {
					if (!panel.token) return;
					e.preventDefault();
					run(() => save(path));
				}}
			>
				{children}
			</a>
			<Problem text={error} />
		</>
	);
}

/** Shows a value that can only be read once, such as a new API key. */
export function Secret({
	label,
	value,
	big,
}: {
	label: string;
	value: string;
	/** For a code that someone reads out loud. */
	big?: boolean;
}) {
	const [copied, setCopied] = useState(false);
	return (
		<div className="grid gap-2 rounded-box border border-link bg-card p-4">
			<p className="font-semibold">{label}</p>
			<code
				className={cx(
					"font-mono wrap-anywhere whitespace-pre-wrap",
					big ? "text-2xl tracking-wider" : "text-sm"
				)}
			>
				{value}
			</code>
			<div>
				<Button
					look="plain"
					onClick={() => navigator.clipboard.writeText(value).then(() => setCopied(true))}
				>
					{copied ? "Copied" : "Copy"}
				</Button>
			</div>
		</div>
	);
}

export function Confirm({
	children,
	question,
	onYes,
	look = "danger",
}: {
	children: ReactNode;
	question: string;
	onYes: () => Promise<unknown>;
	look?: "danger" | "plain";
}) {
	const [open, setOpen] = useState(false);
	return (
		<>
			<Button look={look} onClick={() => setOpen(true)}>
				{children}
			</Button>
			{open && <Ask question={question} onYes={onYes} onClose={() => setOpen(false)} />}
		</>
	);
}

function Ask({
	question,
	onYes,
	onClose,
}: {
	question: string;
	onYes: () => Promise<unknown>;
	onClose: () => void;
}) {
	return (
		<Dialog title={question} onClose={onClose}>
			<Form
				submit="Yes, continue"
				onSubmit={async () => {
					await onYes();
					onClose();
				}}
			>
				{null}
			</Form>
		</Dialog>
	);
}

/** Tells the box where its chosen button is, so that the fill can slide there (.glide in index.css). */
export function useGlide<T extends HTMLElement>(chosen: unknown) {
	const ref = useRef<T>(null);
	useLayoutEffect(() => {
		const box = ref.current;
		if (!box) return;
		const place = () => {
			const on = box.querySelector<HTMLElement>('[aria-pressed="true"], [aria-current="page"]');
			if (!on) return box.removeAttribute("data-placed");
			const { offsetLeft: x, offsetTop: y, offsetWidth: w, offsetHeight: h } = on;
			box.style.cssText = `--x:${x}px;--y:${y}px;--w:${w}px;--h:${h}px`;
			box.dataset.placed = "";
		};
		place();
		const size = new ResizeObserver(place);
		for (const el of [box, ...box.children]) size.observe(el);
		return () => size.disconnect();
	}, [chosen]);
	return ref;
}

/** A few choices side by side, with the current one filled in. */
export function Segments<K extends string>({
	label,
	value,
	options,
	onChange,
	className,
}: {
	label: string;
	value: K;
	options: Record<K, ReactNode>;
	onChange: (v: K) => void;
	className?: string;
}) {
	const ref = useGlide<HTMLDivElement>(value);
	return (
		// biome-ignore lint/a11y/useSemanticElements: a fieldset would add a border and a legend
		<div
			ref={ref}
			role="group"
			aria-label={label}
			className={cx(
				"glide flex w-fit max-w-full flex-wrap gap-0.5 rounded-[1.4rem] border bg-card p-1",
				className
			)}
		>
			{(Object.entries(options) as [K, ReactNode][]).map(([k, text]) => (
				<button
					key={k}
					type="button"
					aria-pressed={k === value}
					onClick={() => onChange(k)}
					className={cx(
						"inline-flex min-h-8 items-center gap-1.5 rounded-full px-2.5 text-sm font-semibold transition-colors duration-300 sm:px-3 pointer-coarse:min-h-10",
						k === value ? "bg-ink text-paper" : "text-quiet hover:text-ink"
					)}
				>
					{text}
				</button>
			))}
		</div>
	);
}

/** Opens next to the button it belongs to, above everything else, and closes on Esc or a click outside. */
export function Pop({
	button,
	className,
	children,
	above,
}: {
	button: (props: {
		popoverTarget: string;
		ref: (el: HTMLButtonElement | null) => void;
	}) => ReactNode;
	className?: string;
	children: (close: () => void) => ReactNode;
	above?: boolean;
}) {
	const id = useId();
	const from = useRef<HTMLButtonElement | null>(null);
	const box = useRef<HTMLDivElement>(null);
	const [open, setOpen] = useState(false);
	const close = () => box.current?.hidePopover();
	useLayoutEffect(() => {
		const [b, p] = [from.current?.getBoundingClientRect(), box.current];
		if (!open || !b || !p) return;
		const [w, h] = [p.offsetWidth, p.offsetHeight];
		const up = above || b.bottom + h + 12 > window.innerHeight;
		p.style.top = `${Math.max(8, up ? b.top - h - 6 : b.bottom + 6)}px`;
		p.style.left = `${Math.max(8, Math.min(above ? b.left : b.right - w, window.innerWidth - w - 8))}px`;
		// It is placed once, so it goes away rather than drift from its button.
		const away = () => p.hidePopover();
		window.addEventListener("scroll", away, { passive: true });
		window.addEventListener("resize", away);
		return () => {
			window.removeEventListener("scroll", away);
			window.removeEventListener("resize", away);
		};
	}, [open, above]);
	return (
		<>
			{button({
				popoverTarget: id,
				ref: (el) => {
					from.current = el;
				},
			})}
			<div
				ref={box}
				id={id}
				popover="auto"
				onToggle={(e) => setOpen(e.newState === "open")}
				className={cx(
					"pop fixed inset-auto m-0 rounded-box border bg-card p-1.5 text-ink shadow-[0_16px_40px_-16px_rgb(0_0_0/0.45)]",
					className
				)}
			>
				{open && children(close)}
			</div>
		</>
	);
}

export type MenuItem = {
	label: string;
	icon?: IconName;
	danger?: boolean;
	/** Asks this first. */
	ask?: string;
	run: () => unknown;
};
export const menuItem =
	"flex min-h-9 w-full items-center gap-2.5 rounded-control px-3 text-left font-semibold transition hover:bg-soft pointer-coarse:min-h-12";

/** The less common actions of a row, out of the way until they are needed. */
export function Menu({ label, items }: { label: string; items: MenuItem[] }) {
	const [asking, setAsking] = useState<MenuItem | null>(null);
	return (
		<>
			<Pop
				className="min-w-40"
				button={(p) => (
					<button
						type="button"
						aria-label={label}
						className="relative z-1 grid size-9 place-items-center rounded-full text-quiet transition hover:bg-soft hover:text-ink pointer-coarse:size-12"
						{...p}
					>
						<Icon name="more" />
					</button>
				)}
			>
				{(close) =>
					items.map((i) => (
						<button
							key={i.label}
							type="button"
							className={cx(menuItem, i.danger && "text-bad")}
							onClick={() => {
								close();
								if (i.ask) setAsking(i);
								else i.run();
							}}
						>
							{i.icon && <Icon name={i.icon} />}
							{i.label}
						</button>
					))
				}
			</Pop>
			{asking?.ask && (
				<Ask
					question={asking.ask}
					onYes={async () => asking.run()}
					onClose={() => setAsking(null)}
				/>
			)}
		</>
	);
}

export function BrandMark({
	logo,
	name,
	className = "size-9",
}: {
	logo: string;
	name: string;
	className?: string;
}) {
	const src = logo || (name === "Vowtro" && "/icon.svg");
	if (src) return <img src={src} alt="" className={cx(className, "object-contain")} />;
	return (
		<span
			aria-hidden="true"
			className={cx(
				className,
				"grid place-items-center rounded-control bg-accent font-display text-lg font-extrabold text-on-accent"
			)}
		>
			{name.charAt(0).toUpperCase()}
		</span>
	);
}
