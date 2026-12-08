import { readdir } from 'node:fs/promises';
import { DeviceOS, type VirtualDeviceFunctionHandler } from '@diy-deviceos/sdk';
import { getFlag, getFlags } from '../args.js';
import type { CommandContext } from '../context.js';
import { parseTypedValue } from '../resolve.js';

const SERIAL_PORT_PATTERNS = [
  /^cu\.usbserial/i,
  /^cu\.usbmodem/i,
  /^cu\.SLAB_USBtoUART/i,
  /^cu\.wchusbserial/i,
  /^ttyUSB\d+$/,
  /^ttyACM\d+$/,
];

export async function listSerialPorts(): Promise<string[]> {
  try {
    const entries = await readdir('/dev');
    return entries
      .filter((name) => SERIAL_PORT_PATTERNS.some((re) => re.test(name)))
      .sort()
      .map((name) => `/dev/${name}`);
  } catch {
    return [];
  }
}

async function defaultSpawn(
  cmd: string[],
  opts?: { cwd?: string; inheritStdio?: boolean },
): Promise<{ exitCode: number; stdout: string; stderr: string }> {
  const proc = Bun.spawn(cmd, {
    cwd: opts?.cwd,
    stdout: opts?.inheritStdio ? 'inherit' : 'pipe',
    stderr: opts?.inheritStdio ? 'inherit' : 'pipe',
  });
  const [stdout, stderr, exitCode] = await Promise.all([
    opts?.inheritStdio || !proc.stdout
      ? Promise.resolve('')
      : new Response(proc.stdout).text(),
    opts?.inheritStdio || !proc.stderr
      ? Promise.resolve('')
      : new Response(proc.stderr).text(),
    proc.exited,
  ]);
  return { exitCode, stdout, stderr };
}

function buildProvisionPythonScript(): string {
  return [
    'import os, sys, time, select, termios',
    'port = sys.argv[1]',
    'baud_int = int(sys.argv[2])',
    'cmds = sys.argv[3:]',
    'baud_const = getattr(termios, f"B{baud_int}", termios.B115200)',
    'fd = os.open(port, os.O_RDWR | os.O_NOCTTY | os.O_NONBLOCK)',
    'try:',
    '    attrs = termios.tcgetattr(fd)',
    '    attrs[0] = 0',
    '    attrs[1] = 0',
    '    attrs[2] = termios.CS8 | termios.CREAD | termios.CLOCAL',
    '    attrs[3] = 0',
    '    attrs[4] = baud_const',
    '    attrs[5] = baud_const',
    '    termios.tcsetattr(fd, termios.TCSANOW, attrs)',
    '    time.sleep(0.25)',
    '    for cmd in cmds:',
    '        os.write(fd, (cmd + "\\r\\n").encode("utf-8"))',
    '        time.sleep(0.3)',
    '    deadline = time.time() + 1.0',
    '    out = bytearray()',
    '    while time.time() < deadline:',
    '        r, _, _ = select.select([fd], [], [], 0.15)',
    '        if r:',
    '            chunk = os.read(fd, 4096)',
    '            if not chunk:',
    '                break',
    '            out.extend(chunk)',
    '    sys.stdout.write(out.decode("utf-8", errors="replace"))',
    'finally:',
    '    os.close(fd)',
  ].join('\n');
}

