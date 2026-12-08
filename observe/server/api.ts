import { db, reader } from "./store.ts";

/** The queries behind the page. Times are milliseconds since the epoch; durations are milliseconds. */

type Row = Record<string, unknown>;

const BUCKETS = 60;

/** A window ending now, split into BUCKETS equal steps. */
export const windowOf = (since: number) => {
	const to = Date.now();
	const from = to - since;
	return { from, to, step: since / BUCKETS };
};

const quantile = (sorted: number[], q: number) =>
	sorted.length === 0 ? 0 : sorted[Math.min(sorted.length - 1, Math.floor(q * sorted.length))];

const stats = (durations: number[]) => {
	const sorted = [...durations].sort((a, b) => a - b);
	return {
		p50: quantile(sorted, 0.5),
		p95: quantile(sorted, 0.95),
		p99: quantile(sorted, 0.99),
		max: sorted.at(-1) ?? 0,
		total: sorted.reduce((a, b) => a + b, 0),
	};
};

export const overview = (since: number) => {
	const { from, step } = windowOf(since);
	const buckets = Array.from({ length: BUCKETS }, (_, i) => ({ t: from + i * step, spans: 0, errors: 0 }));
	for (const r of db
		.prepare(
			`SELECT CAST((start - ?) / ? AS INTEGER) AS b, count(*) AS n, sum(status = 'error') AS e
			FROM spans WHERE start >= ? GROUP BY b`,
		)
		.all(from, step, from) as { b: number; n: number; e: number }[]) {
		const bucket = buckets[Math.min(r.b, BUCKETS - 1)];
		bucket.spans += r.n;
		bucket.errors += r.e;
	}
	for (const r of db
		.prepare(
			"SELECT CAST((time - ?) / ? AS INTEGER) AS b, count(*) AS e FROM logs WHERE time >= ? AND severity_number >= 17 GROUP BY b",
		)
		.all(from, step, from) as { b: number; e: number }[])
		buckets[Math.min(r.b, BUCKETS - 1)].errors += r.e;

	const byName = new Map<string, { durations: number[]; errors: number }>();
	for (const s of db.prepare("SELECT name, duration, status FROM spans WHERE start >= ?").all(from) as {
		name: string;
		duration: number;
		status: string;
	}[]) {
		const op = byName.get(s.name) ?? { durations: [], errors: 0 };
		op.durations.push(s.duration);
		if (s.status === "error") op.errors++;
		byName.set(s.name, op);
	}
	const operations = [...byName]
		.map(([name, op]) => ({ name, count: op.durations.length, errors: op.errors, ...stats(op.durations) }))
		.sort((a, b) => b.total - a.total);
	const totals = db
		.prepare(
			`SELECT (SELECT count(*) FROM spans WHERE start >= :from) AS spans,
			(SELECT count(*) FROM spans WHERE start >= :from AND status = 'error') AS errorSpans,
			(SELECT count(*) FROM spans WHERE start >= :from AND parent_id IS NULL) AS traces,
			(SELECT count(*) FROM logs WHERE time >= :from) AS logs,
			(SELECT count(*) FROM logs WHERE time >= :from AND severity_number >= 17) AS errorLogs,
			(SELECT count(*) FROM errors WHERE status = 'open') AS openErrors`,
		)
		.get({ from }) as Row;
	const roots = (
		db.prepare("SELECT duration FROM spans WHERE start >= ? AND parent_id IS NULL").all(from) as {
			duration: number;
		}[]
	).map((r) => r.duration);
	return {
		from,
		step,
		buckets,
		totals: { ...totals, rootP50: stats(roots).p50, rootP95: stats(roots).p95 },
		operations: operations.slice(0, 100),
	};
};

const like = (q: string) => `%${q.replace(/[%_\\]/g, (c) => `\\${c}`)}%`;

