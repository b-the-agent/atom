import { createHash } from 'node:crypto';
import http from 'node:http';
import type { AddressInfo, Socket } from 'node:net';
import type {
  ClientWSFrame,
  Device,
  DeviceEvent,
  FirmwareRelease,
  OtaDeployment,
  ServerWSFrame,
} from '../src/types.js';

const WS_GUID = '258EAFA5-E914-47DA-95CA-C5AB0DC85B11';

export interface RecordedRequest {
  method: string;
  url: string;
  pathname: string;
  searchParams: URLSearchParams;
  headers: http.IncomingHttpHeaders;
  body: unknown;
}

export interface MockWSClient {
  id: number;
  url: string;
  token: string | null;
  frames: ClientWSFrame[];
  send(frame: ServerWSFrame): void;
  close(code?: number): void;
  destroy(): void;
  waitForFrame(
    predicate: (frame: ClientWSFrame) => boolean,
    timeoutMs?: number,
  ): Promise<ClientWSFrame>;
}

function encodeWSFrame(opcode: number, payload: Buffer): Buffer {
  const len = payload.length;
  let header: Buffer;
  if (len < 126) {
    header = Buffer.alloc(2);
    header[0] = 0x80 | opcode;
    header[1] = len;
  } else if (len < 65536) {
    header = Buffer.alloc(4);
    header[0] = 0x80 | opcode;
    header[1] = 126;
    header.writeUInt16BE(len, 2);
  } else {
    header = Buffer.alloc(10);
    header[0] = 0x80 | opcode;
    header[1] = 127;
    header.writeBigUInt64BE(BigInt(len), 2);
  }
  return Buffer.concat([header, payload]);
}

function createWSClientWrapper(
  id: number,
  socket: Socket,
  url: string,
  token: string | null,
  onClose: () => void,
): MockWSClient {
  const frames: ClientWSFrame[] = [];
  const waiters: Array<{
    predicate: (f: ClientWSFrame) => boolean;
    resolve: (f: ClientWSFrame) => void;
  }> = [];

  let buf = Buffer.alloc(0);

  const notifyFrame = (frame: ClientWSFrame): void => {
    frames.push(frame);
    for (let i = waiters.length - 1; i >= 0; i--) {
      const w = waiters[i];
      if (w && w.predicate(frame)) {
        waiters.splice(i, 1);
        w.resolve(frame);
      }
    }
  };

  socket.on('data', (chunk: Buffer) => {
    buf = Buffer.concat([buf, chunk]);

    while (buf.length >= 2) {
      const b0 = buf[0]!;
      const b1 = buf[1]!;
      const opcode = b0 & 0x0f;
      const masked = (b1 & 0x80) !== 0;
      let payloadLen = b1 & 0x7f;
      let offset = 2;

      if (payloadLen === 126) {
        if (buf.length < 4) return;
        payloadLen = buf.readUInt16BE(2);
        offset = 4;
      } else if (payloadLen === 127) {
        if (buf.length < 10) return;
        payloadLen = Number(buf.readBigUInt64BE(2));
        offset = 10;
      }

      const maskLen = masked ? 4 : 0;
      if (buf.length < offset + maskLen + payloadLen) {
        return;
      }

      let payload = buf.subarray(offset + maskLen, offset + maskLen + payloadLen);
      if (masked) {
        const mask = buf.subarray(offset, offset + 4);
        const unmasked = Buffer.alloc(payloadLen);
        for (let i = 0; i < payloadLen; i++) {
          unmasked[i] = payload[i]! ^ mask[i % 4]!;
        }
        payload = unmasked;
      }

      buf = buf.subarray(offset + maskLen + payloadLen);

      if (opcode === 0x08) {
        // Close frame
        try {
          socket.write(encodeWSFrame(0x08, Buffer.alloc(0)));
        } catch {
          // ignore
        }
        socket.end();
        return;
      }
      if (opcode === 0x09) {
        // Ping -> Pong
        socket.write(encodeWSFrame(0x0a, payload));
        continue;
      }
      if (opcode === 0x01) {
        const text = payload.toString('utf8');
        try {
          const parsed = JSON.parse(text) as ClientWSFrame;
          notifyFrame(parsed);
        } catch {
          // ignore non-JSON
        }
      }
    }
  });

  socket.on('close', onClose);
  socket.on('error', () => {
    // ignore socket errors during teardown
  });

  return {
    id,
    url,
    token,
    frames,
    send(frame: ServerWSFrame): void {
      if (!socket.destroyed) {
        socket.write(encodeWSFrame(0x01, Buffer.from(JSON.stringify(frame), 'utf8')));
      }
    },
    close(code = 1000): void {
      if (!socket.destroyed) {
        const payload = Buffer.alloc(2);
        payload.writeUInt16BE(code, 0);
        socket.write(encodeWSFrame(0x08, payload));
        socket.end();
      }
    },
    destroy(): void {
      socket.destroy();
    },
    waitForFrame(
      predicate: (frame: ClientWSFrame) => boolean,
      timeoutMs = 2000,
    ): Promise<ClientWSFrame> {
      const existing = frames.find(predicate);
      if (existing) {
        return Promise.resolve(existing);
      }
      return new Promise((resolve, reject) => {
        const timer = setTimeout(() => {
          reject(new Error(`Timed out waiting for WS frame after ${timeoutMs}ms`));
        }, timeoutMs);
        waiters.push({
          predicate,
          resolve: (frame) => {
            clearTimeout(timer);
            resolve(frame);
          },
        });
      });
    },
  };
}

