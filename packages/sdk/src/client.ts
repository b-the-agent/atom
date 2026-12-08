import { DeviceOSError } from './errors.js';
import { startSSEStream } from './sse.js';
import type {
  ApiToken,
  CallFunctionOptions,
  ClientWSFrame,
  ConnectionState,
  CreateDeviceInput,
  CreateDeviceResponse,
  CreateTokenInput,
  CreateTokenResponse,
  DeployToDeviceResult,
  DeployToFleetOptions,
  DeployToFleetResult,
  Device,
  DeviceEvent,
  DeviceOSOptions,
  EventHandler,
  FirmwareRelease,
  FunctionCallResult,
  FunctionCallWSFrame,
  ListEventsFilter,
  ListOtaDeploymentsFilter,
  ListReleasesFilter,
  OtaDeployment,
  OtaStatusHandler,
  PresenceHandler,
  PublishEventOptions,
  SSEOptions,
  SSEStreamHandle,
  ServerWSFrame,
  SubscribeOptions,
  UpdateDeviceInput,
  UploadReleaseInput,
  VariableResult,
  VirtualDeviceHandle,
  VirtualDeviceOptions,
  WebSocketConstructor,
  WebSocketLike,
} from './types.js';

const WS_OPEN = 1;

interface SubscriptionEntry {
  id: number;
  prefix: string;
  fleet?: string;
  handler: EventHandler;
}

function serializeEventData(data: unknown): string {
  if (typeof data === 'string') {
    return data;
  }
  if (data === undefined) {
    return '';
  }
  return JSON.stringify(data);
}

function matchesSubscription(
  event: DeviceEvent,
  prefix: string,
  fleet?: string,
): boolean {
  if (fleet && event.fleet !== fleet) {
    return false;
  }
  if (prefix === '' || prefix === '*') {
    return true;
  }
  return event.name.startsWith(prefix);
}

function toWebSocketBaseUrl(httpBaseUrl: string): string {
  if (httpBaseUrl.startsWith('https://')) {
    return `wss://${httpBaseUrl.slice('https://'.length)}`;
  }
  if (httpBaseUrl.startsWith('http://')) {
    return `ws://${httpBaseUrl.slice('http://'.length)}`;
  }
  if (httpBaseUrl.startsWith('ws://') || httpBaseUrl.startsWith('wss://')) {
    return httpBaseUrl;
  }
  return `ws://${httpBaseUrl}`;
}

async function decodeWSMessageData(data: unknown): Promise<string | null> {
  if (typeof data === 'string') {
    return data;
  }
  if (data instanceof ArrayBuffer) {
    return new TextDecoder().decode(new Uint8Array(data));
  }
  if (ArrayBuffer.isView(data)) {
    return new TextDecoder().decode(
      new Uint8Array(data.buffer, data.byteOffset, data.byteLength),
    );
  }
  if (typeof Blob !== 'undefined' && data instanceof Blob) {
    return await data.text();
  }
  return null;
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null;
}

export class DeviceOS {
  private readonly baseUrl: string;
  private readonly token: string;
  private readonly fetchImpl: typeof fetch;
  private readonly WebSocketImpl?: WebSocketConstructor;
  private readonly reconnectEnabled: boolean;
  private readonly reconnectBaseDelayMs: number;
  private readonly reconnectMaxDelayMs: number;
  private readonly pingIntervalMs: number;
  private readonly onConnectionStateChange?: (state: ConnectionState) => void;
  private readonly onError?: (error: Error) => void;

  // Shared WebSocket state for subscribe() / onPresence() / onOtaStatus()
  private ws: WebSocketLike | null = null;
  private state: ConnectionState = 'disconnected';
  private manuallyDisconnected = false;
  private reconnectAttempt = 0;
  private reconnectTimer: ReturnType<typeof setTimeout> | null = null;
  private pingTimer: ReturnType<typeof setInterval> | null = null;
  private nextSubId = 1;
  private readonly subscriptions = new Map<number, SubscriptionEntry>();
  private readonly presenceHandlers = new Set<PresenceHandler>();
  private readonly otaStatusHandlers = new Set<OtaStatusHandler>();

  readonly devices: {
    list: () => Promise<Device[]>;
    create: (input: CreateDeviceInput) => Promise<CreateDeviceResponse>;
    get: (id: number | string) => Promise<Device>;
    update: (
      id: number | string,
      patch: UpdateDeviceInput,
    ) => Promise<Device>;
    delete: (id: number | string) => Promise<void>;
  };