export const traces = (since: number, q: string, errorsOnly: boolean, minMs: number) => {
	const { from } = windowOf(since);
	const where = ["s.parent_id IS NULL", "s.start >= :from"];
	if (minMs > 0) where.push("s.duration >= :minMs");
	if (errorsOnly)
		where.push("s.trace_id IN (SELECT trace_id FROM spans WHERE status = 'error' AND start >= :from - 3600000)");
	if (q)
		where.push(
			`(s.trace_id = :q OR s.trace_id IN (SELECT trace_id FROM spans WHERE start >= :from - 3600000 AND
			(name LIKE :like ESCAPE '\\' OR attributes LIKE :like ESCAPE '\\')))`,
		);
	const params: Record<string, string | number> = { from };
	if (minMs > 0) params.minMs = minMs;
	if (q) Object.assign(params, { q, like: like(q) });
	const roots = db
		.prepare(
			`SELECT s.trace_id AS traceId, s.span_id AS spanId, s.name, s.service, s.start, s.duration, s.status
			FROM spans s WHERE ${where.join(" AND ")} ORDER BY s.start DESC LIMIT 200`,
		)
		.all(params) as Row[];
	const counts = db.prepare("SELECT count(*) AS spans, sum(status = 'error') AS errors FROM spans WHERE trace_id = ?");
	return roots.map((r) => ({ ...r, ...(counts.get(r.traceId as string) as Row) }));
};

export type StoredSpan = {
	trace_id: string;
	span_id: string;
	parent_id: string | null;
	name: string;
	service: string;
	kind: number;
	start: number;
	duration: number;
	status: string;
	status_message: string;
	attributes: Record<string, unknown>;
	events: { name: string; time: number; attributes: Record<string, unknown> }[];
	scope: string;
	version: string;
};
export type StoredLog = {
	id: number;
	time: number;
	severity_number: number;
	severity: string;
	body: string;
	trace_id: string | null;
	span_id: string | null;
	service: string;
	scope: string;
	attributes: Record<string, unknown>;
};

const parsed = <T>(row: Row, ...keys: string[]) =>
	({ ...row, ...Object.fromEntries(keys.map((k) => [k, JSON.parse(row[k] as string)])) }) as T;

export const trace = (id: string) => ({
	spans: (db.prepare("SELECT * FROM spans WHERE trace_id = ? ORDER BY start").all(id) as Row[]).map((s) =>
		parsed<StoredSpan>(s, "attributes", "events"),
	),
	logs: (db.prepare("SELECT * FROM logs WHERE trace_id = ? ORDER BY time").all(id) as Row[]).map((l) =>
		parsed<StoredLog>(l, "attributes"),
	),
});

export const logs = (since: number, minSeverity: number, q: string, before: number) => {
	const { from } = windowOf(since);
	const where = ["time >= :from", "time < :before", "severity_number >= :minSeverity"];
	const params: Record<string, string | number> = { from, before: before || Date.now() + 60_000, minSeverity };
	if (q) {
		where.push("(body LIKE :like ESCAPE '\\' OR attributes LIKE :like ESCAPE '\\' OR trace_id = :q)");
		Object.assign(params, { q, like: like(q) });
	}
	return (
		db.prepare(`SELECT * FROM logs WHERE ${where.join(" AND ")} ORDER BY time DESC LIMIT 300`).all(params) as Row[]
	).map((l) => parsed<StoredLog>(l, "attributes"));
};

/** Roughly log-spaced duration buckets from 0.1 ms to over 10 minutes, for the latency histogram. */
const EDGES = [0.1, 0.3, 1, 3, 10, 30, 100, 300, 1000, 3000, 10_000, 30_000, 60_000, 300_000, 600_000];

