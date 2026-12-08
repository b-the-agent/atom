import type {
    ConnectionState,
    DeviceEvent,
    DeviceInfoFrame,
    DeviceUpdateFrame,
    OtaStatusFrame,
    PresenceFrame,
    ServerFrame,
} from '@/types/atom';
import { currentTeamId } from '@/lib/session';

export type TelemetrySocketOptions = {
    prefix?: string;
    fleet?: string;
    onStateChange?: (state: ConnectionState) => void;
    onEvent?: (event: DeviceEvent) => void;
    onPresence?: (frame: PresenceFrame) => void;
    onOtaStatus?: (frame: OtaStatusFrame) => void;
    onInfo?: (frame: DeviceInfoFrame) => void;
    onDeviceUpdate?: (frame: DeviceUpdateFrame) => void;
    onError?: (message: string) => void;
};

export class TelemetrySocket {
    private prefix: string;
    private fleet: string;
    private ws: WebSocket | null = null;
    private closed = false;
    private reconnectAttempts = 0;
    private reconnectTimer: ReturnType<typeof setTimeout> | null = null;
    private pingTimer: ReturnType<typeof setInterval> | null = null;
    private onStateChange?: (state: ConnectionState) => void;
    private onEvent?: (event: DeviceEvent) => void;
    private onPresence?: (frame: PresenceFrame) => void;
    private onOtaStatus?: (frame: OtaStatusFrame) => void;
    private onInfo?: (frame: DeviceInfoFrame) => void;
    private onDeviceUpdate?: (frame: DeviceUpdateFrame) => void;
    private onError?: (message: string) => void;

    constructor(options: TelemetrySocketOptions) {
        this.prefix = options.prefix ?? '';
        this.fleet = options.fleet ?? '';
        this.onStateChange = options.onStateChange;
        this.onEvent = options.onEvent;
        this.onPresence = options.onPresence;
        this.onOtaStatus = options.onOtaStatus;
        this.onInfo = options.onInfo;
        this.onDeviceUpdate = options.onDeviceUpdate;
        this.onError = options.onError;
    }

    connect(): void {
        if (typeof window === 'undefined') {
            this.onStateChange?.('disconnected');
            return;
        }

        this.closed = false;
        this.openSocket();
    }

    updateSubscription(prefix: string, fleet = ''): void {
        const previousPrefix = this.prefix;
        const previousFleet = this.fleet;
        this.prefix = prefix;
        this.fleet = fleet;

        if (previousPrefix === prefix && previousFleet === fleet) {
            return;
        }

        if (this.ws && this.ws.readyState === WebSocket.OPEN) {
            this.sendJson({ type: 'unsubscribe', prefix: previousPrefix });
            this.sendSubscribe();
        }
    }

    close(): void {
        this.closed = true;
        this.clearTimers();
        if (this.ws) {
            this.ws.onopen = null;
            this.ws.onmessage = null;
            this.ws.onerror = null;
            this.ws.onclose = null;
            this.ws.close();
            this.ws = null;
        }
        this.onStateChange?.('disconnected');
    }

    private openSocket(): void {
        if (this.closed) {
            return;
        }

        this.clearTimers();
        this.onStateChange?.(this.reconnectAttempts > 0 ? 'reconnecting' : 'connecting');

        const protocol = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
        // The socket authenticates with the session cookie; team_id lets the server refuse a stale page.
        const url = `${protocol}//${window.location.host}/api/v1/ws?team_id=${currentTeamId() ?? ''}`;

        try {
            this.ws = new WebSocket(url);
        } catch {
            this.scheduleReconnect();
            return;
        }

        this.ws.onopen = () => {
            this.reconnectAttempts = 0;
            this.onStateChange?.('connected');
            this.sendSubscribe();
            this.startPing();
        };

        this.ws.onmessage = (msg) => {
            if (typeof msg.data !== 'string') {
                return;
            }

            let frame: ServerFrame;
            try {
                frame = JSON.parse(msg.data) as ServerFrame;
            } catch {
                return;
            }

            if (frame.type === 'event' && frame.event) {
                this.onEvent?.(frame.event);
            } else if (frame.type === 'presence') {
                this.onPresence?.(frame);
            } else if (frame.type === 'ota.status') {
                this.onOtaStatus?.(frame);
            } else if (frame.type === 'device.info') {
                this.onInfo?.(frame);
            } else if (frame.type === 'device.update') {
                this.onDeviceUpdate?.(frame);
            } else if (frame.type === 'error') {
                this.onError?.(frame.message ?? frame.error ?? 'WebSocket error');
            }
        };

        this.ws.onerror = () => {
            // Browser fires onclose right after onerror; reconnect is handled there.
        };

        this.ws.onclose = () => {
            this.clearPing();
            this.ws = null;
            if (this.closed) {
                this.onStateChange?.('disconnected');
                return;
            }
            this.scheduleReconnect();
        };
    }

    private sendSubscribe(): void {
        const frame: { type: 'subscribe'; prefix: string; fleet?: string } = {
            type: 'subscribe',
            prefix: this.prefix,
        };
        if (this.fleet) {
            frame.fleet = this.fleet;
        }
        this.sendJson(frame);
    }

    private sendJson(payload: Record<string, unknown>): void {
        if (this.ws && this.ws.readyState === WebSocket.OPEN) {
            this.ws.send(JSON.stringify(payload));
        }
    }

    private startPing(): void {
        this.clearPing();
        this.pingTimer = setInterval(() => {
            this.sendJson({ type: 'ping' });
        }, 30000);
    }

    private scheduleReconnect(): void {
        if (this.closed) {
            return;
        }

        this.reconnectAttempts += 1;
        this.onStateChange?.('reconnecting');
        const delayMs = Math.min(15000, 1000 * 2 ** Math.min(this.reconnectAttempts - 1, 4));
        this.reconnectTimer = setTimeout(() => {
            this.openSocket();
        }, delayMs);
    }

    private clearPing(): void {
        if (this.pingTimer !== null) {
            clearInterval(this.pingTimer);
            this.pingTimer = null;
        }
    }

    private clearTimers(): void {
        this.clearPing();
        if (this.reconnectTimer !== null) {
            clearTimeout(this.reconnectTimer);
            this.reconnectTimer = null;
        }
    }
}