  readonly events: {
    list: (filters?: ListEventsFilter) => Promise<DeviceEvent[]>;
    publish: (
      name: string,
      data: unknown,
      opts?: PublishEventOptions,
    ) => Promise<DeviceEvent>;
  };

  readonly variables: {
    getAll: (deviceId: number | string) => Promise<Record<string, unknown>>;
    set: (
      deviceId: number | string,
      key: string,
      value: unknown,
    ) => Promise<VariableResult>;
  };

  readonly functions: {
    call: (
      deviceId: number | string,
      name: string,
      arg?: string,
      opts?: CallFunctionOptions,
    ) => Promise<FunctionCallResult>;
  };

  readonly tokens: {
    create: (input: CreateTokenInput) => Promise<CreateTokenResponse>;
    list: () => Promise<ApiToken[]>;
    delete: (id: number | string) => Promise<void>;
  };

  readonly releases: {
    list: (filters?: ListReleasesFilter) => Promise<FirmwareRelease[]>;
    get: (id: number | string) => Promise<FirmwareRelease>;
    upload: (input: UploadReleaseInput) => Promise<FirmwareRelease>;
    delete: (id: number | string) => Promise<void>;
    binaryUrl: (id: number | string) => string;
  };

  readonly ota: {
    list: (filters?: ListOtaDeploymentsFilter) => Promise<OtaDeployment[]>;
    forDevice: (deviceId: number | string) => Promise<OtaDeployment[]>;
    deployToDevice: (
      deviceId: number | string,
      releaseId: number,
    ) => Promise<DeployToDeviceResult>;
    deployToFleet: (
      fleet: string,
      releaseId: number,
      opts?: DeployToFleetOptions,
    ) => Promise<DeployToFleetResult>;
  };