export const operation = (name: string, since: number) => {
	const { from, step } = windowOf(since);
	const spans = db
		.prepare(
			"SELECT trace_id, span_id, start, duration, status, status_message FROM spans WHERE name = ? AND start >= ?",
		)
		.all(name, from) as {
		trace_id: string;
		span_id: string;
		start: number;
		duration: number;
		status: string;
		status_message: string;
	}[];
	const buckets = Array.from({ length: BUCKETS }, (_, i) => ({ t: from + i * step, d: [] as number[], errors: 0 }));
	const histogram = EDGES.map((edge, i) => ({ from: i === 0 ? 0 : EDGES[i - 1], to: edge, count: 0 }));
	histogram.push({ from: EDGES.at(-1) as number, to: Number.POSITIVE_INFINITY, count: 0 });
	for (const s of spans) {
		const b = buckets[Math.min(BUCKETS - 1, Math.floor((s.start - from) / step))];
		b.d.push(s.duration);
		if (s.status === "error") b.errors++;
		const h = histogram.find((x) => s.duration < x.to) ?? histogram[histogram.length - 1];
		h.count++;
	}
	const slowest = [...spans].sort((a, b) => b.duration - a.duration).slice(0, 25);
	const failed = spans
		.filter((s) => s.status === "error")
		.sort((a, b) => b.start - a.start)
		.slice(0, 25);
	return {
		name,
		from,
		step,
		count: spans.length,
		errors: spans.filter((s) => s.status === "error").length,
		...stats(spans.map((s) => s.duration)),
		buckets: buckets.map((b) => ({ t: b.t, count: b.d.length, errors: b.errors, ...stats(b.d) })),
		histogram: histogram.map((h) => ({ ...h, to: Number.isFinite(h.to) ? h.to : null })),
		slowest,
		failed,
	};
};

export const metricNames = () =>
	db.prepare("SELECT name, unit, kind, count(*) AS series FROM series GROUP BY name, unit, kind ORDER BY name").all();

export const metric = (name: string, since: number) => {
	const { from, step } = windowOf(since);
	const series = db
		.prepare("SELECT id, unit, kind, attributes FROM series WHERE name = ? ORDER BY attributes LIMIT 40")
		.all(name) as { id: number; unit: string; kind: string; attributes: string }[];
	const points = db.prepare(
		`SELECT CAST((time - ?) / ? AS INTEGER) AS b, avg(value) AS v FROM points
		WHERE series_id = ? AND time >= ? GROUP BY b ORDER BY b`,
	);
	return {
		name,
		from,
		step,
		series: series.map((s) => ({
			unit: s.unit,
			kind: s.kind,
			attributes: JSON.parse(s.attributes),
			points: (points.all(from, step, s.id, from) as { b: number; v: number }[]).map((p) => ({
				t: from + p.b * step,
				v: p.v,
			})),
		})),
	};
};

/**
 * Read-only SQL for the page's query box and for q. `:since` and `:now` are bound when the query names them, so a
 * query can say `WHERE start > :since`.
 */
export const sql = (query: string, since: number) => {
	const statement = reader.prepare(query);
	const params: Record<string, number> = {};
	if (/:since\b/.test(query)) params.since = Date.now() - since;
	if (/:now\b/.test(query)) params.now = Date.now();
	const rows = statement.all(params) as Row[];
	return {
		columns: statement.columns().map((c) => c.name),
		rows: rows.slice(0, 2000),
		truncated: rows.length > 2000,
	};
};

/** Devices report as the atom-device service, and every span, log and point carries device.uid, device.name and device.fleet. */
const DEVICE = "atom-device";
const uidOf = (column = "attributes") => `${column}->>'$."device.uid"'`;
const SYS = ["sys.heap_free", "sys.rssi", "sys.uptime_s", "sys.loop_max_ms"];