export interface MockServer {
  baseUrl: string;
  requests: RecordedRequest[];
  wsClients: MockWSClient[];
  sseResponses: http.ServerResponse[];
  sampleDevice: Device;
  sampleEvent: DeviceEvent;
  sampleRelease: FirmwareRelease;
  sampleDeployment: OtaDeployment;
  onSSEConnect?: (req: RecordedRequest, res: http.ServerResponse) => void;
  onWSConnect?: (client: MockWSClient) => void;
  waitForWSClient(index: number, timeoutMs?: number): Promise<MockWSClient>;
  close(): Promise<void>;
}

export async function startMockServer(): Promise<MockServer> {
  const requests: RecordedRequest[] = [];
  const wsClients: MockWSClient[] = [];
  const sseResponses: http.ServerResponse[] = [];
  const wsWaiters: Array<{
    index: number;
    resolve: (client: MockWSClient) => void;
  }> = [];

  const sampleDevice: Device = {
    id: 1,
    uid: 'dev_0123456789abcdef',
    name: 'greenhouse-01',
    fleet: 'greenhouse',
    platform: 'esp32',
    firmware_version: '1.0.0',
    online: true,
    last_seen_at: '2026-01-01T00:00:00Z',
    functions: ['setRelay', 'reboot'],
    variables: { temp: 22.5 },
    components: [],
    metadata: { zone: 'north' },
    info: {},
    info_updated_at: null,
    tags: [],
    created_at: '2026-01-01T00:00:00Z',
    updated_at: '2026-01-01T00:00:00Z',
  };

  const sampleEvent: DeviceEvent = {
    id: 10,
    name: 'temp/greenhouse',
    data: '{"celsius":22.5}',
    source_device_id: 1,
    source_name: 'greenhouse-01',
    fleet: 'greenhouse',
    ttl_seconds: 60,
    private: false,
    published_at: '2026-01-01T00:00:00Z',
  };

  const sampleRelease: FirmwareRelease = {
    id: 7,
    uid: 'rel_0123456789abcdef',
    version: '1.2.0',
    platform: 'esp32-cyd',
    fleet: 'greenhouse',
    filename: 'cyd-1.2.0.bin',
    sha256: 'e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855',
    size_bytes: 512000,
    notes: 'Added TFT RGB support',
    created_at: '2026-01-02T00:00:00Z',
    updated_at: '2026-01-02T00:00:00Z',
  };

  const sampleDeployment: OtaDeployment = {
    id: 21,
    uid: 'ota_0123456789abcdef',
    release_id: 7,
    device_id: 1,
    status: 'dispatched',
    progress: 0,
    error_message: '',
    started_at: '2026-01-02T00:01:00Z',
    completed_at: null,
    created_at: '2026-01-02T00:01:00Z',
    updated_at: '2026-01-02T00:01:00Z',
  };

  let mockServer!: MockServer;

  const server = http.createServer((req, res) => {
    const fullUrl = new URL(req.url ?? '/', 'http://localhost');
    const chunks: Buffer[] = [];
    req.on('data', (c: Buffer) => chunks.push(c));
    req.on('end', () => {
      const rawBody = Buffer.concat(chunks).toString('utf8');
      let parsedBody: unknown = undefined;
      if (rawBody) {
        try {
          parsedBody = JSON.parse(rawBody);
        } catch {
          parsedBody = rawBody;
        }
      }

      const recorded: RecordedRequest = {
        method: req.method ?? 'GET',
        url: req.url ?? '/',
        pathname: fullUrl.pathname,
        searchParams: fullUrl.searchParams,
        headers: req.headers,
        body: parsedBody,
      };
      requests.push(recorded);

      // Auth check
      if (req.headers.authorization === 'Bearer invalid-token') {
        res.writeHead(401, { 'Content-Type': 'application/json' });
        res.end(JSON.stringify({ error: 'Unauthorized token', code: 'AUTH_INVALID' }));
        return;
      }

      // SSE endpoint
      if (req.method === 'GET' && fullUrl.pathname === '/api/v1/events/stream') {
        res.writeHead(200, {
          'Content-Type': 'text/event-stream',
          'Cache-Control': 'no-cache',
          Connection: 'keep-alive',
        });
        sseResponses.push(res);
        mockServer.onSSEConnect?.(recorded, res);
        return;
      }

      // REST routes
      const json = (status: number, data: unknown): void => {
        res.writeHead(status, { 'Content-Type': 'application/json' });
        res.end(JSON.stringify(data));
      };

      if (req.method === 'GET' && fullUrl.pathname === '/api/v1/devices') {
        return json(200, { devices: [sampleDevice] });
      }
      if (req.method === 'POST' && fullUrl.pathname === '/api/v1/devices') {
        const body = (parsedBody ?? {}) as Record<string, unknown>;
        return json(201, {
          device: {
            ...sampleDevice,
            id: 2,
            name: String(body.name ?? 'new-device'),
            fleet: String(body.fleet ?? 'default'),
          },
          token: 'dev_tok_plaintext_123',
        });
      }
      if (req.method === 'GET' && fullUrl.pathname === '/api/v1/devices/1') {
        return json(200, { device: sampleDevice });
      }
      if (req.method === 'GET' && fullUrl.pathname === '/api/v1/devices/99') {
        // Test unwrapped Device response compatibility
        return json(200, { ...sampleDevice, id: 99 });
      }
      if (req.method === 'PATCH' && fullUrl.pathname === '/api/v1/devices/1') {
        const body = (parsedBody ?? {}) as Record<string, unknown>;
        return json(200, {
          device: { ...sampleDevice, ...body },
        });
      }
      if (req.method === 'DELETE' && fullUrl.pathname === '/api/v1/devices/1') {
        res.writeHead(204);
        res.end();
        return;
      }
      if (req.method === 'GET' && fullUrl.pathname === '/api/v1/events') {
        return json(200, { events: [sampleEvent] });
      }
      if (req.method === 'POST' && fullUrl.pathname === '/api/v1/events') {
        const body = (parsedBody ?? {}) as Record<string, unknown>;
        return json(201, {
          event: {
            ...sampleEvent,
            id: 11,
            name: String(body.name ?? ''),
            data: String(body.data ?? ''),
            fleet: String(body.fleet ?? 'default'),
            ttl_seconds: Number(body.ttl_seconds ?? 60),
            private: Boolean(body.private ?? false),
          },
        });
      }
      if (
        req.method === 'GET' &&
        fullUrl.pathname === '/api/v1/devices/1/variables'
      ) {
        return json(200, { variables: { temp: 22.5, mode: 'auto' } });
      }
      if (
        req.method === 'GET' &&
        fullUrl.pathname === '/api/v1/devices/1/variables/temp'
      ) {
        return json(200, { key: 'temp', value: 23.25, cached: true });
      }
      if (req.method === 'PUT' && fullUrl.pathname === '/api/v1/devices/1/signal') {
        return json(200, { ok: true });
      }
      if (req.method === 'POST' && fullUrl.pathname === '/api/v1/devices/1/commands') {
        const body = (parsedBody ?? {}) as { command?: string };
        return json(202, { command: body.command, command_id: 'cmd_1' });
      }
      if (req.method === 'GET' && fullUrl.pathname === '/api/v1/devices/1/vitals') {
        return json(200, {
          vitals: [
            {
              id: 3,
              device_id: 1,
              payload: { device: { system: { uptime: 60 } } },
              created_at: '2026-01-01T00:00:00Z',
            },
          ],
        });
      }
      if (req.method === 'POST' && fullUrl.pathname === '/api/v1/devices/1/vitals') {
        res.writeHead(202);
        res.end();
        return;
      }
      if (req.method === 'GET' && fullUrl.pathname === '/api/v1/ledgers') {
        return json(200, {
          ledgers: [
            {
              id: 1,
              name: 'config',
              description: '',
              scope: 'team',
              direction: 'cloud_to_device',
              created_at: '2026-01-01T00:00:00Z',
              updated_at: '2026-01-01T00:00:00Z',
            },
          ],
        });
      }
      if (
        req.method === 'PUT' &&
        fullUrl.pathname === '/api/v1/ledgers/config/instances/team'
      ) {
        const body = (parsedBody ?? {}) as { data?: Record<string, unknown> };
        return json(200, {
          ledger: { id: 1, name: 'config' },
          instance: {
            id: 2,
            ledger_id: 1,
            scope: 'team',
            data: body.data ?? {},
            created_at: '2026-01-01T00:00:00Z',
            updated_at: '2026-01-01T00:00:00Z',
          },
        });
      }
      if (
        req.method === 'PUT' &&
        fullUrl.pathname.startsWith('/api/v1/devices/1/variables/')
      ) {
        const key = decodeURIComponent(
          fullUrl.pathname.slice('/api/v1/devices/1/variables/'.length),
        );
        const body = (parsedBody ?? {}) as { value: unknown };
        return json(200, { key, value: body.value });
      }
      if (
        req.method === 'POST' &&
        fullUrl.pathname === '/api/v1/devices/1/functions/setRelay'
      ) {
        const body = (parsedBody ?? {}) as { arg?: string };
        return json(200, {
          call_id: 'call_abc123',
          device_id: 1,
          name: 'setRelay',
          return_value: body.arg === 'on' ? 1 : 0,
        });
      }
      if (
        req.method === 'POST' &&
        fullUrl.pathname === '/api/v1/devices/1/functions/offlineFn'
      ) {
        return json(503, { error: 'Device is offline' });
      }
      if (
        req.method === 'POST' &&
        fullUrl.pathname === '/api/v1/operations/ai.generate/invocations'
      ) {
        return json(200, { ok: true, status: 200, data: 'hi', truncated: false });
      }
      if (
        req.method === 'POST' &&
        fullUrl.pathname === '/api/v1/operations/web.scrape/invocations'
      ) {
        return json(403, { error: 'No grant lets this caller use web.scrape.' });
      }
      if (req.method === 'POST' && fullUrl.pathname === '/api/v1/tokens') {
        const body = (parsedBody ?? {}) as Record<string, unknown>;
        return json(201, {
          token: {
            id: 5,
            name: String(body.name ?? 'cli'),
            scope: body.scope ?? 'admin',
            device_id: body.device_id ?? null,
          },
          plaintext: 'tok_secret_xyz',
        });
      }
      if (req.method === 'GET' && fullUrl.pathname === '/api/v1/tokens') {
        return json(200, {
          tokens: [{ id: 5, name: 'cli', scope: 'admin', device_id: null }],
        });
      }
      if (req.method === 'DELETE' && fullUrl.pathname === '/api/v1/tokens/5') {
        res.writeHead(204);
        res.end();
        return;
      }

      // Fleets, firmware locks, quarantine and provisioning
      const sampleFleet = {
        id: 3,
        name: 'lab',
        description: '',
        platform: 'esp32',
        firmware_release_id: null,
        auto_approve: false,
        device_count: 1,
        online_count: 1,
        up_to_date_count: 0,
        development_count: 0,
        locked_count: 0,
        quarantined_count: 0,
        created_at: '2026-01-01T00:00:00Z',
        updated_at: '2026-01-01T00:00:00Z',
      };
      if (req.method === 'GET' && fullUrl.pathname === '/api/v1/fleets') {
        return json(200, { fleets: [sampleFleet] });
      }
      if (
        (fullUrl.pathname.startsWith('/api/v1/fleets/') && !fullUrl.pathname.endsWith('/ota')) ||
        fullUrl.pathname === '/api/v1/fleets'
      ) {
        const body = (parsedBody ?? {}) as Record<string, unknown>;
        if (req.method === 'DELETE' && fullUrl.pathname === '/api/v1/fleets/lab') {
          res.writeHead(204);
          res.end();
          return;
        }
        if (fullUrl.pathname.endsWith('/firmware') && req.method === 'PUT') {
          return json(200, {
            fleet: { ...sampleFleet, firmware_release_id: body.release_id },
            deployments: [],
          });
        }
        if (fullUrl.pathname.endsWith('/devices')) {
          return json(200, { devices: [], deployments: [] });
        }
        return json(req.method === 'POST' ? 201 : 200, { fleet: { ...sampleFleet, ...body } });
      }
      if (fullUrl.pathname === '/api/v1/devices/1/firmware-lock') {
        const body = (parsedBody ?? {}) as Record<string, unknown>;
        return json(200, {
          device: { id: 1, locked_release_id: body.release_id ?? null },
          deployment: null,
        });
      }
      if (req.method === 'PUT' && fullUrl.pathname === '/api/v1/devices/1/approval') {
        const body = (parsedBody ?? {}) as Record<string, unknown>;
        return json(200, { device: { id: 1, approval: body.approval } });
      }
      if (req.method === 'POST' && fullUrl.pathname === '/api/v1/provisions') {
        const body = (parsedBody ?? {}) as Record<string, unknown>;
        return json(201, {
          device: { id: 7, hardware_id: body.hardware_id, approval: 'quarantined' },
          token: 'dos_provisioned',
          approval: 'quarantined',
        });
      }

      // Releases & OTA routes
      if (req.method === 'GET' && fullUrl.pathname === '/api/v1/releases') {
        return json(200, { releases: [sampleRelease] });
      }
      if (req.method === 'POST' && fullUrl.pathname === '/api/v1/releases') {
        return json(201, { release: sampleRelease });
      }
      if (req.method === 'GET' && fullUrl.pathname === '/api/v1/releases/7') {
        return json(200, { release: sampleRelease });
      }
      if (req.method === 'GET' && fullUrl.pathname === '/api/v1/releases/7/binary') {
        res.writeHead(200, { 'Content-Type': 'application/octet-stream' });
        res.end(Buffer.from('FAKE_BIN_DATA'));
        return;
      }
      if (req.method === 'DELETE' && fullUrl.pathname === '/api/v1/releases/7') {
        res.writeHead(204);
        res.end();
        return;
      }
      if (req.method === 'GET' && fullUrl.pathname === '/api/v1/ota') {
        return json(200, { deployments: [sampleDeployment] });
      }
      if (req.method === 'GET' && fullUrl.pathname === '/api/v1/devices/1/ota') {
        return json(200, { deployments: [sampleDeployment] });
      }
      if (req.method === 'POST' && fullUrl.pathname === '/api/v1/devices/1/ota') {
        const body = (parsedBody ?? {}) as { release_id?: number };
        return json(201, {
          deployment: {
            ...sampleDeployment,
            release_id: Number(body.release_id ?? 7),
          },
          dispatched: true,
        });
      }
      if (
        req.method === 'POST' &&
        fullUrl.pathname === '/api/v1/fleets/greenhouse/ota'
      ) {
        const body = (parsedBody ?? {}) as { release_id?: number };
        return json(201, {
          deployments: [
            {
              ...sampleDeployment,
              release_id: Number(body.release_id ?? 7),
            },
          ],
          dispatched_count: 1,
        });
      }

      json(404, { error: 'Not found' });
    });
  });

  let nextWSId = 1;
  server.on('upgrade', (req, socket: Socket) => {
    const fullUrl = new URL(req.url ?? '/', 'http://localhost');
    if (fullUrl.pathname !== '/api/v1/ws') {
      socket.destroy();
      return;
    }

    const key = req.headers['sec-websocket-key'];
    if (typeof key !== 'string') {
      socket.destroy();
      return;
    }

    const accept = createHash('sha1')
      .update(key + WS_GUID)
      .digest('base64');

    socket.write(
      [
        'HTTP/1.1 101 Switching Protocols',
        'Upgrade: websocket',
        'Connection: Upgrade',
        `Sec-WebSocket-Accept: ${accept}`,
        '',
        '',
      ].join('\r\n'),
    );

    const client = createWSClientWrapper(
      nextWSId++,
      socket,
      req.url ?? '/api/v1/ws',
      fullUrl.searchParams.get('token'),
      () => {
        // keep in wsClients history for inspection
      },
    );

    const idx = wsClients.length;
    wsClients.push(client);

    for (let i = wsWaiters.length - 1; i >= 0; i--) {
      const w = wsWaiters[i];
      if (w && w.index === idx) {
        wsWaiters.splice(i, 1);
        w.resolve(client);
      }
    }

    mockServer.onWSConnect?.(client);
  });

  await new Promise<void>((resolve) => {
    server.listen(0, '127.0.0.1', () => resolve());
  });

  const addr = server.address() as AddressInfo;
  const baseUrl = `http://127.0.0.1:${addr.port}`;

  mockServer = {
    baseUrl,
    requests,
    wsClients,
    sseResponses,
    sampleDevice,
    sampleEvent,
    sampleRelease,
    sampleDeployment,
    waitForWSClient(index: number, timeoutMs = 2000): Promise<MockWSClient> {
      if (wsClients[index]) {
        return Promise.resolve(wsClients[index]!);
      }
      return new Promise((resolve, reject) => {
        const timer = setTimeout(() => {
          reject(
            new Error(`Timed out waiting for WS client #${index} after ${timeoutMs}ms`),
          );
        }, timeoutMs);
        wsWaiters.push({
          index,
          resolve: (c) => {
            clearTimeout(timer);
            resolve(c);
          },
        });
      });
    },
    async close(): Promise<void> {
      for (const res of sseResponses) {
        if (!res.writableEnded) {
          res.end();
        }
      }
      for (const client of wsClients) {
        client.destroy();
      }
      await new Promise<void>((resolve, reject) => {
        server.close((err) => (err ? reject(err) : resolve()));
      });
    },
  };

  return mockServer;
}