  constructor(options: DeviceOSOptions) {
    if (!options.baseUrl) {
      throw new Error('DeviceOS requires a non-empty baseUrl');
    }
    if (!options.token) {
      throw new Error('DeviceOS requires a non-empty token');
    }

    this.baseUrl = options.baseUrl.replace(/\/+$/, '');
    this.token = options.token;
    this.fetchImpl =
      options.fetchImpl ??
      ((input, init) => {
        if (typeof globalThis.fetch !== 'function') {
          throw new Error(
            'Global fetch is not available. Pass fetchImpl in DeviceOSOptions.',
          );
        }
        return globalThis.fetch(input, init);
      });
    this.WebSocketImpl =
      options.WebSocketImpl ??
      (typeof globalThis.WebSocket === 'function'
        ? (globalThis.WebSocket as unknown as WebSocketConstructor)
        : undefined);
    this.reconnectEnabled = options.reconnect ?? true;
    this.reconnectBaseDelayMs = options.reconnectBaseDelayMs ?? 250;
    this.reconnectMaxDelayMs = options.reconnectMaxDelayMs ?? 15_000;
    this.pingIntervalMs = options.pingIntervalMs ?? 30_000;
    this.onConnectionStateChange = options.onConnectionStateChange;
    this.onError = options.onError;

    this.devices = {
      list: async (): Promise<Device[]> => {
        const res = await this.request<{ devices: Device[] }>(
          'GET',
          '/api/v1/devices',
        );
        return res.devices;
      },
      create: async (
        input: CreateDeviceInput,
      ): Promise<CreateDeviceResponse> => {
        return await this.request<CreateDeviceResponse>(
          'POST',
          '/api/v1/devices',
          input,
        );
      },
      get: async (id: number | string): Promise<Device> => {
        const res = await this.request<{ device: Device } | Device>(
          'GET',
          `/api/v1/devices/${encodeURIComponent(String(id))}`,
        );
        return isRecord(res) && 'device' in res && isRecord(res.device)
          ? (res.device as unknown as Device)
          : (res as Device);
      },
      update: async (
        id: number | string,
        patch: UpdateDeviceInput,
      ): Promise<Device> => {
        const res = await this.request<{ device: Device } | Device>(
          'PATCH',
          `/api/v1/devices/${encodeURIComponent(String(id))}`,
          patch,
        );
        return isRecord(res) && 'device' in res && isRecord(res.device)
          ? (res.device as unknown as Device)
          : (res as Device);
      },
      delete: async (id: number | string): Promise<void> => {
        await this.request<void>(
          'DELETE',
          `/api/v1/devices/${encodeURIComponent(String(id))}`,
        );
      },
    };

    this.events = {
      list: async (filters?: ListEventsFilter): Promise<DeviceEvent[]> => {
        const params = new URLSearchParams();
        if (filters?.prefix !== undefined && filters.prefix !== '') {
          params.set('prefix', filters.prefix);
        }
        if (filters?.fleet !== undefined && filters.fleet !== '') {
          params.set('fleet', filters.fleet);
        }
        if (filters?.device_id !== undefined) {
          params.set('device_id', String(filters.device_id));
        }
        if (filters?.limit !== undefined) {
          params.set('limit', String(filters.limit));
        }
        const qs = params.toString();
        const path = qs ? `/api/v1/events?${qs}` : '/api/v1/events';
        const res = await this.request<{ events: DeviceEvent[] }>('GET', path);
        return res.events;
      },
      publish: (name, data, opts) => this.publish(name, data, opts),
    };

    this.variables = {
      getAll: async (
        deviceId: number | string,
      ): Promise<Record<string, unknown>> => {
        const res = await this.request<{ variables: Record<string, unknown> }>(
          'GET',
          `/api/v1/devices/${encodeURIComponent(String(deviceId))}/variables`,
        );
        return res.variables;
      },
      set: async (
        deviceId: number | string,
        key: string,
        value: unknown,
      ): Promise<VariableResult> => {
        return await this.request<VariableResult>(
          'PUT',
          `/api/v1/devices/${encodeURIComponent(String(deviceId))}/variables/${encodeURIComponent(key)}`,
          { value },
        );
      },
    };

    this.functions = {
      call: async (
        deviceId: number | string,
        name: string,
        arg = '',
        opts?: CallFunctionOptions,
      ): Promise<FunctionCallResult> => {
        const body: { arg: string; timeout_ms?: number } = { arg };
        if (opts?.timeout_ms !== undefined) {
          body.timeout_ms = opts.timeout_ms;
        }
        return await this.request<FunctionCallResult>(
          'POST',
          `/api/v1/devices/${encodeURIComponent(String(deviceId))}/functions/${encodeURIComponent(name)}`,
          body,
        );
      },
    };

    this.tokens = {
      create: async (input: CreateTokenInput): Promise<CreateTokenResponse> => {
        return await this.request<CreateTokenResponse>(
          'POST',
          '/api/v1/tokens',
          input,
        );
      },
      list: async (): Promise<ApiToken[]> => {
        const res = await this.request<{ tokens: ApiToken[] }>(
          'GET',
          '/api/v1/tokens',
        );
        return res.tokens;
      },
      delete: async (id: number | string): Promise<void> => {
        await this.request<void>(
          'DELETE',
          `/api/v1/tokens/${encodeURIComponent(String(id))}`,
        );
      },
    };

    this.releases = {
      list: async (filters?: ListReleasesFilter): Promise<FirmwareRelease[]> => {
        const params = new URLSearchParams();
        if (filters?.fleet !== undefined && filters.fleet !== '') {
          params.set('fleet', filters.fleet);
        }
        if (filters?.platform !== undefined && filters.platform !== '') {
          params.set('platform', filters.platform);
        }
        const qs = params.toString();
        const path = qs ? `/api/v1/releases?${qs}` : '/api/v1/releases';
        const res = await this.request<{ releases: FirmwareRelease[] }>(
          'GET',
          path,
        );
        return res.releases;
      },
      get: async (id: number | string): Promise<FirmwareRelease> => {
        const res = await this.request<{ release: FirmwareRelease } | FirmwareRelease>(
          'GET',
          `/api/v1/releases/${encodeURIComponent(String(id))}`,
        );
        return isRecord(res) && 'release' in res && isRecord(res.release)
          ? (res.release as unknown as FirmwareRelease)
          : (res as FirmwareRelease);
      },
      upload: async (input: UploadReleaseInput): Promise<FirmwareRelease> => {
        const form = new FormData();
        const blob =
          input.file instanceof Blob
            ? input.file
            : new Blob(
                [
                  input.file instanceof Uint8Array
                    ? new Uint8Array(input.file)
                    : input.file,
                ],
                { type: 'application/octet-stream' },
              );
        form.append('file', blob, input.filename ?? 'firmware.bin');
        form.append('version', input.version);
        if (input.platform !== undefined && input.platform !== '') {
          form.append('platform', input.platform);
        }
        if (input.fleet !== undefined && input.fleet !== '') {
          form.append('fleet', input.fleet);
        }
        if (input.notes !== undefined && input.notes !== '') {
          form.append('notes', input.notes);
        }
        const res = await this.request<{ release: FirmwareRelease } | FirmwareRelease>(
          'POST',
          '/api/v1/releases',
          form,
        );
        return isRecord(res) && 'release' in res && isRecord(res.release)
          ? (res.release as unknown as FirmwareRelease)
          : (res as FirmwareRelease);
      },
      delete: async (id: number | string): Promise<void> => {
        await this.request<void>(
          'DELETE',
          `/api/v1/releases/${encodeURIComponent(String(id))}`,
        );
      },
      binaryUrl: (id: number | string): string => {
        return `${this.baseUrl}/api/v1/releases/${encodeURIComponent(String(id))}/binary`;
      },
    };

    this.ota = {
      list: async (
        filters?: ListOtaDeploymentsFilter,
      ): Promise<OtaDeployment[]> => {
        const params = new URLSearchParams();
        if (filters?.device_id !== undefined) {
          params.set('device_id', String(filters.device_id));
        }
        if (filters?.release_id !== undefined) {
          params.set('release_id', String(filters.release_id));
        }
        if (filters?.limit !== undefined) {
          params.set('limit', String(filters.limit));
        }
        const qs = params.toString();
        const path = qs ? `/api/v1/ota?${qs}` : '/api/v1/ota';
        const res = await this.request<{ deployments: OtaDeployment[] }>(
          'GET',
          path,
        );
        return res.deployments;
      },
      forDevice: async (
        deviceId: number | string,
      ): Promise<OtaDeployment[]> => {
        const res = await this.request<{ deployments: OtaDeployment[] }>(
          'GET',
          `/api/v1/devices/${encodeURIComponent(String(deviceId))}/ota`,
        );
        return res.deployments;
      },
      deployToDevice: async (
        deviceId: number | string,
        releaseId: number,
      ): Promise<DeployToDeviceResult> => {
        return await this.request<DeployToDeviceResult>(
          'POST',
          `/api/v1/devices/${encodeURIComponent(String(deviceId))}/ota`,
          { release_id: releaseId },
        );
      },
      deployToFleet: async (
        fleet: string,
        releaseId: number,
        opts?: DeployToFleetOptions,
      ): Promise<DeployToFleetResult> => {
        const payload: { release_id: number; online_only?: boolean } = {
          release_id: releaseId,
        };
        if (opts?.online_only !== undefined) {
          payload.online_only = opts.online_only;
        }
        return await this.request<DeployToFleetResult>(
          'POST',
          `/api/v1/fleets/${encodeURIComponent(fleet)}/ota`,
          payload,
        );
      },
    };
  }