export const devices = (since: number) => {
	const { from } = windowOf(since);
	const known = db
		.prepare(
			`SELECT ${uidOf()} AS uid, max(attributes->>'$."device.name"') AS name, max(attributes->>'$."device.fleet"') AS fleet
			FROM series WHERE service = ? GROUP BY uid`,
		)
		.all(DEVICE) as { uid: string; name: string; fleet: string | null }[];
	const byUid = new Map(
		known.map((d) => [
			d.uid,
			{ ...d, lastSeen: 0, spans: 0, failedSpans: 0, errorLogs: 0, sys: {} as Record<string, number> },
		]),
	);
	const device = (uid: string, name: string, fleet: string | null) => {
		let d = byUid.get(uid);
		if (!d) {
			d = { uid, name, fleet, lastSeen: 0, spans: 0, failedSpans: 0, errorLogs: 0, sys: {} };
			byUid.set(uid, d);
		}
		return d;
	};
	for (const r of db
		.prepare(
			`SELECT ${uidOf("s.attributes")} AS uid, s.name, p.value, max(p.time) AS time
			FROM points p JOIN series s ON s.id = p.series_id WHERE s.service = ? AND p.time >= ? GROUP BY s.id`,
		)
		.all(DEVICE, from) as { uid: string; name: string; value: number; time: number }[]) {
		const d = byUid.get(r.uid);
		if (!d) continue;
		d.lastSeen = Math.max(d.lastSeen, r.time);
		if (SYS.includes(r.name)) d.sys[r.name.slice(4)] = r.value;
	}
	for (const r of db
		.prepare(
			`SELECT ${uidOf()} AS uid, max(attributes->>'$."device.name"') AS name, max(attributes->>'$."device.fleet"') AS fleet,
			count(*) AS n, sum(status = 'error') AS e, max(start + duration) AS last
			FROM spans WHERE service = ? AND start >= ? GROUP BY uid`,
		)
		.all(DEVICE, from) as { uid: string; name: string; fleet: string | null; n: number; e: number; last: number }[]) {
		const d = device(r.uid, r.name, r.fleet);
		d.spans = r.n;
		d.failedSpans = r.e;
		d.lastSeen = Math.max(d.lastSeen, r.last);
	}
	for (const r of db
		.prepare(
			`SELECT ${uidOf()} AS uid, max(attributes->>'$."device.name"') AS name, max(attributes->>'$."device.fleet"') AS fleet,
			sum(severity_number >= 17) AS e, max(time) AS last
			FROM logs WHERE service = ? AND time >= ? GROUP BY uid`,
		)
		.all(DEVICE, from) as { uid: string; name: string; fleet: string | null; e: number; last: number }[]) {
		const d = device(r.uid, r.name, r.fleet);
		d.errorLogs = r.e;
		d.lastSeen = Math.max(d.lastSeen, r.last);
	}
	return [...byUid.values()].filter((d) => d.uid).sort((a, b) => b.lastSeen - a.lastSeen);
};

export const device = (uid: string, since: number) => {
	const { from, step } = windowOf(since);
	const series = db
		.prepare(`SELECT id, name, unit FROM series WHERE service = ? AND ${uidOf()} = ? ORDER BY name`)
		.all(DEVICE, uid) as { id: number; name: string; unit: string }[];
	const points = db.prepare(
		`SELECT CAST((time - ?) / ? AS INTEGER) AS b, avg(value) AS v FROM points
		WHERE series_id = ? AND time >= ? GROUP BY b ORDER BY b`,
	);
	const latest = db.prepare("SELECT value, time FROM points WHERE series_id = ? ORDER BY time DESC LIMIT 1");
	const spans = db
		.prepare(
			`SELECT trace_id, span_id, parent_id, name, start, duration, status, status_message FROM spans
			WHERE service = ? AND ${uidOf()} = ? AND start >= ? ORDER BY start DESC LIMIT 200`,
		)
		.all(DEVICE, uid, from) as Row[];
	const recentLogs = (
		db
			.prepare(
				`SELECT * FROM logs WHERE service = ? AND ${uidOf()} = ? AND time >= ? ORDER BY time DESC LIMIT 200`,
			)
			.all(DEVICE, uid, from) as Row[]
	).map((l) => parsed<StoredLog>(l, "attributes"));
	const attrs = (db
		.prepare(
			`SELECT attributes FROM (SELECT attributes, start AS t FROM spans WHERE service = :s AND ${uidOf()} = :uid AND start >= :from
			UNION ALL SELECT attributes, time FROM logs WHERE service = :s AND ${uidOf()} = :uid AND time >= :from
			UNION ALL SELECT attributes, 0 FROM series WHERE service = :s AND ${uidOf()} = :uid) ORDER BY t DESC LIMIT 1`,
		)
		.get({ s: DEVICE, uid, from }) ?? { attributes: "{}" }) as { attributes: string };
	const a = JSON.parse(attrs.attributes) as Record<string, unknown>;
	return {
		uid,
		name: a["device.name"] ?? uid,
		fleet: a["device.fleet"] ?? null,
		id: a["device.id"] ?? null,
		from,
		step,
		channels: series.map((s) => ({
			name: s.name,
			unit: s.unit,
			latest: latest.get(s.id) ?? null,
			points: (points.all(from, step, s.id, from) as { b: number; v: number }[]).map((p) => ({
				t: from + p.b * step,
				v: p.v,
			})),
		})),
		spans,
		logs: recentLogs,
	};
};
