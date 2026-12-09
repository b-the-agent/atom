import assert from 'node:assert/strict';
import { afterEach, describe, it } from 'node:test';
import { Atom, AtomError } from '../src/index.js';
import type {
  DeviceEvent,
  DeviceUpdate,
  OtaStatusEvent,
  PresenceEvent,
} from '../src/index.js';
import { startMockServer, type MockServer } from './mock-server.js';

let server: MockServer | null = null;

afterEach(async () => {
  if (server) {
    await server.close();
    server = null;
  }
});

describe('Atom REST client', () => {
  it('handles devices CRUD, Bearer auth, and wrapped/unwrapped responses', async () => {
    server = await startMockServer();
    const os = new Atom({
      baseUrl: `${server.baseUrl}/`,
      token: 'admin_token_123',
    });

    const list = await os.devices.list();
    assert.equal(list.length, 1);
    assert.equal(list[0]?.uid, 'dev_0123456789abcdef');
    assert.equal(
      server.requests[0]?.headers.authorization,
      'Bearer admin_token_123',
    );

    const created = await os.devices.create({
      name: 'sensor-02',
      fleet: 'lab',
      platform: 'rp2040',
    });
    assert.equal(created.device.name, 'sensor-02');
    assert.equal(created.token, 'dev_tok_plaintext_123');

    const wrapped = await os.devices.get(1);
    assert.equal(wrapped.id, 1);

    const unwrapped = await os.devices.get(99);
    assert.equal(unwrapped.id, 99);

    const updated = await os.devices.update(1, { name: 'greenhouse-renamed' });
    assert.equal(updated.name, 'greenhouse-renamed');

    await os.devices.delete(1);
    assert.equal(server.requests.at(-1)?.method, 'DELETE');
  });

  it('publishes events with automatic JSON stringification and lists with query filters', async () => {
    server = await startMockServer();
    const os = new Atom({ baseUrl: server.baseUrl, token: 'admin_token' });

    const objEvent = await os.publish(
      'temp/greenhouse',
      { celsius: 24.1, ok: true },
      { fleet: 'greenhouse', ttl_seconds: 120, private: true },
    );
    assert.equal(objEvent.data, '{"celsius":24.1,"ok":true}');
    assert.equal(objEvent.fleet, 'greenhouse');
    assert.equal(objEvent.ttl_seconds, 120);
    assert.equal(objEvent.private, true);

    const strEvent = await os.publish('status/ping', 'alive');
    assert.equal(strEvent.data, 'alive');

    const listed = await os.events.list({
      prefix: 'temp/',
      fleet: 'greenhouse',
      device_id: 1,
      limit: 25,
    });
    assert.equal(listed.length, 1);
    const req = server.requests.at(-1)!;
    assert.equal(req.searchParams.get('prefix'), 'temp/');
    assert.equal(req.searchParams.get('fleet'), 'greenhouse');
    assert.equal(req.searchParams.get('device_id'), '1');
    assert.equal(req.searchParams.get('limit'), '25');
  });

  it('handles variables, remote function calls, tokens, and structured AtomError', async () => {
    server = await startMockServer();
    const os = new Atom({ baseUrl: server.baseUrl, token: 'admin_token' });

    const vars = await os.variables.getAll(1);
    assert.deepEqual(vars, { temp: 22.5, mode: 'auto' });

    const setRes = await os.variables.set(1, 'target_temp', 21.0);
    assert.deepEqual(setRes, { key: 'target_temp', value: 21.0 });

    const fnRes = await os.functions.call(1, 'setRelay', 'on', {
      timeout_ms: 4000,
    });
    assert.equal(fnRes.call_id, 'call_abc123');
    assert.equal(fnRes.return_value, 1);
    assert.deepEqual(server.requests.at(-1)?.body, {
      arg: 'on',
      timeout_ms: 4000,
    });

    await assert.rejects(
      () => os.functions.call(1, 'offlineFn', ''),
      (err: unknown) => {
        assert.ok(err instanceof AtomError);
        assert.equal(err.status, 503);
        assert.equal(err.message, 'Device is offline');
        return true;
      },
    );

    const tokRes = await os.tokens.create({ name: 'ci', scope: 'fleet' });
    assert.equal(tokRes.plaintext, 'tok_secret_xyz');
    const tokList = await os.tokens.list();
    assert.equal(tokList.length, 1);
    await os.tokens.delete(5);

    const badClient = new Atom({
      baseUrl: server.baseUrl,
      token: 'invalid-token',
    });
    await assert.rejects(
      () => badClient.devices.list(),
      (err: unknown) => {
        assert.ok(err instanceof AtomError);
        assert.equal(err.status, 401);
        assert.equal(err.code, 'AUTH_INVALID');
        assert.equal(err.message, 'Unauthorized token');
        return true;
      },
    );
  });
});

