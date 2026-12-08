<script lang="ts">
import Chart from "../lib/Chart.svelte";
import Panel from "../lib/Panel.svelte";
import Stat from "../lib/Stat.svelte";
import Status from "../lib/Status.svelte";
import { ago, bytes, count, load, ms, view, when } from "../lib/state.svelte.ts";

interface Props {
	uid: string;
}

type Channel = { name: string; unit: string; latest: { value: number; time: number } | null; points: { t: number; v: number }[] };
type Span = {
	trace_id: string;
	span_id: string;
	parent_id: string | null;
	name: string;
	start: number;
	duration: number;
	status: string;
	status_message: string;
};
type Log = { id: number; time: number; severity: string; body: string; trace_id: string | null };
type Device = {
	uid: string;
	name: string;
	fleet: string | null;
	id: number | null;
	from: number;
	step: number;
	channels: Channel[];
	spans: Span[];
	logs: Log[];
};

let { uid }: Props = $props();
const data = load<Device>(() => `/api/devices/${encodeURIComponent(uid)}?since=${view.since}`);
const d = $derived(data.data);
const sys = (name: string) => d?.channels.find((c) => c.name === `sys.${name}`)?.latest?.value;
const lastReport = $derived(Math.max(0, ...(d?.channels.map((c) => c.latest?.time ?? 0) ?? [])));
const COLORS = ["oklch(0.72 0.16 250)", "oklch(0.76 0.15 155)", "oklch(0.82 0.15 80)", "oklch(0.7 0.15 300)"];
const formats: Record<string, (v: number) => string> = {
	"sys.heap_free": bytes,
	"sys.heap_min": bytes,
	"sys.uptime_s": (v) => ms(v * 1000),
	"sys.loop_max_ms": ms,
	"sys.rssi": (v) => `${Math.round(v)} dBm`,
};
const formatOf = (name: string) => formats[name] ?? plain;
const plain = (v: number) => (Math.abs(v) >= 100 ? v.toFixed(0) : v.toPrecision(3));
// The sketch's own channels first, then the SDK's sys channel. scope()'s io pins get their own panel.
const channels = $derived(
	(d?.channels ?? [])
		.filter((c) => !c.name.startsWith("io."))
		.sort((a, b) => Number(a.name.startsWith("sys.")) - Number(b.name.startsWith("sys.")) || a.name.localeCompare(b.name)),
);
type Pin = { pin: number; level?: Channel; hz?: Channel };
const pins = $derived.by(() => {
	const byPin = new Map<number, Pin>();
	for (const c of d?.channels ?? []) {
		const m = /^io\.gpio(\d+)(_hz)?$/.exec(c.name);
		if (!m) continue;
		const pin = byPin.get(Number(m[1])) ?? { pin: Number(m[1]) };
		if (m[2]) pin.hz = c;
		else pin.level = c;
		byPin.set(pin.pin, pin);
	}
	return [...byPin.values()].sort((a, b) => a.pin - b.pin);
});
const hz = (v: number) =>
	v >= 1e6 ? `${(v / 1e6).toFixed(1)} MHz` : v >= 1e3 ? `${(v / 1e3).toFixed(1)} kHz` : `${v >= 10 ? v.toFixed(0) : v.toFixed(1)} Hz`;
// Each bucket's share of time high, from 0 to 1; a bucket with no row stays empty.
const strip = (c: Channel | undefined) => {
	const out: (number | undefined)[] = Array.from({ length: 60 });
	for (const p of c?.points ?? []) out[Math.min(59, Math.round((p.t - (d?.from ?? 0)) / (d?.step ?? 1)))] = p.v;
	return out;
};
</script>

