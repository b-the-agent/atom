import { DatabaseSync } from "node:sqlite";

const MAX_ROWS = 2000;

/**
 * Read-only SQL for the page's query box, the MCP gateway and q. `:since` and `:now` are bound when the query names
 * them, so a query can say `WHERE start > :since`. It stops reading after MAX_ROWS rows.
 */
export const runSql = (reader: DatabaseSync, query: string, since: number) => {
	const statement = reader.prepare(query);
	const params: Record<string, number> = {};
	if (/:since\b/.test(query)) params.since = Date.now() - since;
	if (/:now\b/.test(query)) params.now = Date.now();
	const rows: unknown[] = [];
	for (const row of statement.iterate(params)) {
		if (rows.length === MAX_ROWS) return { columns: statement.columns().map((c) => c.name), rows, truncated: true };
		rows.push(row);
	}
	return { columns: statement.columns().map((c) => c.name), rows, truncated: false };
};

// Run as a child process by main.ts, which kills it when a query runs too long: SQLite in node can't be interrupted.
if (process.argv[1] === import.meta.filename) {
	const chunks: Buffer[] = [];
	for await (const chunk of process.stdin) chunks.push(chunk as Buffer);
	const { path, query, since } = JSON.parse(Buffer.concat(chunks).toString("utf8")) as {
		path: string;
		query: string;
		since: number;
	};
	try {
		process.stdout.write(JSON.stringify({ result: runSql(new DatabaseSync(path, { readOnly: true }), query, since) }));
	} catch (e) {
		process.stdout.write(JSON.stringify({ error: e instanceof Error ? e.message : String(e) }));
	}
}
