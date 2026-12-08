// ANSI formatting & table rendering (zero dependencies)

export interface Style {
  enabled: boolean;
  bold(s: string): string;
  dim(s: string): string;
  red(s: string): string;
  green(s: string): string;
  yellow(s: string): string;
  blue(s: string): string;
  cyan(s: string): string;
  magenta(s: string): string;
  gray(s: string): string;
}

const ANSI_RE = /\x1b\[[0-9;]*m/g;

export function stripAnsi(s: string): string {
  return s.replace(ANSI_RE, '');
}

export function createStyle(enabled: boolean): Style {
  const wrap = (code: string) => (s: string) =>
    enabled ? `\x1b[${code}m${s}\x1b[0m` : s;
  return {
    enabled,
    bold: wrap('1'),
    dim: wrap('2'),
    red: wrap('31'),
    green: wrap('32'),
    yellow: wrap('33'),
    blue: wrap('34'),
    magenta: wrap('35'),
    cyan: wrap('36'),
    gray: wrap('90'),
  };
}

export function formatTable(
  headers: string[],
  rows: string[][],
  style: Style,
): string {
  const widths = headers.map((h) => stripAnsi(h).length);
  for (const row of rows) {
    for (let i = 0; i < headers.length; i++) {
      const cell = row[i] ?? '';
      const len = stripAnsi(cell).length;
      if (len > (widths[i] ?? 0)) {
        widths[i] = len;
      }
    }
  }

  const pad = (val: string, width: number): string => {
    const visible = stripAnsi(val).length;
    const diff = Math.max(0, width - visible);
    return val + ' '.repeat(diff);
  };

  const lines: string[] = [];
  lines.push(
    headers
      .map((h, i) => style.bold(style.cyan(pad(h, widths[i] ?? 0))))
      .join('  '),
  );
  lines.push(
    widths.map((w) => style.dim('─'.repeat(Math.max(1, w)))).join('  '),
  );

  for (const row of rows) {
    lines.push(
      headers
        .map((_, i) => pad(row[i] ?? '', widths[i] ?? 0))
        .join('  '),
    );
  }

  return lines.join('\n');
}

export function formatBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes < 0) return '0 B';
  if (bytes < 1024) return `${bytes} B`;
  const units = ['KB', 'MB', 'GB'];
  let val = bytes / 1024;
  let unit = 0;
  while (val >= 1024 && unit < units.length - 1) {
    val /= 1024;
    unit += 1;
  }
  return `${val.toFixed(val >= 100 ? 0 : 1)} ${units[unit]}`;
}

export function formatRelativeTime(iso: string | null | undefined): string {
  if (!iso) return '—';
  const ts = Date.parse(iso);
  if (Number.isNaN(ts)) return iso;
  const diffSec = Math.round((Date.now() - ts) / 1000);
  if (diffSec < 0) return 'just now';
  if (diffSec < 60) return `${diffSec}s ago`;
  const diffMin = Math.floor(diffSec / 60);
  if (diffMin < 60) return `${diffMin}m ago`;
  const diffHr = Math.floor(diffMin / 60);
  if (diffHr < 24) return `${diffHr}h ago`;
  const diffDays = Math.floor(diffHr / 24);
  return `${diffDays}d ago`;
}

export function formatOtaStatus(status: string, style: Style): string {
  switch (status) {
    case 'succeeded':
      return style.green(`✓ ${status}`);
    case 'failed':
      return style.red(`✗ ${status}`);
    case 'downloading':
    case 'flashing':
    case 'rebooting':
      return style.cyan(`↻ ${status}`);
    case 'dispatched':
      return style.yellow(`→ ${status}`);
    case 'deferred':
      return style.yellow(`… ${status}`);
    case 'staged':
      return style.yellow(`⏸ ${status}`);
    case 'already_installed':
      return style.green(`✓ ${status}`);
    default:
      return style.dim(`· ${status}`);
  }
}

export function renderProgressBar(
  progress: number,
  status: string,
  style: Style,
  width = 28,
): string {
  const clamped = Math.max(0, Math.min(100, Math.round(progress)));
  const filled = Math.round((clamped / 100) * width);
  const empty = width - filled;
  const bar =
    style.green('█'.repeat(filled)) + style.dim('░'.repeat(empty));
  const pct = `${String(clamped).padStart(3)}%`;
  return `[${bar}] ${style.bold(pct)} ${formatOtaStatus(status, style)}`;
}