describe('Atom fleets', () => {
  it('manages fleets, firmware locks, quarantine, and provisioning', async () => {
    server = await startMockServer();
    const os = new Atom({ baseUrl: server.baseUrl, token: 'admin_token' });

    assert.equal((await os.fleets.list())[0]?.name, 'lab');
    await os.fleets.create({ name: 'lab', auto_approve: true });
    assert.deepEqual(server.requests.at(-1)?.body, { name: 'lab', auto_approve: true });

    const released = await os.fleets.release('lab', 9);
    assert.equal(released.fleet.firmware_release_id, 9);
    assert.equal(server.requests.at(-1)?.pathname, '/api/v1/fleets/lab/firmware');

    await os.fleets.addDevices('lab', [1, 2]);
    assert.deepEqual(server.requests.at(-1)?.body, { device_ids: [1, 2] });
    await os.fleets.delete('lab');
    assert.equal(server.requests.at(-1)?.method, 'DELETE');

    const locked = await os.devices.lock(1, 9);
    assert.equal(locked.device.locked_release_id, 9);
    await os.devices.unlock(1);
    assert.equal(server.requests.at(-1)?.method, 'DELETE');

    assert.equal((await os.devices.deny(1)).approval, 'denied');
    assert.equal((await os.devices.approve(1)).approval, 'approved');

    const key = new Atom({ baseUrl: server.baseUrl, token: 'dos_provisioning_key' });
    const provisioned = await key.devices.provision({ hardware_id: 'aa:bb' });
    assert.equal(provisioned.token, 'dos_provisioned');
    assert.equal(provisioned.approval, 'quarantined');
    assert.equal(server.requests.at(-1)?.headers.authorization, 'Bearer dos_provisioning_key');
  });
});

describe('Atom Particle-parity REST endpoints', () => {
  it('reads variables live, signals, commands, vitals, ledgers, and forced OTA', async () => {
    server = await startMockServer();
    const os = new Atom({ baseUrl: server.baseUrl, token: 'admin_token' });

    assert.deepEqual(await os.variables.get(1, 'temp'), {
      key: 'temp',
      value: 23.25,
      cached: true,
    });

    await os.devices.signal(1, true);
    assert.deepEqual(server.requests.at(-1)?.body, { signal: true });

    const cmd = await os.devices.command(1, 'safe_mode');
    assert.equal(cmd.command_id, 'cmd_1');
    assert.deepEqual(server.requests.at(-1)?.body, { command: 'safe_mode' });

    const vitals = await os.vitals.list(1, { limit: 5 });
    assert.equal(vitals[0]?.payload.device?.system?.uptime, 60);
    assert.equal(server.requests.at(-1)?.searchParams.get('limit'), '5');
    await os.vitals.refresh(1);
    assert.equal(server.requests.at(-1)?.method, 'POST');

    const ledgers = await os.ledgers.list();
    assert.equal(ledgers[0]?.name, 'config');
    const instance = await os.ledgers.instances.set(
      'config',
      'team',
      { interval: 30 },
      { mode: 'merge' },
    );
    assert.deepEqual(instance.data, { interval: 30 });
    assert.deepEqual(server.requests.at(-1)?.body, {
      data: { interval: 30 },
      set_mode: 'merge',
    });

    await os.ota.deployToDevice(1, 7, { force: true });
    assert.deepEqual(server.requests.at(-1)?.body, { release_id: 7, force: true });

    await os.publish('cam/frame', new Uint8Array([1, 2, 3]), {
      contentType: 'application/octet-stream',
      ttl: 30,
    });
    assert.deepEqual(server.requests.at(-1)?.body, {
      name: 'cam/frame',
      data: 'AQID',
      ttl_seconds: 30,
      content_type: 'application/octet-stream',
    });
  });
});

