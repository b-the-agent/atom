export type TokenScope = 'admin' | 'fleet' | 'device';

export interface Device {
  id: number;
  uid: string;
  name: string;
  fleet: string;
  platform: string;
  firmware_version: string;
  online: boolean;
  last_seen_at: string | null;
  functions: string[];
  variables: Record<string, unknown>;
  metadata: Record<string, unknown>;
  /** What the device last reported about itself: chip, network, memory, signal, uptime. */
  info: Record<string, unknown>;
  info_updated_at: string | null;
  created_at: string;
  updated_at: string;
}

export interface CreateDeviceInput {
  name: string;
  fleet?: string;
  platform?: string;
  firmware_version?: string;
  metadata?: Record<string, unknown>;
}

export interface CreateDeviceResponse {
  device: Device;
  token: string;
}

export interface UpdateDeviceInput {
  name?: string;
  fleet?: string;
  platform?: string;
  firmware_version?: string;
  metadata?: Record<string, unknown>;
}

export interface DeviceEvent {
  id: number;
  name: string;
  data: string;
  source_device_id: number | null;
  source_name: string;
  fleet: string;
  ttl_seconds: number;
  private: boolean;
  published_at: string;
}

export interface ListEventsFilter {
  prefix?: string;
  fleet?: string;
  device_id?: number;
  limit?: number;
}

export interface PublishEventOptions {
  fleet?: string;
  ttl_seconds?: number;
  private?: boolean;
}

export interface PresenceEvent {
  device_id: number;
  uid: string;
  online: boolean;
}

export interface VariableResult {
  key: string;
  value: unknown;
}

export interface CallFunctionOptions {
  timeout_ms?: number;
}

export interface FunctionCallResult {
  call_id: string;
  device_id: number;
  name: string;
  return_value: unknown;
  error?: string;
}

export interface ApiToken {
  id: number;
  name: string;
  scope: TokenScope;
  device_id: number | null;
  last_used_at?: string | null;
  created_at?: string;
  updated_at?: string;
}

export interface CreateTokenInput {
  name: string;
  scope: TokenScope;
  device_id?: number;
}

export interface CreateTokenResponse {
  token: ApiToken;
  plaintext: string;
}

export type OtaDeploymentStatus =
  | 'pending'
  | 'dispatched'
  | 'downloading'
  | 'flashing'
  | 'rebooting'
  | 'succeeded'
  | 'failed'
  | (string & {});

export interface FirmwareRelease {
  id: number;
  uid: string;
  version: string;
  platform: string;
  fleet: string;
  filename: string;
  sha256: string;
  size_bytes: number;
  notes: string;
  created_at: string;
  updated_at: string;
}

export interface ListReleasesFilter {
  fleet?: string;
  platform?: string;
}

export interface UploadReleaseInput {
  file: Blob | Uint8Array | ArrayBuffer;
  filename?: string;
  version: string;
  platform?: string;
  fleet?: string;
  notes?: string;
}

export interface OtaDeployment {
  id: number;
  uid: string;
  release_id: number;
  device_id: number;
  status: OtaDeploymentStatus;
  progress: number;
  error_message: string;
  started_at: string | null;
  completed_at: string | null;
  created_at: string;
  updated_at: string;
}

export interface ListOtaDeploymentsFilter {
  device_id?: number;
  release_id?: number;
  limit?: number;
}

export interface DeployToDeviceResult {
  deployment: OtaDeployment;
  dispatched: boolean;
}

export interface DeployToFleetOptions {
  online_only?: boolean;
}

export interface DeployToFleetResult {
  deployments: OtaDeployment[];
  dispatched_count: number;
}

export interface OtaStatusEvent {
  deployment_id: number;
  device_id: number;
  release_id: number;
  status: OtaDeploymentStatus;
  progress: number;
  error?: string;
}

export type ConnectionState =
  | 'disconnected'
  | 'connecting'
  | 'connected'
  | 'reconnecting';

export type EventHandler = (event: DeviceEvent) => void;
export type PresenceHandler = (presence: PresenceEvent) => void;
export type OtaStatusHandler = (status: OtaStatusEvent) => void;

export interface SubscribeOptions {
  fleet?: string;
  signal?: AbortSignal;
}

export interface SSEOptions {
  fleet?: string;
  signal?: AbortSignal;
  onOpen?: () => void;
  onError?: (error: Error) => void;
}

