const on = new Set(['on', 'true', '1', 'yes', 'open', 'active', 'high']);
const off = new Set(['off', 'false', '0', 'no', 'closed', 'inactive', 'low']);

/** Reads a variable or event value as on or off, or undefined when it is neither. */
export function onOff(value: unknown): boolean | undefined {
    if (typeof value === 'boolean') {
        return value;
    }
    if (typeof value === 'number') {
        return value === 1 ? true : value === 0 ? false : undefined;
    }
    if (typeof value === 'string') {
        const word = value.trim().toLowerCase();
        return on.has(word) ? true : off.has(word) ? false : undefined;
    }
    return undefined;
}

/** A value as short text for a widget. */
export function shown(value: unknown, decimals?: number): string {
    if (value === undefined || value === null || value === '') {
        return '—';
    }
    if (typeof value === 'number') {
        return value.toFixed(decimals ?? (Number.isInteger(value) ? 0 : 1));
    }
    if (typeof value === 'boolean') {
        return value ? 'On' : 'Off';
    }
    return typeof value === 'string' ? value : JSON.stringify(value);
}

/** "just now", "5 min ago", "3 h ago" or "2 d ago". */
export function ago(iso: string, now: number): string {
    const seconds = Math.max(0, (now - Date.parse(iso)) / 1000);
    if (seconds < 45) {
        return 'just now';
    }
    if (seconds < 3600) {
        return `${Math.round(seconds / 60)} min ago`;
    }
    if (seconds < 86400) {
        return `${Math.round(seconds / 3600)} h ago`;
    }
    return `${Math.round(seconds / 86400)} d ago`;
}