  get connectionState(): ConnectionState {
    return this.state;
  }

  async publish(
    name: string,
    data: unknown,
    opts?: PublishEventOptions,
  ): Promise<DeviceEvent> {
    const payload: Record<string, unknown> = {
      name,
      data: serializeEventData(data),
    };
    if (opts?.fleet !== undefined) {
      payload.fleet = opts.fleet;
    }
    if (opts?.ttl_seconds !== undefined) {
      payload.ttl_seconds = opts.ttl_seconds;
    }
    if (opts?.private !== undefined) {
      payload.private = opts.private;
    }

    const res = await this.request<{ event: DeviceEvent } | DeviceEvent>(
      'POST',
      '/api/v1/events',
      payload,
    );
    return isRecord(res) && 'event' in res && isRecord(res.event)
      ? (res.event as unknown as DeviceEvent)
      : (res as DeviceEvent);
  }

  subscribe(
    prefix: string,
    handler: EventHandler,
    opts?: SubscribeOptions,
  ): () => void {
    const id = this.nextSubId++;
    const fleet = opts?.fleet;
    const hadMatchingKey = this.hasSubscriptionKey(prefix, fleet);

    this.subscriptions.set(id, { id, prefix, fleet, handler });
    this.manuallyDisconnected = false;

    if (this.ws && this.ws.readyState === WS_OPEN) {
      if (!hadMatchingKey) {
        this.sendWSFrame(this.ws, {
          type: 'subscribe',
          prefix,
          ...(fleet ? { fleet } : {}),
        });
      }
    } else {
      this.ensureConnected();
    }

    let unsubscribed = false;
    const unsubscribe = (): void => {
      if (unsubscribed) {
        return;
      }
      unsubscribed = true;
      opts?.signal?.removeEventListener('abort', unsubscribe);

      const entry = this.subscriptions.get(id);
      if (!entry) {
        return;
      }
      this.subscriptions.delete(id);

      if (
        this.ws &&
        this.ws.readyState === WS_OPEN &&
        !this.hasPrefix(entry.prefix)
      ) {
        this.sendWSFrame(this.ws, {
          type: 'unsubscribe',
          prefix: entry.prefix,
        });
      }
    };

    if (opts?.signal) {
      if (opts.signal.aborted) {
        unsubscribe();
      } else {
        opts.signal.addEventListener('abort', unsubscribe, { once: true });
      }
    }

    return unsubscribe;
  }

