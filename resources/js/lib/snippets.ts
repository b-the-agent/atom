const boards: Record<string, { platform: string; board: string; extra: string[] }> = {
    esp32: { platform: 'espressif32', board: 'esp32dev', extra: ['board_build.partitions = min_spiffs.csv'] },
    'esp32-cyd': { platform: 'espressif32', board: 'esp32dev', extra: ['board_build.partitions = min_spiffs.csv'] },
    'esp32-s3': {
        platform: 'espressif32',
        board: 'esp32-s3-devkitc-1',
        extra: ['board_build.partitions = min_spiffs.csv'],
    },
    esp8266: { platform: 'espressif8266', board: 'nodemcuv2', extra: ['board_build.filesystem = littlefs'] },
};

export function platformioIni(platform: string, firmwareVersion: string): string {
    const target = boards[platform] ?? boards.esp32;

    return `[env:${target.board}]
platform = ${target.platform}
board = ${target.board}
framework = arduino
${target.extra.join('\n')}
monitor_speed = 115200
lib_deps =
\t; Path to firmware/sdk in your diy-deviceos checkout
\tsymlink://../diy-deviceos/firmware/sdk
\tbblanchon/ArduinoJson@^7
\tlinks2004/WebSockets@^2.6.1
build_flags =
\t-DFIRMWARE_VERSION=\\"${firmwareVersion}\\"`;
}

type FirmwareOptions = {
    serverUrl: string;
    token?: string;
    variables?: Record<string, unknown>;
    functions?: string[];
};

function cppVariable(key: string, value: unknown): string {
    const name = key.replace(/\W/g, '_');
    if (typeof value === 'boolean') {
        return `bool ${name} = ${value};`;
    }
    if (typeof value === 'number') {
        return Number.isInteger(value) ? `int ${name} = ${value};` : `float ${name} = ${value};`;
    }
    return `String ${name} = ${JSON.stringify(typeof value === 'string' ? value : JSON.stringify(value))};`;
}

export function firmwareMain({ serverUrl, token, variables = {}, functions = [] }: FirmwareOptions): string {
    const vars = Object.keys(variables).length > 0 ? variables : { status: 'ready' };
    const fns = functions.length > 0 ? functions : ['ping'];

    const globals = Object.entries(vars)
        .map(([key, value]) => cppVariable(key, value))
        .join('\n');
    const bindings = Object.keys(vars)
        .map((key) => `  device.variable(${JSON.stringify(key)}, &${key.replace(/\W/g, '_')});`)
        .join('\n');
    const handlers = fns
        .map(
            (fn) => `  device.function(${JSON.stringify(fn)}, [](const String& arg) -> int {
    Serial.println("${fn}(" + arg + ")");
    return 1;
  });`,
        )
        .join('\n');
    const tokenLine = token
        ? `  opts.defaultDeviceToken = "${token}";`
        : `  // Provision the device token over USB: atom serial provision --token <device-token>`;

    return `#include <Arduino.h>
#include <DeviceOS.h>

DeviceOS device;
// The status LED. Set the pin (and pixel index) of your NeoPixel, or use StatusMonoLed(pin) for a single-color LED.
StatusNeoPixel statusLed(48);
${globals}

void setup() {
  Serial.begin(115200);

${bindings}
${handlers}

  DeviceOSOptions opts;
  opts.firmwareVersion = FIRMWARE_VERSION;
  opts.defaultServerUrl = "${serverUrl}";
${tokenLine}
  // Wi-Fi: join the DeviceOS-Setup-XXXX portal on first boot, or set opts.defaultWifiSsid / defaultWifiPass.
  device.begin(statusLed, opts);
}

void loop() {
  device.loop();
}`;
}
