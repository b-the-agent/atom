import { createStateStore, type StateStore } from '@json-render/core';
import {
    getPublishedDashboardState,
    getPublishedVariableHistory,
    getVariableHistory,
    invokeDeviceFunction,
    runPublishedDashboardAction,
    setDeviceVariable,
} from '@/lib/api';
import { TelemetrySocket } from '@/lib/ws';
import type { Device } from '@/types/atom';
import type { DashboardDevice, DataSource, VariableHistory } from './types';

/**
 * Keeps devices reactive for components and mirrors them into json-render
 * state at /devices/{id}, so specs can bind to readings and online state.
 */
abstract class BaseSource implements DataSource {
    devices = $state<Record<number, DashboardDevice>>({});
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

    abstract callFunction(device: number, fn: string, arg: string): Promise<string | undefined>;
    abstract setVariable(device: number, variable: string, value: unknown): Promise<void>;
    abstract history(device: number, key: string, hours: number): Promise<VariableHistory>;
    abstract close(): void;
}

/** The console's source: the team API and its live socket. */
export class TeamSource extends BaseSource {
    readonly interactive = true;
    private socket: TelemetrySocket;

    constructor(devices: Device[], state?: Record<string, unknown>) {
        super(
            devices.map((d) => ({
                id: d.id,
                name: d.name,
                online: d.online,
                components: d.components ?? [],
                variables: d.variables ?? {},
            })),
            state,
        );
        this.socket = new TelemetrySocket({
            onPresence: (f) => this.patch(f.device_id, { online: f.online }),
            onDeviceUpdate: (f) =>
                this.patch(f.device_id, {
                    ...(f.variables ? { variables: f.variables } : {}),
                    ...(f.components ? { components: f.components } : {}),
                }),
        });
        this.socket.connect();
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
        state?: Record<string, unknown>,
    ) {
        super(devices, state);
        this.timer = setInterval(() => void this.refresh(), 3000);
    }

    private async refresh() {
        if (document.hidden) {
            return;
        }
        try {
            const { devices } = await getPublishedDashboardState(this.slug);
            for (const d of devices) {
                this.put(d);
            }
        } catch {
            // The next poll tries again.
        }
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