export async function runSerialCommand(ctx: CommandContext): Promise<number> {
  const sub = ctx.args.positionals[1];
  const s = ctx.style;
  const listPorts = ctx.listSerialPortsImpl ?? listSerialPorts;
  const spawnFn = ctx.spawnImpl ?? defaultSpawn;

  if (sub === 'list' || sub === 'ls' || !sub) {
    const ports = await listPorts();
    if (ctx.json) {
      ctx.printJson({ ports });
      return 0;
    }
    if (ports.length === 0) {
      ctx.stdout(`${s.dim('No USB serial ports detected.')}\n`);
      return 0;
    }
    for (const p of ports) {
      ctx.stdout(`${s.cyan(p)}\n`);
    }
    return 0;
  }

  if (sub === 'provision') {
    const port = getFlag(ctx.args, 'port');
    if (!port) {
      throw new Error(
        'Usage: atom serial provision --port <port> [--ssid <ssid>] [--pass <pass>] [--url <url>] [--token <tok>] [--baud 115200]',
      );
    }

    const ssid = getFlag(ctx.args, 'ssid');
    const pass = getFlag(ctx.args, 'pass', 'password') ?? '';
    const url = getFlag(ctx.args, 'url');
    const token = getFlag(ctx.args, 'token');
    const baud = getFlag(ctx.args, 'baud') ?? '115200';

    const commands: string[] = [];
    if (ssid) {
      commands.push(`wifi set ${ssid} ${pass}`.trimEnd());
    }
    if (url || token) {
      const effectiveUrl = (url ?? ctx.config.url).replace(/\/+$/, '');
      if (!token) {
        throw new Error(
          'When provisioning cloud settings, both --url and --token are required (or pass --token to use configured URL).',
        );
      }
      commands.push(`cloud set ${effectiveUrl} ${token}`);
    }
    if (commands.length === 0) {
      throw new Error(
        'Nothing to provision. Provide --ssid [--pass] and/or --url --token.',
      );
    }
    commands.push('status');

    const pyScript = buildProvisionPythonScript();
    const res = await spawnFn(['python3', '-c', pyScript, port, baud, ...commands]);
    if (res.exitCode !== 0) {
      throw new Error(
        `Serial provision failed on ${port} (exit ${res.exitCode}): ${res.stderr.trim() || 'unknown error'}`,
      );
    }

    if (ctx.json) {
      ctx.printJson({
        provisioned: true,
        port,
        baud: Number(baud),
        commands_sent: commands.map((c) =>
          c.startsWith('cloud set ')
            ? 'cloud set <url> <redacted>'
            : c.startsWith('wifi set ')
              ? `wifi set ${ssid} <redacted>`
              : c,
        ),
        output: res.stdout,
      });
      return 0;
    }

    ctx.stdout(
      `${s.green('✓')} Provisioned device on ${s.cyan(port)} @ ${baud} baud\n`,
    );
    if (res.stdout.trim()) {
      ctx.stdout(`${s.dim(res.stdout.trim())}\n`);
    }
    return 0;
  }

  if (sub === 'monitor') {
    let port = getFlag(ctx.args, 'port');
    const baud = getFlag(ctx.args, 'baud') ?? '115200';
    if (!port) {
      const ports = await listPorts();
      if (ports.length === 0) {
        throw new Error(
          'No USB serial port found. Connect a device or specify --port <port>.',
        );
      }
      port = ports[0]!;
    }

    const pioCheck = await spawnFn(['which', 'pio']);
    const cmd =
      pioCheck.exitCode === 0
        ? ['pio', 'device', 'monitor', '--port', port, '--baud', baud]
        : ['screen', port, baud];

    if (ctx.json) {
      ctx.printJson({ port, baud: Number(baud), command: cmd });
    } else {
      ctx.stderr(
        `${s.dim(`Opening serial monitor on ${port} @ ${baud} via ${cmd[0]}...`)}\n`,
      );
    }

    const res = await spawnFn(cmd, { inheritStdio: !ctx.json });
    return res.exitCode;
  }

  throw new Error(
    `Unknown serial subcommand "${sub}". Use: list, provision, monitor.`,
  );
}

function parseKeyValuePairs(items: string[]): Array<[string, string]> {
  const out: Array<[string, string]> = [];
  for (const item of items) {
    const eq = item.indexOf('=');
    if (eq <= 0) {
      throw new Error(`Invalid key=value pair: "${item}"`);
    }
    out.push([item.slice(0, eq), item.slice(eq + 1)]);
  }
  return out;
}

