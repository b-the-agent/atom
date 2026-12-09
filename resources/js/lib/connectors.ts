import { ApiError } from '@/lib/api';
import { currentTeamId, xsrfToken } from '@/lib/session';
import type {
    Connector,
    ConnectorAuthType,
    ConnectorGrant,
    ConnectorOperation,
    ConnectorRequest,
    CreateConnectorGrantInput,
    CreateConnectorInput,
    CreateConnectorOperationInput,
} from '@/types/atom';

export const authLabel: Record<ConnectorAuthType, string> = {
    bearer: 'Bearer token',
    header: 'Header',
    query: 'Query parameter',
    basic: 'Basic auth',
    none: 'None',
};

/** Thrown for a refused connector request; `fields` holds a 422's errors by field name. */
export class ConnectorApiError extends ApiError {
    fields: Record<string, string>;

    constructor(message: string, status: number, fields: Record<string, string>) {
        super(message, status);
        this.fields = fields;
    }
}

// Sends the same headers as lib/api's requestJson, but keeps every field error of a 422 so forms can show them.
async function request<T>(url: string, init: RequestInit = {}): Promise<T> {
    const headers = new Headers(init.headers);
    headers.set('Accept', 'application/json');
    headers.set('X-Requested-With', 'XMLHttpRequest');
    headers.set('X-XSRF-TOKEN', xsrfToken());
    const teamId = currentTeamId();
    if (teamId !== null) {
        headers.set('X-Team-ID', String(teamId));
    }
    if (init.body !== undefined) {
        headers.set('Content-Type', 'application/json');
    }

    const response = await fetch(url, { ...init, headers });
    if (response.status === 204) {
        return undefined as T;
    }

    const text = await response.text();
    let parsed: Record<string, unknown> | null = null;
    try {
        parsed = text ? (JSON.parse(text) as Record<string, unknown>) : null;
    } catch {
        parsed = null;
    }

    if (!response.ok) {
        const fields: Record<string, string> = {};
        if (parsed?.errors && typeof parsed.errors === 'object') {
            for (const [field, messages] of Object.entries(parsed.errors as Record<string, unknown>)) {
                const first = Array.isArray(messages) ? messages[0] : messages;
                if (typeof first === 'string') {
                    fields[field] = first;
                }
            }
        }
        let message = Object.values(fields)[0] ?? `Request failed (${response.status})`;
        if (response.status === 403) {
            message = 'Only team owners and admins can do this.';
        } else if (typeof parsed?.error === 'string' && parsed.error.trim()) {
            message = parsed.error;
        } else if (Object.keys(fields).length === 0 && typeof parsed?.message === 'string' && parsed.message.trim()) {
            message = parsed.message;
        }
        throw new ConnectorApiError(message, response.status, fields);
    }

    return (parsed ?? {}) as T;
}

export async function createConnector(input: CreateConnectorInput): Promise<Connector> {
    const res = await request<{ connector: Connector }>('/api/v1/connectors', {
        method: 'POST',
        body: JSON.stringify(input),
    });
    return res.connector;
}

export async function rotateConnectorSecret(name: string, secret: string): Promise<Connector> {
    const res = await request<{ connector: Connector }>(`/api/v1/connectors/${encodeURIComponent(name)}`, {
        method: 'PATCH',
        body: JSON.stringify({ secret }),
    });
    return res.connector;
}

export async function deleteConnector(name: string): Promise<void> {
    await request<void>(`/api/v1/connectors/${encodeURIComponent(name)}`, { method: 'DELETE' });
}

export async function createConnectorOperation(input: CreateConnectorOperationInput): Promise<ConnectorOperation> {
    const res = await request<{ operation: ConnectorOperation }>('/api/v1/operations', {
        method: 'POST',
        body: JSON.stringify(input),
    });
    return res.operation;
}

export async function deleteConnectorOperation(name: string): Promise<void> {
    await request<void>(`/api/v1/operations/${encodeURIComponent(name)}`, { method: 'DELETE' });
}

export async function createConnectorGrant(input: CreateConnectorGrantInput): Promise<ConnectorGrant> {
    const res = await request<{ grant: ConnectorGrant }>('/api/v1/connector-grants', {
        method: 'POST',
        body: JSON.stringify(input),
    });
    return res.grant;
}

export async function deleteConnectorGrant(id: number): Promise<void> {
    await request<void>(`/api/v1/connector-grants/${id}`, { method: 'DELETE' });
}

export async function listConnectorRequests(connector: string): Promise<ConnectorRequest[]> {
    const res = await request<{ requests: ConnectorRequest[] }>(
        `/api/v1/connector-requests?connector=${encodeURIComponent(connector)}&limit=100`,
    );
    return res.requests;
}

/** The message for a failed call: the API's own, or the fallback for anything else. */
export function failureMessage(err: unknown, fallback: string): string {
    return err instanceof Error && err.message ? err.message : fallback;
}