{#if data.error}
	<p class="text-bad">{data.error}</p>
{/if}
{#if d}
	<div class="grid gap-4">
		<div class="flex items-baseline gap-3">
			<a href="/devices" class="text-muted-foreground hover:text-foreground">Devices</a>
			<span class="text-muted-foreground">/</span>
			<h1 class="text-base font-medium">{d.name}</h1>
			<span class="num text-[11px] text-muted-foreground">{d.uid}{d.fleet ? ` · fleet ${d.fleet}` : ""}{d.id ? ` · id ${d.id}` : ""}</span>
		</div>

		<div class="grid grid-cols-2 gap-3 md:grid-cols-3 xl:grid-cols-6">
			<Stat label="Last report" value={lastReport ? ago(lastReport) : "–"} />
			<Stat label="Uptime" value={sys("uptime_s") === undefined ? "–" : ms((sys("uptime_s") ?? 0) * 1000)} />
			<Stat label="Free heap" value={sys("heap_free") === undefined ? "–" : bytes(sys("heap_free") ?? 0)} hint={sys("heap_min") === undefined ? undefined : `lowest ${bytes(sys("heap_min") ?? 0)}`} />
			<Stat label="Wi-Fi RSSI" value={sys("rssi") === undefined ? "–" : `${sys("rssi")} dBm`} />
			<Stat label="Slowest loop" value={sys("loop_max_ms") === undefined ? "–" : ms(sys("loop_max_ms"))} hint="longest loop() pass per sample" />
			<Stat
				label="Failed spans"
				value={count(d.spans.filter((s) => s.status === "error").length)}
				tone={d.spans.some((s) => s.status === "error") ? "bad" : "ok"}
				hint="{count(d.spans.length)} spans in range"
			/>
		</div>

		{#if channels.length}
			<div class="grid gap-4 md:grid-cols-2 xl:grid-cols-3">
				{#each channels as c, i (c.name)}
					<Panel title={c.name}>
						{#snippet aside()}
							<span class="num">{c.latest ? formatOf(c.name)(c.latest.value) : "–"}</span>
						{/snippet}
						<Chart
							label={c.name}
							points={c.points}
							from={d.from}
							step={d.step}
							height={110}
							format={formatOf(c.name)}
							series={[{ key: "v", label: c.name, color: COLORS[i % COLORS.length], type: "line" }]}
						/>
					</Panel>
				{/each}
			</div>
		{/if}

		{#if pins.length}
			<Panel title="Scope" flush>
				{#snippet aside()}<span>every GPIO the sketch uses, from scope() · bar height is the time spent high</span>{/snippet}
				<div class="divide-y divide-border/50">
					{#each pins as p (p.pin)}
						{@const level = p.level?.latest?.value}
						<div class="flex items-center gap-4 px-3.5 py-1.5">
							<span class="num w-16 shrink-0">GPIO {p.pin}</span>
							<svg viewBox="0 0 60 10" preserveAspectRatio="none" class="h-5 min-w-0 flex-1" role="img" aria-label="GPIO {p.pin} level over time">
								{#each strip(p.level) as v, i (i)}
									{#if v !== undefined}
										<rect x={i} width="0.9" y={10 - Math.max(0.6, v * 10)} height={Math.max(0.6, v * 10)} class={v > 0 ? "fill-brand/70" : "fill-muted-foreground/30"} />
									{/if}
								{/each}
							</svg>
							<span class="num w-10 text-right {level ? 'text-brand' : 'text-muted-foreground'}">{level === undefined ? "–" : level >= 0.5 ? "high" : "low"}</span>
							<span class="num w-20 text-right text-muted-foreground">{p.hz?.latest ? hz(p.hz.latest.value) : "–"}</span>
						</div>
					{/each}
				</div>
			</Panel>
		{/if}

		<div class="grid items-start gap-4 xl:grid-cols-2">
			<Panel title="Spans" flush>
				{#snippet aside()}<span>newest first · a span inside a server trace opens that trace</span>{/snippet}
				<div class="divide-y divide-border/50">
					{#each d.spans as s (s.span_id)}
						<a href="/traces/{s.trace_id}" class="flex items-center gap-3 px-3.5 py-1.5 hover:bg-muted/40">
							<span class="num w-32 shrink-0 text-muted-foreground">{when(s.start)}</span>
							<span class="w-14 shrink-0"><Status status={s.status} /></span>
							<span class="num min-w-0 flex-1 truncate">{s.name}{s.status_message ? ` · ${s.status_message}` : ""}</span>
							{#if s.parent_id}<span class="text-[11px] text-muted-foreground">child</span>{/if}
							<span class="num w-16 text-right">{ms(s.duration)}</span>
						</a>
					{:else}
						<p class="px-3.5 py-6 text-center text-muted-foreground">No spans in this range.</p>
					{/each}
				</div>
			</Panel>
			<Panel title="Logs" flush>
				{#snippet aside()}<span>newest first</span>{/snippet}
				<div class="divide-y divide-border/50">
					{#each d.logs as l (l.id)}
						<div class="flex items-start gap-3 px-3.5 py-1.5">
							<span class="num w-32 shrink-0 text-muted-foreground">{when(l.time)}</span>
							<span class="w-14 shrink-0"><Status status={l.severity} /></span>
							<span class="num min-w-0 flex-1 break-words">{l.body}</span>
							{#if l.trace_id}<a href="/traces/{l.trace_id}" class="text-[11px] text-brand hover:underline">trace</a>{/if}
						</div>
					{:else}
						<p class="px-3.5 py-6 text-center text-muted-foreground">No logs in this range.</p>
					{/each}
				</div>
			</Panel>
		</div>
	</div>
{:else if data.loading}
	<p class="text-muted-foreground">Loading…</p>
{/if}
