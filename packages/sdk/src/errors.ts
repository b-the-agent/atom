export class DeviceOSError extends Error {
  readonly status: number;
  readonly body: unknown;
  readonly code?: string;

  constructor(message: string, status: number, body?: unknown, code?: string) {
    super(message);
    this.name = 'DeviceOSError';
    this.status = status;
    this.body = body;
    this.code = code;
    Object.setPrototypeOf(this, new.target.prototype);
  }
}