describe('Atom WebSocket subscribe, presence, and auto-reconnect', () => {
  it('supports multiple local handlers, prefix/fleet filtering, presence, and auto-reconnect re-subscribe', async () => {
    server = await startMockServer();
    const states: string[] = [];
    const os = new Atom({
      baseUrl: server.baseUrl,
      token: 'ws_tok_1',
      reconnectBaseDelayMs: 30,
      reconnectMaxDelayMs: 100,
      pingIntervalMs: 0,
      onConnectionStateChange: (s) => states.push(s),
    });

    const tempEventsA: DeviceEvent[] = [];
    const tempEventsB: DeviceEvent[] = [];
    const labEvents: DeviceEvent[] = [];
    const presences: PresenceEvent[] = [];

    const unsubA = os.subscribe('temp/', (e) => tempEventsA.push(e));
    const unsubB = os.subscribe('temp/', (e) => tempEventsB.push(e));
    const unsubLab = os.subscribe('sensor/', (e) => labEvents.push(e), {
      fleet: 'lab',
    });
    const unsubPresence = os.onPresence((p) => presences.push(p));

    const ws1 = await server.waitForWSClient(0);
    assert.equal(ws1.token, 'ws_tok_1');

    // Wait for both unique subscribe frames (temp/ deduplicated across A and B!)
    await ws1.waitForFrame((f) => f.type === 'subscribe' && f.prefix === 'temp/');
    await ws1.waitForFrame(
      (f) => f.type === 'subscribe' && f.prefix === 'sensor/' && f.fleet === 'lab',
    );
    const tempSubCount = ws1.frames.filter(
      (f) => f.type === 'subscribe' && f.prefix === 'temp/',
    ).length;
    assert.equal(tempSubCount, 1);

    // Deliver matching & non-matching events + presence
    ws1.send({
      type: 'event',
      event: { ...server.sampleEvent, id: 101, name: 'temp/roof', fleet: 'default' },
    });
    ws1.send({
      type: 'event',
      event: { ...server.sampleEvent, id: 102, name: 'sensor/co2', fleet: 'greenhouse' },
    });
    ws1.send({
      type: 'event',
      event: { ...server.sampleEvent, id: 103, name: 'sensor/co2', fleet: 'lab' },
    });
    ws1.send({
      type: 'presence',
      device_id: 1,
      uid: 'dev_0123456789abcdef',
      online: true,
    });

    await new Promise((r) => setTimeout(r, 40));
    assert.equal(tempEventsA.length, 1);
    assert.equal(tempEventsB.length, 1);
    assert.equal(labEvents.length, 1);
    assert.equal(labEvents[0]?.id, 103);
    assert.equal(presences.length, 1);
    assert.equal(presences[0]?.online, true);

    // Unsubscribing one of two temp/ handlers should NOT send wire unsubscribe
    unsubA();
    await new Promise((r) => setTimeout(r, 20));
    assert.equal(
      ws1.frames.some((f) => f.type === 'unsubscribe' && f.prefix === 'temp/'),
      false,
    );

    // Force drop the socket to trigger auto-reconnect!
    ws1.destroy();

    const ws2 = await server.waitForWSClient(1);
    await ws2.waitForFrame((f) => f.type === 'subscribe' && f.prefix === 'temp/');
    await ws2.waitForFrame(
      (f) => f.type === 'subscribe' && f.prefix === 'sensor/' && f.fleet === 'lab',
    );

    // Event delivered after reconnect still reaches remaining active handlers
    ws2.send({
      type: 'event',
      event: { ...server.sampleEvent, id: 201, name: 'temp/after-reconnect' },
    });
    await new Promise((r) => setTimeout(r, 40));
    assert.equal(tempEventsA.length, 1); // unsubscribed earlier
    assert.equal(tempEventsB.length, 2);
    assert.equal(tempEventsB[1]?.id, 201);

    // Unsubscribing the last temp/ handler sends wire unsubscribe
    unsubB();
    await ws2.waitForFrame(
      (f) => f.type === 'unsubscribe' && f.prefix === 'temp/',
    );

    unsubLab();
    unsubPresence();
    os.disconnect();
    assert.equal(os.connectionState, 'disconnected');
    assert.ok(states.includes('reconnecting'));
    assert.ok(states.includes('connected'));
  });
});