  onPresence(handler: PresenceHandler): () => void {
    this.presenceHandlers.add(handler);
    this.manuallyDisconnected = false;
    this.ensureConnected();

    return () => {
      this.presenceHandlers.delete(handler);
    };
  }

  onOtaStatus(handler: OtaStatusHandler): () => void {
    this.otaStatusHandlers.add(handler);
    this.manuallyDisconnected = false;
    this.ensureConnected();

    return () => {
      this.otaStatusHandlers.delete(handler);
    };
  }

  disconnect(): void {
    this.manuallyDisconnected = true;
    this.clearTimers();
    if (this.ws) {
      const socket = this.ws;
      this.ws = null;
      try {
        socket.close(1000, 'Client disconnect');
      } catch {
        // Ignore close errors
      }
    }
    this.setState('disconnected');
  }

  streamSSE(
    prefix: string,
    handler: EventHandler,
    opts?: SSEOptions,
  ): SSEStreamHandle {
    const params = new URLSearchParams();
    if (prefix !== '') {
      params.set('prefix', prefix);
    }
    if (opts?.fleet) {
      params.set('fleet', opts.fleet);
    }
    const qs = params.toString();
    const url = qs
      ? `${this.baseUrl}/api/v1/events/stream?${qs}`
      : `${this.baseUrl}/api/v1/events/stream`;

    return startSSEStream(
      url,
      this.token,
      this.fetchImpl,
      handler,
      opts,
      this.onError,
    );
  }