export async function runVirtualDeviceCommand(
  ctx: CommandContext,
): Promise<number> {
  const token = getFlag(ctx.args, 'token') ?? ctx.config.token;
  if (!token) {
    throw new Error(
      'Usage: atom virtual-device --token <device-token> [--var k=v] [--fn name=returnVal] [--firmware 1.0.0]',
    );
  }

  const firmwareVersion =
    getFlag(ctx.args, 'firmware', 'firmware-version') ?? 'cli-virtual-0.1.0';
  const rawVars = getFlags(ctx.args, 'var');
  const rawFns = getFlags(ctx.args, 'fn');

  const variables: Record<string, unknown> = {};
  for (const [k, v] of parseKeyValuePairs(rawVars)) {
    variables[k] = parseTypedValue(v);
  }

  const s = ctx.style;
  const functions: Record<string, VirtualDeviceFunctionHandler> = {};
  for (const [name, retSpec] of parseKeyValuePairs(rawFns)) {
    const parsedRet = retSpec === '$arg' ? null : parseTypedValue(retSpec);
    functions[name] = (arg: string) => {
      const value = retSpec === '$arg' ? arg : parsedRet;
      if (ctx.json) {
        ctx.stdout(
          `${JSON.stringify({ type: 'function.call', name, arg, return_value: value })}\n`,
        );
      } else {
        ctx.stdout(
          `${s.cyan('fn')} ${s.bold(name)}(${JSON.stringify(arg)}) => ${JSON.stringify(value)}\n`,
        );
      }
      return value;
    };
  }

  const client = new DeviceOS({
    baseUrl: ctx.config.url,
    token,
    ...(ctx.fetchImpl ? { fetchImpl: ctx.fetchImpl } : {}),
    ...(ctx.WebSocketImpl ? { WebSocketImpl: ctx.WebSocketImpl } : {}),
  });

  const handle = client.connectDevice({
    firmwareVersion,
    variables,
    functions,
    onConnected: (info) => {
      if (ctx.json) {
        ctx.stdout(`${JSON.stringify({ type: 'connected', ...info })}\n`);
      } else {
        ctx.stdout(
          `${s.green('●')} Virtual device connected (client=${info.clientId}${info.deviceId ? `, device_id=${info.deviceId}` : ''}, fw=${firmwareVersion})\n`,
        );
      }
    },
    onSignal: (on) => {
      if (ctx.json) {
        ctx.stdout(`${JSON.stringify({ type: 'device.signal', signal: on })}\n`);
      } else {
        ctx.stdout(`${s.magenta('signal')} ${on ? 'on' : 'off'}\n`);
      }
    },
    onCommand: (command, commandId) => {
      if (ctx.json) {
        ctx.stdout(
          `${JSON.stringify({ type: 'device.command', command, command_id: commandId })}\n`,
        );
      } else {
        ctx.stdout(`${s.magenta('command')} ${s.bold(command)}\n`);
      }
      if (command === 'vitals') {
        const memory = process.memoryUsage();
        handle.sendVitals({
          system: {
            uptime: Math.round(process.uptime()),
            memory: {
              total: memory.heapTotal,
              used: memory.heapUsed,
              free: memory.heapTotal - memory.heapUsed,
            },
          },
        });
        return 'done';
      }
      return { status: 'unsupported', error: 'a virtual device cannot run this command' };
    },
    onDisconnected: () => {
      if (!ctx.json) {
        ctx.stderr(`${s.yellow('○')} Virtual device disconnected\n`);
      }
    },
    onError: (err) => {
      if (!ctx.json) {
        ctx.stderr(`${s.red('!')} ${err.message}\n`);
      }
    },
  });

  if (!ctx.json) {
    ctx.stderr(
      `${s.dim(`Connecting virtual device to ${ctx.config.url} (${Object.keys(variables).length} vars, ${Object.keys(functions).length} fns) — press Ctrl+C to stop`)}\n`,
    );
  }

  await handle.ready();

  const controller = new AbortController();
  const onSigInt = (): void => controller.abort();
  const onExternalAbort = (): void => controller.abort();

  if (ctx.signal) {
    if (ctx.signal.aborted) controller.abort();
    else ctx.signal.addEventListener('abort', onExternalAbort, { once: true });
  }
  process.once('SIGINT', onSigInt);

  try {
    await new Promise<void>((resolve) => {
      if (controller.signal.aborted) {
        resolve();
        return;
      }
      controller.signal.addEventListener('abort', () => resolve(), {
        once: true,
      });
    });
  } finally {
    process.off('SIGINT', onSigInt);
    ctx.signal?.removeEventListener('abort', onExternalAbort);
    handle.disconnect();
  }

  return 0;
}