describe('Atom fetch-based SSE streaming', () => {
  it('parses split SSE chunks, Bearer auth header, comments, and closes cleanly', async () => {
    server = await startMockServer();
    const received: DeviceEvent[] = [];
    let opened = false;

    server.onSSEConnect = (req, res) => {
      assert.equal(req.headers.authorization, 'Bearer sse_tok');
      assert.equal(req.searchParams.get('prefix'), 'temp/');
      assert.equal(req.searchParams.get('fleet'), 'greenhouse');

      // Send comment + split event across multiple chunks with \r\n
      res.write(': keepalive\r\n\r\n');
      const payload1 = JSON.stringify({
        ...server!.sampleEvent,
        id: 301,
        name: 'temp/chunked',
      });
      res.write('event: device-event\r\n');
      res.write(`data: ${payload1.slice(0, 15)}`);
      setTimeout(() => {
        res.write(`${payload1.slice(15)}\r\n\r\n`);
        res.write(
          `event: device-event\ndata: ${JSON.stringify({
            ...server!.sampleEvent,
            id: 302,
            name: 'temp/second',
          })}\n\n`,
        );
      }, 20);
    };

    const os = new Atom({ baseUrl: server.baseUrl, token: 'sse_tok' });
    const stream = os.streamSSE('temp/', (ev) => received.push(ev), {
      fleet: 'greenhouse',
      onOpen: () => {
        opened = true;
      },
    });

    await new Promise((r) => setTimeout(r, 80));
    assert.equal(opened, true);
    assert.equal(received.length, 2);
    assert.equal(received[0]?.id, 301);
    assert.equal(received[1]?.id, 302);

    stream.close();
    await stream.done;
  });
});

