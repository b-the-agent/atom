import type {
    CreateDeviceInput,
    CreateDeviceResponse,
    Device,
    DeviceEvent,
    FirmwareRelease,
    FunctionCallResponse,
    PublishEventInput,
    RolloutFleetOtaInput,
    RolloutFleetOtaResponse,
    TriggerDeviceOtaResponse,
    UpdateDeviceInput,
    UploadFirmwareReleaseInput,
} from '@/types/deviceos';

class ApiError extends Error {
    status: number;

    constructor(message: string, status: number) {
        super(message);
        this.name = 'ApiError';
        this.status = status;
    }
}

async function requestJson<T>(url: string, token: string, init: RequestInit = {}): Promise<T> {
    const headers = new Headers(init.headers);
    headers.set('Accept', 'application/json');
    if (token) {
        headers.set('Authorization', `Bearer ${token}`);
    }
    if (init.body !== undefined && !(init.body instanceof FormData) && !headers.has('Content-Type')) {
        headers.set('Content-Type', 'application/json');
    }

    const response = await fetch(url, {
        ...init,
        headers,
    });

    if (response.status === 204) {
        return undefined as T;
    }

    const text = await response.text();
    let parsed: Record<string, unknown> | null = null;
    if (text) {
        try {
            parsed = JSON.parse(text) as Record<string, unknown>;
        } catch {
            parsed = null;
        }
    }

    if (!response.ok) {
        const errorMessage = extractErrorMessage(parsed, text, response.status, response.statusText);
        throw new ApiError(errorMessage, response.status);
    }

    return (parsed ?? {}) as T;
}

function extractErrorMessage(
    parsed: Record<string, unknown> | null,
    rawText: string,
    status: number,
    statusText: string,
): string {
    if (parsed) {
        if (typeof parsed.error === 'string' && parsed.error.trim()) {
            return parsed.error;
        }
        if (typeof parsed.message === 'string' && parsed.message.trim()) {
            return parsed.message;
        }
        if (parsed.errors && typeof parsed.errors === 'object') {
            const firstEntry = Object.values(parsed.errors as Record<string, unknown>)[0];
            if (Array.isArray(firstEntry) && typeof firstEntry[0] === 'string') {
                return firstEntry[0];
            }
            if (typeof firstEntry === 'string') {
                return firstEntry;
            }
        }
    }

    if (rawText.trim()) {
        return rawText.trim().slice(0, 200);
    }

    return `Request failed (${status} ${statusText})`;
}

export async function createDevice(token: string, input: CreateDeviceInput): Promise<CreateDeviceResponse> {
    return requestJson<CreateDeviceResponse>('/api/v1/devices', token, {
        method: 'POST',
        body: JSON.stringify(input),
    });
}

export async function updateDevice(
    token: string,
    deviceId: number,
    input: UpdateDeviceInput,
): Promise<{ device: Device }> {
    return requestJson<{ device: Device }>(`/api/v1/devices/${deviceId}`, token, {
        method: 'PATCH',
        body: JSON.stringify(input),
    });
}

export async function deleteDevice(token: string, deviceId: number): Promise<void> {
    await requestJson<void>(`/api/v1/devices/${deviceId}`, token, {
        method: 'DELETE',
    });
}

export async function publishEvent(token: string, input: PublishEventInput): Promise<{ event: DeviceEvent }> {
    return requestJson<{ event: DeviceEvent }>('/api/v1/events', token, {
        method: 'POST',
        body: JSON.stringify(input),
    });
}

export async function setDeviceVariable(
    token: string,
    deviceId: number,
    key: string,
    value: unknown,
): Promise<{ key: string; value: unknown }> {
    return requestJson<{ key: string; value: unknown }>(
        `/api/v1/devices/${deviceId}/variables/${encodeURIComponent(key)}`,
        token,
        {
            method: 'PUT',
            body: JSON.stringify({ value }),
        },
    );
}

export async function invokeDeviceFunction(
    token: string,
    deviceId: number,
    name: string,
    arg: string,
    timeoutMs?: number,
): Promise<FunctionCallResponse> {
    const payload: { arg: string; timeout_ms?: number } = { arg };
    if (timeoutMs !== undefined && timeoutMs > 0) {
        payload.timeout_ms = timeoutMs;
    }

    return requestJson<FunctionCallResponse>(
        `/api/v1/devices/${deviceId}/functions/${encodeURIComponent(name)}`,
        token,
        {
            method: 'POST',
            body: JSON.stringify(payload),
        },
    );
}

export async function uploadFirmwareRelease(
    token: string,
    input: UploadFirmwareReleaseInput,
): Promise<{ release: FirmwareRelease }> {
    const formData = new FormData();
    formData.append('file', input.file);
    formData.append('version', input.version);
    formData.append('platform', input.platform);
    formData.append('fleet', input.fleet);
    formData.append('notes', input.notes ?? '');

    return requestJson<{ release: FirmwareRelease }>('/api/v1/releases', token, {
        method: 'POST',
        body: formData,
    });
}

export async function deleteFirmwareRelease(token: string, releaseId: number): Promise<void> {
    await requestJson<void>(`/api/v1/releases/${releaseId}`, token, {
        method: 'DELETE',
    });
}

export async function triggerDeviceOta(
    token: string,
    deviceId: number,
    releaseId: number,
): Promise<TriggerDeviceOtaResponse> {
    return requestJson<TriggerDeviceOtaResponse>(`/api/v1/devices/${deviceId}/ota`, token, {
        method: 'POST',
        body: JSON.stringify({ release_id: releaseId }),
    });
}

export async function rolloutFleetOta(
    token: string,
    fleet: string,
    input: RolloutFleetOtaInput,
): Promise<RolloutFleetOtaResponse> {
    return requestJson<RolloutFleetOtaResponse>(
        `/api/v1/fleets/${encodeURIComponent(fleet)}/ota`,
        token,
        {
            method: 'POST',
            body: JSON.stringify(input),
        },
    );
}
