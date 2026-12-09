import wasmUrl from '../../../uipreview/atom-ui.wasm?url';

// The firmware's screen renderer, compiled to WebAssembly: the console draws a device's screen
// with the same code as the device, so the preview matches it pixel for pixel.

export type ScreenInfo = { width: number; height: number; depth: number; touch: boolean; keys: boolean; kind: string };

export type DeviceScreen = {
    id: number;
    device_id: number;
    display: string;
    info: ScreenInfo;
    spec: unknown;
    revision: number;
    device_revision: number;
    pinned: boolean;
    error: string;
    updated_at: string;
};

export type Inspection = {
    revision: number;
    boxes: Record<string, [number, number, number, number]>;
    warnings: string[];
};

type Exports = {
    memory: WebAssembly.Memory;
    _initialize: () => void;
    atom_alloc: (n: number) => number;
    atom_free: (p: number) => void;
    atom_ui_create: (p: number, n: number) => number;
    atom_ui_load: (p: number, n: number) => number;
    atom_ui_values: (p: number, n: number) => void;
    atom_ui_frame: (now: number) => void;
    atom_ui_touch: (x: number, y: number, down: number, now: number) => void;
    atom_ui_key: (k: number) => void;
    atom_ui_receive: (p: number, n: number) => number;
    atom_ui_pixels: () => number;
    atom_ui_sent: () => number;
    atom_ui_inspect: () => number;
    atom_ui_error: () => number;
};

let compiled: Promise<WebAssembly.Module> | null = null;

// The renderer writes nothing to files; these satisfy the C library's imports.
const wasi = {
    fd_close: () => 0,
    fd_seek: () => 0,
    fd_write: () => 0,
};

export class ScreenRenderer {
    private constructor(
        private wasm: Exports,
        readonly info: ScreenInfo,
    ) {}

    // Each renderer has its own instance, since the module holds one screen at a time.
    static async create(info: ScreenInfo, display: string): Promise<ScreenRenderer> {
        compiled ??= WebAssembly.compileStreaming(fetch(wasmUrl));
        const instance = await WebAssembly.instantiate(await compiled, { wasi_snapshot_preview1: wasi });
        const wasm = instance.exports as unknown as Exports;
        wasm._initialize();
        const renderer = new ScreenRenderer(wasm, info);
        if (renderer.call('atom_ui_create', JSON.stringify({ ...info, id: display })) !== 0) {
            throw new Error(`a ${info.width}×${info.height} display cannot be drawn`);
        }
        return renderer;
    }

    // Shows spec, or returns why the renderer refused it.
    load(spec: unknown): string | null {
        return this.call('atom_ui_load', JSON.stringify(spec)) === 0 ? null : this.text(this.wasm.atom_ui_error());
    }

    values(values: Record<string, unknown>): void {
        this.call('atom_ui_values', JSON.stringify(values));
    }

    frame(now: number): void {
        this.wasm.atom_ui_frame(now >>> 0);
    }

    touch(x: number, y: number, down: boolean, now: number): void {
        this.wasm.atom_ui_touch(Math.round(x), Math.round(y), down ? 1 : 0, now >>> 0);
    }

    key(k: 'next' | 'previous' | 'select' | 'back'): void {
        this.wasm.atom_ui_key(['next', 'previous', 'select', 'back'].indexOf(k));
    }

    // Frames the screen would have sent Atom, such as ui.event and ui.state, since the last call.
    sent(): Record<string, unknown>[] {
        return JSON.parse(this.text(this.wasm.atom_ui_sent()) || '[]');
    }

    inspect(): Inspection {
        return JSON.parse(this.text(this.wasm.atom_ui_inspect()) || '{}');
    }

    // Writes the RGB565 framebuffer into image, which must match the display's size.
    paint(image: ImageData): void {
        const { width, height } = this.info;
        const px = new Uint16Array(this.wasm.memory.buffer, this.wasm.atom_ui_pixels(), width * height);
        const out = image.data;
        for (let i = 0, o = 0; i < px.length; i++, o += 4) {
            const c = px[i];
            out[o] = (((c >> 11) & 0x1f) * 255) / 31;
            out[o + 1] = (((c >> 5) & 0x3f) * 255) / 63;
            out[o + 2] = ((c & 0x1f) * 255) / 31;
            out[o + 3] = 255;
        }
    }

    private call(name: 'atom_ui_create' | 'atom_ui_load' | 'atom_ui_values', text: string): number {
        const bytes = new TextEncoder().encode(text);
        const ptr = this.wasm.atom_alloc(bytes.length);
        new Uint8Array(this.wasm.memory.buffer, ptr, bytes.length).set(bytes);
        try {
            return this.wasm[name](ptr, bytes.length) ?? 0;
        } finally {
            this.wasm.atom_free(ptr);
        }
    }

    private text(ptr: number): string {
        const mem = new Uint8Array(this.wasm.memory.buffer);
        let end = ptr;
        while (mem[end] !== 0) end++;
        return new TextDecoder().decode(mem.subarray(ptr, end));
    }
}
