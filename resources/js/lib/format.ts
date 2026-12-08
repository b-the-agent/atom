export function formatRelativeTime(iso: string | null): string {
    if (!iso) {
        return 'Never';
    }

    const timestamp = Date.parse(iso);
    if (Number.isNaN(timestamp)) {
        return 'Unknown';
    }

    const diffSeconds = Math.max(0, Math.floor((Date.now() - timestamp) / 1000));
    if (diffSeconds < 5) {
        return 'just now';
    }
    if (diffSeconds < 60) {
        return `${diffSeconds}s ago`;
    }

    const diffMinutes = Math.floor(diffSeconds / 60);
    if (diffMinutes < 60) {
        return `${diffMinutes}m ago`;
    }

    const diffHours = Math.floor(diffMinutes / 60);
    if (diffHours < 24) {
        return `${diffHours}h ago`;
    }

    const diffDays = Math.floor(diffHours / 24);
    return `${diffDays}d ago`;
}

export function formatEventTime(iso: string): string {
    const date = new Date(iso);
    if (Number.isNaN(date.getTime())) {
        return '--:--:--';
    }

    const hours = String(date.getHours()).padStart(2, '0');
    const minutes = String(date.getMinutes()).padStart(2, '0');
    const seconds = String(date.getSeconds()).padStart(2, '0');
    const millis = String(date.getMilliseconds()).padStart(3, '0');
    return `${hours}:${minutes}:${seconds}.${millis}`;
}

export function formatEventPayload(raw: string, contentType = ''): { text: string; isJson: boolean } {
    const trimmed = raw.trim();
    if (!trimmed) {
        return { text: '(empty)', isJson: false };
    }

    if (contentType === 'application/json') {
        try {
            return { text: JSON.stringify(JSON.parse(trimmed), null, 2), isJson: true };
        } catch {
            return { text: raw, isJson: false };
        }
    }

    if ((trimmed.startsWith('{') && trimmed.endsWith('}')) || (trimmed.startsWith('[') && trimmed.endsWith(']'))) {
        try {
            const parsed: unknown = JSON.parse(trimmed);
            return { text: JSON.stringify(parsed, null, 2), isJson: true };
        } catch {
            return { text: raw, isJson: false };
        }
    }

    return { text: raw, isJson: false };
}

export function formatVariableValue(value: unknown): string {
    if (typeof value === 'string') {
        return value;
    }
    if (value === null || value === undefined) {
        return String(value);
    }
    try {
        return JSON.stringify(value, null, 2);
    } catch {
        return '[unserializable value]';
    }
}

export function parseVariableInput(raw: string): unknown {
    const trimmed = raw.trim();
    if (trimmed === '') {
        return '';
    }
    if (trimmed === 'true') {
        return true;
    }
    if (trimmed === 'false') {
        return false;
    }
    if (trimmed === 'null') {
        return null;
    }
    if (/^-?\d+(\.\d+)?$/.test(trimmed)) {
        return Number(trimmed);
    }
    if ((trimmed.startsWith('{') && trimmed.endsWith('}')) || (trimmed.startsWith('[') && trimmed.endsWith(']'))) {
        try {
            return JSON.parse(trimmed) as unknown;
        } catch {
            return raw;
        }
    }
    return raw;
}

export function formatBytes(bytes: number): string {
    if (!Number.isFinite(bytes) || bytes < 0) {
        return '0 B';
    }
    if (bytes < 1024) {
        return `${bytes} B`;
    }
    const units = ['KB', 'MB', 'GB'];
    let value = bytes / 1024;
    let unitIndex = 0;
    while (value >= 1024 && unitIndex < units.length - 1) {
        value /= 1024;
        unitIndex += 1;
    }
    return `${value < 10 ? value.toFixed(2) : value.toFixed(1)} ${units[unitIndex]}`;
}

export function shortSha(sha256: string, length = 12): string {
    if (!sha256) {
        return '—';
    }
    return sha256.slice(0, length);
}

export async function copyToClipboard(text: string): Promise<boolean> {
    if (typeof navigator !== 'undefined' && navigator.clipboard?.writeText) {
        try {
            await navigator.clipboard.writeText(text);
            return true;
        } catch {
            // Fall through to legacy textarea copy.
        }
    }

    if (typeof document === 'undefined') {
        return false;
    }

    try {
        const textarea = document.createElement('textarea');
        textarea.value = text;
        textarea.style.position = 'fixed';
        textarea.style.opacity = '0';
        document.body.appendChild(textarea);
        textarea.select();
        const ok = document.execCommand('copy');
        document.body.removeChild(textarea);
        return ok;
    } catch {
        return false;
    }
}

export function formatDuration(totalSeconds: number): string {
    if (!Number.isFinite(totalSeconds) || totalSeconds < 0) {
        return '—';
    }
    const days = Math.floor(totalSeconds / 86400);
    const hours = Math.floor((totalSeconds % 86400) / 3600);
    const minutes = Math.floor((totalSeconds % 3600) / 60);
    if (days > 0) {
        return `${days}d ${hours}h`;
    }
    if (hours > 0) {
        return `${hours}h ${minutes}m`;
    }
    if (minutes > 0) {
        return `${minutes}m ${Math.floor(totalSeconds % 60)}s`;
    }
    return `${Math.floor(totalSeconds)}s`;
}

const binaryContentTypes = new Set(['application/octet-stream', 'image/png', 'image/jpeg']);

export function isBinaryContentType(contentType: string | undefined): boolean {
    return binaryContentTypes.has(contentType ?? '');
}

export function base64ByteLength(data: string): number {
    const clean = data.replace(/\s/g, '');
    const padding = clean.endsWith('==') ? 2 : clean.endsWith('=') ? 1 : 0;
    return Math.max(0, Math.floor((clean.length * 3) / 4) - padding);
}

export function isSystemEvent(name: string): boolean {
    return name.startsWith('atom/');
}
