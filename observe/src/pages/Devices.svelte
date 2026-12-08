<script lang="ts">
import Panel from "../lib/Panel.svelte";
import { ago, bytes, count, load, ms, view } from "../lib/state.svelte.ts";

type Device = {
	uid: string;
	name: string;
	fleet: string | null;
	lastSeen: number;
	spans: number;
	failedSpans: number;
	errorLogs: number;
	sys: { heap_free?: number; rssi?: number; uptime_s?: number; loop_max_ms?: number };
};

const data = load<Device[]>(() => `/api/devices?since=${view.since}`);
// A device samples sys every 10 s by default, so a minute of silence means it is gone.
const online = (d: Device) => Date.now() - d.lastSeen < 60_000;
</script>

<Panel title="Devices" flush>
	{#snippet aside()}
		<span>Every device running the Atom firmware SDK, by when it last reported</span>
	{/snippet}
	{#if data.error}<p class="px-3.5 py-3 text-bad">{data.error}</p>{/if}
	<div class="overflow-x-auto">
		<table class="w-full">
			<thead class="text-left text-muted-foreground">
				<tr class="border-b border-border">
					<th class="px-3.5 py-2 font-normal">Device</th>
					<th class="px-3 py-2 font-normal">Fleet</th>
					<th class="px-3 py-2 font-normal">Last report</th>
					<th class="px-3 py-2 text-right font-normal">Spans</th>
					<th class="px-3 py-2 text-right font-normal">Failed</th>
					<th class="px-3 py-2 text-right font-normal">Error logs</th>
					<th class="px-3 py-2 text-right font-normal">Free heap</th>
					<th class="px-3 py-2 text-right font-normal">RSSI</th>
					<th class="px-3 py-2 text-right font-normal">Slowest loop</th>
					<th class="px-3.5 py-2 text-right font-normal">Uptime</th>
				</tr>
			</thead>
			<tbody>
				{#each data.data ?? [] as d (d.uid)}
					<tr class="border-b border-border/50 hover:bg-muted/40">
						<td class="px-3.5 py-1.5">
							<a href="/devices/{encodeURIComponent(d.uid)}" class="flex items-center gap-2 hover:text-brand">
								<span class="size-2 rounded-full {online(d) ? 'bg-ok' : 'bg-muted-foreground/40'}" aria-label={online(d) ? "reporting" : "quiet"}></span>
								{d.name}
								<span class="num text-[11px] text-muted-foreground">{d.uid}</span>
							</a>
						</td>
						<td class="px-3 text-muted-foreground">{d.fleet || "–"}</td>
						<td class="num px-3 text-muted-foreground">{d.lastSeen ? ago(d.lastSeen) : "–"}</td>
						<td class="num px-3 text-right">{count(d.spans)}</td>
						<td class="num px-3 text-right {d.failedSpans ? 'text-bad' : 'text-muted-foreground'}">{d.failedSpans || "–"}</td>
						<td class="num px-3 text-right {d.errorLogs ? 'text-bad' : 'text-muted-foreground'}">{d.errorLogs || "–"}</td>
						<td class="num px-3 text-right">{d.sys.heap_free === undefined ? "–" : bytes(d.sys.heap_free)}</td>
						<td class="num px-3 text-right">{d.sys.rssi === undefined ? "–" : `${d.sys.rssi} dBm`}</td>
						<td class="num px-3 text-right">{d.sys.loop_max_ms === undefined ? "–" : ms(d.sys.loop_max_ms)}</td>
						<td class="num px-3.5 text-right text-muted-foreground">{d.sys.uptime_s === undefined ? "–" : ms(d.sys.uptime_s * 1000)}</td>
					</tr>
				{:else}
					<tr><td colspan="10" class="px-3.5 py-6 text-center text-muted-foreground">{data.loading ? "Loading…" : "No device has reported yet."}</td></tr>
				{/each}
			</tbody>
		</table>
	</div>
</Panel>