describe('Atom Virtual Device mode', () => {
  it('sends device.hello, handles sync/async/error/unknown function.call, setVariable, publish, and subscribe', async () => {
    server = await startMockServer();
    let connectedInfo: { clientId: string; deviceId?: number } | null = null;

    const os = new Atom({
      baseUrl: server.baseUrl,
      token: 'device_tok_99',
      reconnectBaseDelayMs: 30,
      pingIntervalMs: 0,
    });

    const handle = os.connectDevice({
      firmwareVersion: '2.1.0',
      variables: { temp: 20.5, armed: false },
      functions: {
        addTen: (arg) => Number(arg) + 10,
        asyncEcho: async (arg) => {
          await new Promise((r) => setTimeout(r, 10));
          return `echo:${arg}`;
        },
        boom: () => {
          throw new Error('sensor fault');
        },
      },
      onConnected: (info) => {
        connectedInfo = info;
      },
    });

    await handle.ready();
    assert.equal(handle.connected, true);

    const ws = await server.waitForWSClient(0);
    assert.equal(ws.token, 'device_tok_99');

    const hello = await ws.waitForFrame((f) => f.type === 'device.hello');
    assert.equal(hello.type, 'device.hello');
    assert.deepEqual(hello.variables, { temp: 20.5, armed: false });
    assert.deepEqual(hello.functions, ['addTen', 'asyncEcho', 'boom']);
    assert.equal(hello.firmware_version, '2.1.0');

    // Connected frame
    ws.send({ type: 'connected', client_id: 'cli_1', device_id: 42 });
    await new Promise((r) => setTimeout(r, 20));
    assert.deepEqual(connectedInfo, { clientId: 'cli_1', deviceId: 42 });

    // Sync function.call round-trip
    ws.send({ type: 'function.call', call_id: 'c1', name: 'addTen', arg: '32' });
    const res1 = await ws.waitForFrame(
      (f) => f.type === 'function.result' && f.call_id === 'c1',
    );
    assert.equal(res1.type, 'function.result');
    assert.equal(res1.return_value, 42);
    assert.equal(res1.error, undefined);

    // Async function.call round-trip
    ws.send({
      type: 'function.call',
      call_id: 'c2',
      name: 'asyncEcho',
      arg: 'hello',
    });
    const res2 = await ws.waitForFrame(
      (f) => f.type === 'function.result' && f.call_id === 'c2',
    );
    assert.equal(res2.type, 'function.result');
    assert.equal(res2.return_value, 'echo:hello');

    // Thrown error function.call
    ws.send({ type: 'function.call', call_id: 'c3', name: 'boom', arg: '' });
    const res3 = await ws.waitForFrame(
      (f) => f.type === 'function.result' && f.call_id === 'c3',
    );
    assert.equal(res3.type, 'function.result');
    assert.equal(res3.error, 'sensor fault');

    // Unknown function.call
    ws.send({
      type: 'function.call',
      call_id: 'c4',
      name: 'missingFn',
      arg: '',
    });
    const res4 = await ws.waitForFrame(
      (f) => f.type === 'function.result' && f.call_id === 'c4',
    );
    assert.equal(res4.type, 'function.result');
    assert.match(res4.error ?? '', /Unknown function: missingFn/);

    // setVariable + publish + subscribe
    handle.setVariable('armed', true);
    const varFrame = await ws.waitForFrame((f) => f.type === 'variable.set');
    assert.equal(varFrame.type, 'variable.set');
    assert.equal(varFrame.key, 'armed');
    assert.equal(varFrame.value, true);

    handle.publish('board/alert', { level: 'high' }, { fleet: 'greenhouse' });
    const pubFrame = await ws.waitForFrame((f) => f.type === 'publish');
    assert.equal(pubFrame.type, 'publish');
    assert.equal(pubFrame.name, 'board/alert');
    assert.equal(pubFrame.data, '{"level":"high"}');
    assert.equal(pubFrame.fleet, 'greenhouse');

    const cmdEvents: DeviceEvent[] = [];
    const unsub = handle.subscribe('cmd/', (ev) => cmdEvents.push(ev));
    await ws.waitForFrame((f) => f.type === 'subscribe' && f.prefix === 'cmd/');
    ws.send({
      type: 'event',
      event: { ...server.sampleEvent, id: 401, name: 'cmd/reboot', data: 'now' },
    });
    await new Promise((r) => setTimeout(r, 25));
    assert.equal(cmdEvents.length, 1);
    assert.equal(cmdEvents[0]?.name, 'cmd/reboot');

    // Force reconnect and verify updated variables snapshot is sent in device.hello
    ws.destroy();
    const ws2 = await server.waitForWSClient(1);
    const hello2 = await ws2.waitForFrame((f) => f.type === 'device.hello');
    assert.equal(hello2.type, 'device.hello');
    assert.deepEqual(hello2.variables, { temp: 20.5, armed: true });

    unsub();
    handle.disconnect();
    assert.equal(handle.connected, false);
  });

  it('answers variable.get, acks publishes, syncs time and ledgers, and handles signal/command frames', async () => {
    server = await startMockServer();
    const os = new Atom({ baseUrl: server.baseUrl, token: 'device_tok_1' });
    let reads = 0;
    const signals: boolean[] = [];
    const commands: Array<[string, string]> = [];

    const handle = os.connectDevice({
      variables: {
        temp: () => {
          reads += 1;
          return 20 + reads;
        },
        label: 'desk',
      },
      variableTypes: { label: 'string' },
      system: { platform: 'virtual' },
      onSignal: (on) => signals.push(on),
      onCommand: (command, id) => {
        commands.push([command, id]);
        if (command === 'reset') return 'deferred';
        if (command === 'setup') throw new Error('no portal');
      },
    });
    await handle.ready();
    const ws = await server.waitForWSClient(0);

    const hello = await ws.waitForFrame((f) => f.type === 'device.hello');
    assert.equal(hello.type, 'device.hello');
    assert.deepEqual(hello.variables, { temp: 21, label: 'desk' });
    assert.deepEqual(hello.variable_types, { temp: 'int', label: 'string' });
    assert.deepEqual(hello.system, { platform: 'virtual' });

    ws.send({
      type: 'connected',
      client_id: 'c1',
      device_id: 1,
      server_time_ms: 1,
      keepalive_s: 40,
      limits: { max_event_data: 16384 },
    });
    ws.send({ type: 'variable.get', request_id: 'r7', key: 'temp' });
    const value = await ws.waitForFrame((f) => f.type === 'variable.value');
    assert.deepEqual(value, {
      type: 'variable.value',
      request_id: 'r7',
      key: 'temp',
      value: 22,
    });
    assert.equal(handle.keepaliveSeconds, 40);
    assert.equal(handle.limits?.max_event_data, 16384);

    ws.send({ type: 'variable.get', request_id: 'r8', key: 'nope' });
    const missing = await ws.waitForFrame(
      (f) => f.type === 'variable.value' && f.request_id === 'r8',
    );
    assert.equal(missing.type === 'variable.value' && missing.error, 'Unknown variable: nope');

    const acked = handle.publish('door', 'open', {
      ack: true,
      contentType: 'text/plain',
      ttl: 120,
    });
    const pub = await ws.waitForFrame((f) => f.type === 'publish');
    assert.equal(pub.type, 'publish');
    assert.equal(pub.content_type, 'text/plain');
    assert.equal(pub.ttl, 120);
    assert.ok(pub.ack_id);
    ws.send({ type: 'publish.ack', ack_id: pub.ack_id!, ok: true, event_id: 9 });
    assert.deepEqual(await acked, { ack_id: pub.ack_id, ok: true, event_id: 9 });

    const rejected = handle.publish('atom/x', '', { ack: true });
    const pub2 = await ws.waitForFrame((f) => f.type === 'publish' && f.name === 'atom/x');
    assert.equal(pub2.type, 'publish');
    ws.send({ type: 'publish.ack', ack_id: pub2.ack_id!, ok: false, error: 'reserved' });
    await assert.rejects(rejected, /reserved/);

    const time = handle.syncTime();
    const sync = await ws.waitForFrame((f) => f.type === 'time.sync');
    assert.equal(sync.type, 'time.sync');
    ws.send({ type: 'time', unix_ms: 1_800_000_000_000, request_id: sync.request_id });
    assert.equal(await time, 1_800_000_000_000);

    const ledger = handle.ledger('config');
    const synced: unknown[] = [];
    ledger.onSync((s) => synced.push(s.data));
    const got = ledger.get();
    await ws.waitForFrame((f) => f.type === 'ledger.get' && f.name === 'config');
    ws.send({ type: 'ledger.sync', name: 'config', scope: 'team', data: { a: 1 } });
    assert.deepEqual(await got, { a: 1 });
    assert.deepEqual(synced, [{ a: 1 }]);
    assert.deepEqual(ledger.data, { a: 1 });

    const set = ledger.set({ b: 2 }, { mode: 'merge' });
    const setFrame = await ws.waitForFrame((f) => f.type === 'ledger.set');
    assert.equal(setFrame.type, 'ledger.set');
    assert.equal(setFrame.set_mode, 'merge');
    ws.send({ type: 'ledger.ack', request_id: setFrame.request_id!, name: 'config', ok: true });
    await set;
    assert.deepEqual(ledger.data, { a: 1, b: 2 });

    ws.send({ type: 'device.signal', signal: true });
    ws.send({ type: 'device.command', command: 'vitals', command_id: 'k1' });
    const done = await ws.waitForFrame(
      (f) => f.type === 'device.command.result' && f.command_id === 'k1',
    );
    assert.deepEqual(done, {
      type: 'device.command.result',
      command_id: 'k1',
      command: 'vitals',
      status: 'done',
    });
    ws.send({ type: 'device.command', command: 'reset', command_id: 'k2' });
    const deferred = await ws.waitForFrame(
      (f) => f.type === 'device.command.result' && f.command_id === 'k2',
    );
    assert.equal(deferred.type === 'device.command.result' && deferred.status, 'deferred');
    ws.send({ type: 'device.command', command: 'setup', command_id: 'k3' });
    const failed = await ws.waitForFrame(
      (f) => f.type === 'device.command.result' && f.command_id === 'k3',
    );
    assert.equal(failed.type === 'device.command.result' && failed.status, 'failed');
    assert.equal(failed.type === 'device.command.result' && failed.error, 'no portal');
    handle.commandResult('k2', 'reset', 'done');
    const finished = await ws.waitForFrame(
      (f) => f.type === 'device.command.result' && f.command_id === 'k2' && f.status === 'done',
    );
    assert.equal(finished.type, 'device.command.result');
    assert.deepEqual(signals, [true]);
    assert.deepEqual(commands, [
      ['vitals', 'k1'],
      ['reset', 'k2'],
      ['setup', 'k3'],
    ]);

    handle.sendVitals({ system: { uptime: 5 } });
    const vitals = await ws.waitForFrame((f) => f.type === 'device.vitals');
    assert.deepEqual(vitals, { type: 'device.vitals', vitals: { system: { uptime: 5 } } });

    handle.keepAlive(60);
    await ws.waitForFrame((f) => f.type === 'keepalive' && f.seconds === 60);

    const pendingTime = assert.rejects(handle.syncTime(), /disconnected/);
    handle.goodbye('sleep', 300);
    const bye = await ws.waitForFrame((f) => f.type === 'device.goodbye');
    assert.deepEqual(bye, { type: 'device.goodbye', reason: 'sleep', sleep_seconds: 300 });
    await pendingTime;
    assert.equal(handle.connected, false);
  });

  it('matches connector.result to each invoke by request_id, even out of order', async () => {
    server = await startMockServer();
    const os = new Atom({ baseUrl: server.baseUrl, token: 'device_tok_1' });
    const handle = os.connectDevice({ reconnect: false });
    await handle.ready();
    const ws = await server.waitForWSClient(0);

    const scrape = handle.invoke('web.scrape', { url: 'https://example.com' }, { maxBytes: 512 });
    const generate = handle.invoke('ai.generate');
    const first = await ws.waitForFrame(
      (f) => f.type === 'connector.invoke' && f.operation === 'web.scrape',
    );
    const second = await ws.waitForFrame(
      (f) => f.type === 'connector.invoke' && f.operation === 'ai.generate',
    );
    assert.equal(first.type, 'connector.invoke');
    assert.equal(second.type, 'connector.invoke');
    if (first.type !== 'connector.invoke' || second.type !== 'connector.invoke') return;
    assert.notEqual(first.request_id, second.request_id);
    assert.deepEqual(first.args, { url: 'https://example.com' });
    assert.equal(first.max_bytes, 512);
    assert.deepEqual(second.args, {});
    assert.equal('max_bytes' in second, false);

    ws.send({
      type: 'connector.result',
      request_id: second.request_id,
      ok: true,
      status: 200,
      data: { text: 'hello' },
      truncated: false,
      error: '',
    });
    ws.send({
      type: 'connector.result',
      request_id: first.request_id,
      ok: false,
      status: 0,
      data: null,
      truncated: false,
      error: 'too many connector calls in flight',
    });

    assert.deepEqual(await generate, {
      ok: true,
      status: 200,
      data: { text: 'hello' },
      truncated: false,
      error: '',
    });
    assert.deepEqual(await scrape, {
      ok: false,
      status: 0,
      data: null,
      truncated: false,
      error: 'too many connector calls in flight',
    });

    const pending = assert.rejects(handle.invoke('ai.generate'), /disconnected/);
    await ws.waitForFrame(
      (f) =>
        f.type === 'connector.invoke' &&
        f.request_id !== first.request_id &&
        f.request_id !== second.request_id,
    );
    handle.disconnect();
    await pending;
  });
});