  connectDevice(opts: VirtualDeviceOptions = {}): VirtualDeviceHandle {
    const WS = this.requireWebSocket();
    const wsUrl = this.buildWebSocketUrl();

    const reconnectEnabled = opts.reconnect ?? this.reconnectEnabled;
    const baseDelay = opts.reconnectBaseDelayMs ?? this.reconnectBaseDelayMs;
    const maxDelay = opts.reconnectMaxDelayMs ?? this.reconnectMaxDelayMs;
    const pingInterval = opts.pingIntervalMs ?? this.pingIntervalMs;

    const variables: Record<string, unknown> = { ...(opts.variables ?? {}) };
    const functions = opts.functions ?? {};
    const functionNames = Object.keys(functions);

    let socket: WebSocketLike | null = null;
    let isConnected = false;
    let disconnected = false;
    let attempt = 0;
    let reconnectTimer: ReturnType<typeof setTimeout> | null = null;
    let pingTimer: ReturnType<typeof setInterval> | null = null;

    let subIdCounter = 1;
    const localSubs = new Map<number, SubscriptionEntry>();
    const localPresence = new Set<PresenceHandler>();

    let resolveReady!: () => void;
    let readyResolved = false;
    const readyPromise = new Promise<void>((resolve) => {
      resolveReady = () => {
        if (!readyResolved) {
          readyResolved = true;
          resolve();
        }
      };
    });

    const clearDeviceTimers = (): void => {
      if (reconnectTimer !== null) {
        clearTimeout(reconnectTimer);
        reconnectTimer = null;
      }
      if (pingTimer !== null) {
        clearInterval(pingTimer);
        pingTimer = null;
      }
    };

    const sendFrame = (frame: ClientWSFrame): void => {
      if (socket && socket.readyState === WS_OPEN) {
        socket.send(JSON.stringify(frame));
      }
    };

    const handleFunctionCall = async (
      frame: FunctionCallWSFrame,
    ): Promise<void> => {
      const fn = functions[frame.name];
      if (!fn) {
        sendFrame({
          type: 'function.result',
          call_id: frame.call_id,
          return_value: null,
          error: `Unknown function: ${frame.name}`,
        });
        return;
      }

      try {
        const result = await fn(frame.arg);
        sendFrame({
          type: 'function.result',
          call_id: frame.call_id,
          return_value: result ?? null,
        });
      } catch (err) {
        sendFrame({
          type: 'function.result',
          call_id: frame.call_id,
          return_value: null,
          error: err instanceof Error ? err.message : String(err),
        });
      }
    };

    const openSocket = (): void => {
      if (disconnected) {
        return;
      }

      const ws = new WS(wsUrl);
      socket = ws;

      ws.addEventListener('open', () => {
        if (socket !== ws || disconnected) {
          return;
        }
        isConnected = true;
        attempt = 0;

        const hello: ClientWSFrame = {
          type: 'device.hello',
          variables: { ...variables },
          functions: functionNames,
          ...(opts.firmwareVersion
            ? { firmware_version: opts.firmwareVersion }
            : {}),
        };
        sendFrame(hello);

        // Re-subscribe any active local subscriptions
        const sent = new Set<string>();
        for (const sub of localSubs.values()) {
          const key = `${sub.prefix}\0${sub.fleet ?? ''}`;
          if (!sent.has(key)) {
            sent.add(key);
            sendFrame({
              type: 'subscribe',
              prefix: sub.prefix,
              ...(sub.fleet ? { fleet: sub.fleet } : {}),
            });
          }
        }

        if (pingInterval > 0) {
          pingTimer = setInterval(() => {
            sendFrame({ type: 'ping' });
          }, pingInterval);
        }

        resolveReady();
      });

      ws.addEventListener('message', (ev) => {
        if (socket !== ws) {
          return;
        }
        void (async () => {
          const raw = await decodeWSMessageData(ev.data);
          if (!raw) {
            return;
          }
          let frame: ServerWSFrame;
          try {
            frame = JSON.parse(raw) as ServerWSFrame;
          } catch {
            return;
          }

          switch (frame.type) {
            case 'connected':
              opts.onConnected?.({
                clientId: frame.client_id ?? '',
                deviceId: frame.device_id,
              });
              break;
            case 'function.call':
              void handleFunctionCall(frame);
              break;
            case 'event':
              for (const sub of localSubs.values()) {
                if (matchesSubscription(frame.event, sub.prefix, sub.fleet)) {
                  sub.handler(frame.event);
                }
              }
              break;
            case 'presence':
              for (const handler of localPresence) {
                handler({
                  device_id: frame.device_id,
                  uid: frame.uid,
                  online: frame.online,
                });
              }
              break;
            case 'error':
              (opts.onError ?? this.onError)?.(new Error(frame.message));
              break;
            case 'pong':
            case 'ota.status':
              break;
          }
        })();
      });

      ws.addEventListener('error', () => {
        if (socket !== ws) {
          return;
        }
        (opts.onError ?? this.onError)?.(
          new Error('Virtual device WebSocket error'),
        );
      });

      ws.addEventListener('close', () => {
        if (socket !== ws) {
          return;
        }
        const wasConnected = isConnected;
        isConnected = false;
        socket = null;
        clearDeviceTimers();
        if (wasConnected) {
          opts.onDisconnected?.();
        }

        if (!disconnected && reconnectEnabled) {
          const delay = Math.min(baseDelay * 2 ** attempt, maxDelay);
          attempt += 1;
          reconnectTimer = setTimeout(() => {
            reconnectTimer = null;
            openSocket();
          }, delay);
        }
      });
    };

    openSocket();

    return {
      get connected(): boolean {
        return isConnected;
      },
      ready(): Promise<void> {
        return readyPromise;
      },
      setVariable(key: string, value: unknown): void {
        variables[key] = value;
        sendFrame({ type: 'variable.set', key, value });
      },
      publish(
        name: string,
        data: unknown,
        pubOpts?: PublishEventOptions,
      ): void {
        sendFrame({
          type: 'publish',
          name,
          data: serializeEventData(data),
          ...(pubOpts?.fleet !== undefined ? { fleet: pubOpts.fleet } : {}),
          ...(pubOpts?.private !== undefined
            ? { private: pubOpts.private }
            : {}),
        });
      },
      subscribe(
        prefix: string,
        handler: EventHandler,
        subOpts?: SubscribeOptions,
      ): () => void {
        const id = subIdCounter++;
        const fleet = subOpts?.fleet;
        const alreadySubscribed = Array.from(localSubs.values()).some(
          (s) => s.prefix === prefix && s.fleet === fleet,
        );
        localSubs.set(id, { id, prefix, fleet, handler });

        if (!alreadySubscribed) {
          sendFrame({
            type: 'subscribe',
            prefix,
            ...(fleet ? { fleet } : {}),
          });
        }

        let removed = false;
        const unsub = (): void => {
          if (removed) {
            return;
          }
          removed = true;
          subOpts?.signal?.removeEventListener('abort', unsub);
          const entry = localSubs.get(id);
          if (!entry) {
            return;
          }
          localSubs.delete(id);
          const stillHasPrefix = Array.from(localSubs.values()).some(
            (s) => s.prefix === entry.prefix,
          );
          if (!stillHasPrefix) {
            sendFrame({ type: 'unsubscribe', prefix: entry.prefix });
          }
        };

        if (subOpts?.signal) {
          if (subOpts.signal.aborted) {
            unsub();
          } else {
            subOpts.signal.addEventListener('abort', unsub, { once: true });
          }
        }

        return unsub;
      },
      onPresence(handler: PresenceHandler): () => void {
        localPresence.add(handler);
        return () => {
          localPresence.delete(handler);
        };
      },
      disconnect(): void {
        disconnected = true;
        isConnected = false;
        clearDeviceTimers();
        if (socket) {
          const s = socket;
          socket = null;
          try {
            s.close(1000, 'Device disconnect');
          } catch {
            // Ignore close errors
          }
        }
        resolveReady();
      },
    };
  }

