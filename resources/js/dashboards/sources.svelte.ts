import { createStateStore, type StateStore } from '@json-render/core';
import {
    getPublishedDashboardState,
    listDeviceEvents,
    getPublishedVariableHistory,
    getVariableHistory,
    invokeDeviceFunction,
    runPublishedDashboardAction,
    setDeviceVariable,
} from '@/lib/api';
import { TelemetrySocket } from '@/lib/ws';
import type { Device } from '@/types/atom';
import type { DashboardDevice, DashboardEvent, DataSource, VariableHistory } from './types';

/**
 * Keeps devices reactive for components and mirrors them into json-render
 * state at /devices/{id}, so specs can bind to readings and online state.
 */
abstract class BaseSource implements DataSource {
    devices = $state<Record<number, DashboardDevice>>({});
    /** Latest events by `${device} ${name}`; null when the device never published one. */
    protected events = $state<Record<string, DashboardEvent | null>>({});
    readonly store: StateStore;
    abstract readonly interactive: boolean;

    constructor(devices: DashboardDevice[], state: Record<string, unknown> = {}) {
        this.store = createStateStore({ ...state });
        for (const d of devices) {
            this.put(d);
        }
    }

    protected put(d: DashboardDevice) {
        this.devices[d.id] = d;
        this.store.set(`/devices/${d.id}`, { name: d.name, online: d.online, variables: { ...d.variables } });
    }

    protected patch(id: number, change: Partial<DashboardDevice>) {
        const current = this.devices[id];
        if (current) {
            this.put({ ...current, ...change, variables: { ...current.variables, ...change.variables } });
        }
    }

    latestEvent(device: number, name: string): DashboardEvent | null | undefined {
        return this.events[`${device} ${name}`];
    }

    abstract callFunction(device: number, fn: string, arg: string): Promise<string | undefined>;
    abstract setVariable(device: number, variable: string, value: unknown): Promise<void>;
    abstract history(device: number, key: string, hours: number): Promise<VariableHistory>;
    abstract close(): void;
}

/** The console's source: the team API and its live socket. */
export class TeamSource extends BaseSource {
    readonly interactive = true;
    private socket: TelemetrySocket;
    private requested = new Set<string>();

    constructor(devices: Device[], state?: Record<string, unknown>) {
        super(
            devices.map((d) => ({
                id: d.id,
                name: d.name,
                online: d.online,
                components: d.components ?? [],
                variables: d.variables ?? {},
                functions: d.functions ?? [],
            })),
            state,
        );
        this.socket = new TelemetrySocket({
            onEvent: (e) => {
                // Device 0 follows the event from any source, such as the CLI or an app.
                for (const device of [e.source_device_id, 0]) {
                    const key = `${device} ${e.name}`;
                    if (device !== null && this.requested.has(key)) {
                        this.events[key] = {
                            device,
                            name: e.name,
                            source: e.source_name,
                            data: e.data,
                            published_at: e.published_at,
                        };
                    }
                }
            },
            onPresence: (f) => this.patch(f.device_id, { online: f.online }),
            onDeviceUpdate: (f) =>
                this.patch(f.device_id, {
                    ...(f.variables ? { variables: f.variables } : {}),
                    ...(f.components ? { components: f.components } : {}),
                }),
        });
        this.socket.connect();
    }

    // Loads an event the first time a widget asks for it; the socket keeps it current after that.
    latestEvent(device: number, name: string) {
        const key = `${device} ${name}`;
        if (!this.requested.has(key)) {
            this.requested.add(key);
            void listDeviceEvents({ device_id: device || undefined, name, limit: 1 })
                .then(({ events }) => {
                    const e = events[0];
                    // A live event may have landed while this loaded; it is newer.
                    if (!this.events[key]) {
                        this.events[key] = e
                            ? { device, name, source: e.source_name, data: e.data, published_at: e.published_at }
                            : null;
                    }
                })
                // Showing "hasn't sent" beats a widget stuck loading; the socket still delivers the next one.
                .catch(() => (this.events[key] ??= null));
        }
        return this.events[key];
    }

    async callFunction(device: number, fn: string, arg: string) {
        const res = await invokeDeviceFunction(device, fn, arg, 10000);
        return res.error || undefined;
    }

    async setVariable(device: number, variable: string, value: unknown) {
        const res = await setDeviceVariable(device, variable, value);
        this.patch(device, { variables: { [variable]: res.value } });
    }

    history(device: number, key: string, hours: number) {
        return getVariableHistory(device, key, hours);
    }

    close() {
        this.socket.close();
    }
}

/**
 * A public dashboard's source. Visitors have no socket, so it polls the
 * dashboard's state, which holds only what the spec reaches.
 */
export class PublicSource extends BaseSource {
    private timer: ReturnType<typeof setInterval>;

    constructor(
        private slug: string,
        readonly interactive: boolean,
        devices: DashboardDevice[],
        events: DashboardEvent[],
        state?: Record<string, unknown>,
    ) {
        super(devices, state);
        this.putEvents(events);
        this.timer = setInterval(() => void this.refresh(), 3000);
    }

    private async refresh() {
        if (document.hidden) {
            return;
        }
        try {
            const { devices, events } = await getPublishedDashboardState(this.slug);
            for (const d of devices) {
                this.put(d);
            }
            this.putEvents(events);
        } catch {
            // The next poll tries again.
        }
    }

    private putEvents(events: DashboardEvent[]) {
        for (const e of events) {
            this.events[`${e.device} ${e.name}`] = e;
        }
    }

    // The server sends every event the spec shows, so one it left out was never published.
    latestEvent(device: number, name: string) {
        return this.events[`${device} ${name}`] ?? null;
    }

    async callFunction(device: number, fn: string, arg: string) {
        const res = await runPublishedDashboardAction(this.slug, {
            action: 'atom.callFunction',
            device,
            function: fn,
            arg,
        });
        void this.refresh();
        return res.error || undefined;
    }

    async setVariable(device: number, variable: string, value: unknown) {
        const res = await runPublishedDashboardAction(this.slug, {
            action: 'atom.setVariable',
            device,
            variable,
            value,
        });
        this.patch(device, { variables: { [variable]: res.value } });
    }

    history(device: number, key: string, hours: number) {
        return getPublishedVariableHistory(this.slug, device, key, hours);
    }

    close() {
        clearInterval(this.timer);
    }
}