describe('Atom connector operations REST', () => {
  it('invokes an operation and throws AtomError when it is refused', async () => {
    server = await startMockServer();
    const os = new Atom({ baseUrl: server.baseUrl, token: 'app_token' });

    assert.deepEqual(await os.operations.invoke('ai.generate', { prompt: 'hi' }, { maxBytes: 256 }), {
      ok: true,
      status: 200,
      data: 'hi',
      truncated: false,
      error: '',
    });
    assert.deepEqual(server.requests.at(-1)?.body, { args: { prompt: 'hi' }, max_bytes: 256 });

    await assert.rejects(
      os.operations.invoke('web.scrape'),
      (err: unknown) => err instanceof AtomError && err.status === 403,
    );
    assert.deepEqual(server.requests.at(-1)?.body, { args: {} });
  });
});

describe('Atom Releases & OTA API', () => {
  it('supports releases CRUD, multipart upload, binaryUrl, and OTA deployments', async () => {
    server = await startMockServer();
    const os = new Atom({ baseUrl: server.baseUrl, token: 'admin_token' });

    const listed = await os.releases.list({
      fleet: 'greenhouse',
      platform: 'esp32-cyd',
    });
    assert.equal(listed.length, 1);
    assert.equal(listed[0]?.version, '1.2.0');
    const listReq = server.requests.at(-1)!;
    assert.equal(listReq.searchParams.get('fleet'), 'greenhouse');
    assert.equal(listReq.searchParams.get('platform'), 'esp32-cyd');

    const fetched = await os.releases.get(7);
    assert.equal(fetched.uid, 'rel_0123456789abcdef');

    const uploaded = await os.releases.upload({
      file: new Uint8Array([0xe9, 0x00, 0x01, 0x02]),
      filename: 'cyd-1.2.0.bin',
      version: '1.2.0',
      platform: 'esp32-cyd',
      fleet: 'greenhouse',
      notes: 'Added TFT RGB support',
    });
    assert.equal(uploaded.id, 7);
    const uploadReq = server.requests.at(-1)!;
    assert.equal(uploadReq.method, 'POST');
    assert.match(
      String(uploadReq.headers['content-type'] ?? ''),
      /^multipart\/form-data; boundary=/,
    );
    const rawMultipart = String(uploadReq.body ?? '');
    assert.match(rawMultipart, /name="version"[\s\S]*1\.2\.0/);
    assert.match(rawMultipart, /name="platform"[\s\S]*esp32-cyd/);
    assert.match(rawMultipart, /name="fleet"[\s\S]*greenhouse/);
    assert.match(rawMultipart, /name="notes"[\s\S]*Added TFT RGB support/);
    assert.match(rawMultipart, /filename="cyd-1\.2\.0\.bin"/);

    assert.equal(
      os.releases.binaryUrl(7),
      `${server.baseUrl}/api/v1/releases/7/binary`,
    );

    await os.releases.delete(7);
    assert.equal(server.requests.at(-1)?.method, 'DELETE');
    assert.equal(server.requests.at(-1)?.pathname, '/api/v1/releases/7');

    const allOta = await os.ota.list({ device_id: 1, release_id: 7, limit: 10 });
    assert.equal(allOta.length, 1);
    assert.equal(allOta[0]?.uid, 'ota_0123456789abcdef');
    const otaListReq = server.requests.at(-1)!;
    assert.equal(otaListReq.searchParams.get('device_id'), '1');
    assert.equal(otaListReq.searchParams.get('release_id'), '7');
    assert.equal(otaListReq.searchParams.get('limit'), '10');

    const devOta = await os.ota.forDevice(1);
    assert.equal(devOta.length, 1);

    const deployed = await os.ota.deployToDevice(1, 7);
    assert.equal(deployed.dispatched, true);
    assert.equal(deployed.deployment.release_id, 7);
    assert.deepEqual(server.requests.at(-1)?.body, { release_id: 7 });

    const rollout = await os.ota.deployToFleet('greenhouse', 7, {
      online_only: true,
    });
    assert.equal(rollout.dispatched_count, 1);
    assert.equal(rollout.deployments.length, 1);
    assert.deepEqual(server.requests.at(-1)?.body, {
      release_id: 7,
      online_only: true,
    });
  });

  it('delivers live WS ota.status frames via onOtaStatus and reconnects while subscribed', async () => {
    server = await startMockServer();
    const os = new Atom({
      baseUrl: server.baseUrl,
      token: 'ota_ws_tok',
      reconnectBaseDelayMs: 30,
      reconnectMaxDelayMs: 100,
      pingIntervalMs: 0,
    });

    const updates: OtaStatusEvent[] = [];
    const unsub = os.onOtaStatus((ev) => updates.push(ev));

    const ws1 = await server.waitForWSClient(0);
    ws1.send({
      type: 'ota.status',
      deployment_id: 21,
      device_id: 1,
      release_id: 7,
      status: 'downloading',
      progress: 45,
    });
    await new Promise((r) => setTimeout(r, 30));
    assert.equal(updates.length, 1);
    assert.deepEqual(updates[0], {
      deployment_id: 21,
      device_id: 1,
      release_id: 7,
      status: 'downloading',
      progress: 45,
    });

    // Drop socket and verify onOtaStatus alone keeps auto-reconnect active
    ws1.destroy();
    const ws2 = await server.waitForWSClient(1);
    ws2.send({
      type: 'ota.status',
      deployment_id: 21,
      device_id: 1,
      release_id: 7,
      status: 'failed',
      progress: 80,
      error: 'checksum mismatch',
    });
    await new Promise((r) => setTimeout(r, 30));
    assert.equal(updates.length, 2);
    assert.equal(updates[1]?.status, 'failed');
    assert.equal(updates[1]?.error, 'checksum mismatch');

    unsub();
    ws2.send({
      type: 'ota.status',
      deployment_id: 21,
      device_id: 1,
      release_id: 7,
      status: 'succeeded',
      progress: 100,
    });
    await new Promise((r) => setTimeout(r, 30));
    assert.equal(updates.length, 2);

    os.disconnect();
  });

  it('delivers device.update frames via onDeviceUpdate without inventing missing lists', async () => {
    server = await startMockServer();
    const os = new Atom({ baseUrl: server.baseUrl, token: 'tok', pingIntervalMs: 0 });

    const updates: DeviceUpdate[] = [];
    os.onDeviceUpdate((u) => updates.push(u));

    const ws = await server.waitForWSClient(0);
    ws.send({
      type: 'device.update',
      device_id: 4,
      variables: { porch_power: true },
      components: [{ name: 'porch', type: 'light', states: { power: 'porch_power' } }],
    });
    ws.send({ type: 'device.update', device_id: 4, variables: { porch_power: false } });
    await new Promise((r) => setTimeout(r, 30));

    assert.deepEqual(updates, [
      {
        device_id: 4,
        variables: { porch_power: true },
        components: [{ name: 'porch', type: 'light', states: { power: 'porch_power' } }],
      },
      { device_id: 4, variables: { porch_power: false } },
    ]);

    os.disconnect();
  });
});