  private buildWebSocketUrl(): string {
    const wsBase = toWebSocketBaseUrl(this.baseUrl);
    return `${wsBase}/api/v1/ws?token=${encodeURIComponent(this.token)}`;
  }

  private requireWebSocket(): WebSocketConstructor {
    if (!this.WebSocketImpl) {
      throw new Error(
        'Global WebSocket is not available. Pass WebSocketImpl in DeviceOSOptions.',
      );
    }
    return this.WebSocketImpl;
  }

  private hasSubscriptionKey(prefix: string, fleet?: string): boolean {
    for (const sub of this.subscriptions.values()) {
      if (sub.prefix === prefix && sub.fleet === fleet) {
        return true;
      }
    }
    return false;
  }

  private hasPrefix(prefix: string): boolean {
    for (const sub of this.subscriptions.values()) {
      if (sub.prefix === prefix) {
        return true;
      }
    }
    return false;
  }

  private setState(next: ConnectionState): void {
    if (this.state !== next) {
      this.state = next;
      this.onConnectionStateChange?.(next);
    }
  }

  private clearTimers(): void {
    if (this.reconnectTimer !== null) {
      clearTimeout(this.reconnectTimer);
      this.reconnectTimer = null;
    }
    if (this.pingTimer !== null) {
      clearInterval(this.pingTimer);
      this.pingTimer = null;
    }
  }

  private sendWSFrame(ws: WebSocketLike, frame: ClientWSFrame): void {
    if (ws.readyState === WS_OPEN) {
      ws.send(JSON.stringify(frame));
    }
  }

