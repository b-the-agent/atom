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
\t; Path to firmware/sdk in your Atom checkout
\tsymlink://../atom/firmware/sdk
\tbblanchon/ArduinoJson@^7
\tlinks2004/WebSockets@^2.6.1
build_flags =
\t-DFIRMWARE_VERSION=\\"${firmwareVersion}\\"`;
}

const defaultServerUrl = 'https://atom.raygen.dev';

export function firmwareMain({ serverUrl, token }: { serverUrl: string; token?: string }): string {
    const options = [
        serverUrl !== defaultServerUrl && `  opts.defaultServerUrl = "${serverUrl}";`,
        token && `  opts.defaultDeviceToken = "${token}";`,
    ].filter(Boolean);
    const begin =
        options.length > 0
            ? `  AtomOptions opts;\n${options.join('\n')}\n  device.begin(statusLed, opts);`
            : `  device.begin(statusLed);`;

    return `#include <Arduino.h>
#include <Atom.h>

Atom device;
StatusNeoPixel statusLed(48);  // your status LED's pin

void setup() {
  Serial.begin(115200);
${begin}
}

void loop() {
  device.loop();
}`;
}