export interface SSEStreamHandle {
  readonly controller: AbortController;
  readonly done: Promise<void>;
  close(): void;
  abort(): void;
}

export interface WebSocketLike {
  readonly readyState: number;
  send(data: string): void;
  close(code?: number, reason?: string): void;
  addEventListener(type: 'open', listener: (ev: unknown) => void): void;
  addEventListener(
    type: 'message',
    listener: (ev: { data: unknown }) => void,
  ): void;
  addEventListener(
    type: 'close',
    listener: (ev: { code?: number; reason?: string }) => void,
  ): void;
  addEventListener(type: 'error', listener: (ev: unknown) => void): void;
}

export interface WebSocketConstructor {
  new (url: string): WebSocketLike;
  readonly OPEN?: number;
}

export interface DeviceOSOptions {
  baseUrl: string;
  token: string;
  fetchImpl?: typeof fetch;
  WebSocketImpl?: WebSocketConstructor;
  reconnect?: boolean;
  reconnectBaseDelayMs?: number;
  reconnectMaxDelayMs?: number;
  pingIntervalMs?: number;
  onConnectionStateChange?: (state: ConnectionState) => void;
  onError?: (error: Error) => void;
}

export type VirtualDeviceFunctionHandler = (
  arg: string,
) => unknown | Promise<unknown>;

export interface VirtualDeviceOptions {
  firmwareVersion?: string;
  variables?: Record<string, unknown>;
  functions?: Record<string, VirtualDeviceFunctionHandler>;
  reconnect?: boolean;
  reconnectBaseDelayMs?: number;
  reconnectMaxDelayMs?: number;
  pingIntervalMs?: number;
  onConnected?: (info: { clientId: string; deviceId?: number }) => void;
  onDisconnected?: () => void;
  onError?: (error: Error) => void;
}

export interface VirtualDeviceHandle {
  readonly connected: boolean;
  ready(): Promise<void>;
  setVariable(key: string, value: unknown): void;
  publish(name: string, data: unknown, opts?: PublishEventOptions): void;
  subscribe(
    prefix: string,
    handler: EventHandler,
    opts?: SubscribeOptions,
  ): () => void;
  onPresence(handler: PresenceHandler): () => void;
  disconnect(): void;
}

// Client -> Server WebSocket frames
export interface SubscribeWSFrame {
  type: 'subscribe';
  prefix: string;
  fleet?: string;
}

export interface UnsubscribeWSFrame {
  type: 'unsubscribe';
  prefix: string;
}

export interface PublishWSFrame {
  type: 'publish';
  name: string;
  data: string;
  fleet?: string;
  private?: boolean;
}

export interface DeviceHelloWSFrame {
  type: 'device.hello';
  variables?: Record<string, unknown>;
  functions?: string[];
  firmware_version?: string;
  info?: Record<string, unknown>;
}

export interface VariableSetWSFrame {
  type: 'variable.set';
  key: string;
  value: unknown;
}

export interface FunctionResultWSFrame {
  type: 'function.result';
  call_id: string;
  return_value: unknown;
  error?: string;
}

export interface PingWSFrame {
  type: 'ping';
}

export type ClientWSFrame =
  | SubscribeWSFrame
  | UnsubscribeWSFrame
  | PublishWSFrame
  | DeviceHelloWSFrame
  | VariableSetWSFrame
  | FunctionResultWSFrame
  | PingWSFrame;

// Server -> Client WebSocket frames
export interface ConnectedWSFrame {
  type: 'connected';
  client_id?: string;
  device_id?: number;
}

export interface EventWSFrame {
  type: 'event';
  event: DeviceEvent;
}

export interface FunctionCallWSFrame {
  type: 'function.call';
  call_id: string;
  name: string;
  arg: string;
}

export interface PresenceWSFrame {
  type: 'presence';
  device_id: number;
  uid: string;
  online: boolean;
}

export interface OtaStatusWSFrame {
  type: 'ota.status';
  deployment_id: number;
  device_id: number;
  release_id: number;
  status: OtaDeploymentStatus;
  progress: number;
  error?: string;
}

export interface PongWSFrame {
  type: 'pong';
}

export interface ErrorWSFrame {
  type: 'error';
  message: string;
}

export type ServerWSFrame =
  | ConnectedWSFrame
  | EventWSFrame
  | FunctionCallWSFrame
  | PresenceWSFrame
  | OtaStatusWSFrame
  | PongWSFrame
  | ErrorWSFrame;