  private ensureConnected(): void {
    if (this.ws || this.manuallyDisconnected) {
      return;
    }
    if (this.reconnectTimer !== null) {
      clearTimeout(this.reconnectTimer);
      this.reconnectTimer = null;
    }

    const WS = this.requireWebSocket();
    this.setState(this.reconnectAttempt > 0 ? 'reconnecting' : 'connecting');

    const ws = new WS(this.buildWebSocketUrl());
    this.ws = ws;

    ws.addEventListener('open', () => {
      if (this.ws !== ws || this.manuallyDisconnected) {
        return;
      }
      this.reconnectAttempt = 0;
      this.setState('connected');

      // Re-subscribe all active (prefix, fleet) pairs
      const sent = new Set<string>();
      for (const sub of this.subscriptions.values()) {
        const key = `${sub.prefix}\0${sub.fleet ?? ''}`;
        if (!sent.has(key)) {
          sent.add(key);
          this.sendWSFrame(ws, {
            type: 'subscribe',
            prefix: sub.prefix,
            ...(sub.fleet ? { fleet: sub.fleet } : {}),
          });
        }
      }

      if (this.pingIntervalMs > 0) {
        this.pingTimer = setInterval(() => {
          if (this.ws === ws) {
            this.sendWSFrame(ws, { type: 'ping' });
          }
        }, this.pingIntervalMs);
      }
    });

    ws.addEventListener('message', (ev) => {
      if (this.ws !== ws) {
        return;
      }
      void (async () => {
        const raw = await decodeWSMessageData(ev.data);
        if (!raw) {
          return;
        }
        let frame: ServerWSFrame;
        try {
          frame = JSON.parse(raw) as ServerWSFrame;
        } catch {
          return;
        }

        switch (frame.type) {
          case 'event':
            for (const sub of this.subscriptions.values()) {
              if (matchesSubscription(frame.event, sub.prefix, sub.fleet)) {
                sub.handler(frame.event);
              }
            }
            break;
          case 'presence':
            for (const handler of this.presenceHandlers) {
              handler({
                device_id: frame.device_id,
                uid: frame.uid,
                online: frame.online,
              });
            }
            break;
          case 'ota.status':
            for (const handler of this.otaStatusHandlers) {
              handler({
                deployment_id: frame.deployment_id,
                device_id: frame.device_id,
                release_id: frame.release_id,
                status: frame.status,
                progress: frame.progress,
                ...(frame.error !== undefined ? { error: frame.error } : {}),
              });
            }
            break;
          case 'error':
            this.onError?.(new Error(frame.message));
            break;
          case 'connected':
          case 'pong':
          case 'function.call':
            break;
        }
      })();
    });

    ws.addEventListener('error', () => {
      if (this.ws !== ws) {
        return;
      }
      this.onError?.(new Error('DeviceOS WebSocket error'));
    });

    ws.addEventListener('close', () => {
      if (this.ws !== ws) {
        return;
      }
      this.ws = null;
      this.clearTimers();

      const hasListeners =
        this.subscriptions.size > 0 ||
        this.presenceHandlers.size > 0 ||
        this.otaStatusHandlers.size > 0;
      if (!this.manuallyDisconnected && this.reconnectEnabled && hasListeners) {
        this.setState('reconnecting');
        const delay = Math.min(
          this.reconnectBaseDelayMs * 2 ** this.reconnectAttempt,
          this.reconnectMaxDelayMs,
        );
        this.reconnectAttempt += 1;
        this.reconnectTimer = setTimeout(() => {
          this.reconnectTimer = null;
          this.ensureConnected();
        }, delay);
      } else {
        this.setState('disconnected');
      }
    });
  }

  private async request<T>(
    method: string,
    path: string,
    body?: unknown,
  ): Promise<T> {
    const headers: Record<string, string> = {
      Accept: 'application/json',
      Authorization: `Bearer ${this.token}`,
    };

    let encodedBody: BodyInit | undefined;
    if (body !== undefined) {
      if (typeof FormData !== 'undefined' && body instanceof FormData) {
        encodedBody = body;
      } else {
        headers['Content-Type'] = 'application/json';
        encodedBody = JSON.stringify(body);
      }
    }

    const response = await this.fetchImpl(`${this.baseUrl}${path}`, {
      method,
      headers,
      body: encodedBody,
    });

    if (response.status === 204) {
      return undefined as T;
    }

    const text = await response.text();
    let parsed: unknown = undefined;
    if (text) {
      try {
        parsed = JSON.parse(text);
      } catch {
        parsed = text;
      }
    }

    if (!response.ok) {
      let message = `HTTP ${response.status} ${response.statusText || ''}`.trim();
      let code: string | undefined;
      if (isRecord(parsed)) {
        if (typeof parsed.error === 'string' && parsed.error) {
          message = parsed.error;
        } else if (typeof parsed.message === 'string' && parsed.message) {
          message = parsed.message;
        }
        if (typeof parsed.code === 'string') {
          code = parsed.code;
        }
      }
      throw new DeviceOSError(message, response.status, parsed, code);
    }

    return parsed as T;
  }
}
