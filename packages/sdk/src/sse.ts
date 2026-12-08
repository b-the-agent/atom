import { DeviceOSError } from './errors.js';
import type {
  DeviceEvent,
  EventHandler,
  SSEOptions,
  SSEStreamHandle,
} from './types.js';

export function startSSEStream(
  url: string,
  token: string,
  fetchImpl: typeof fetch,
  handler: EventHandler,
  opts: SSEOptions = {},
  fallbackOnError?: (error: Error) => void,
): SSEStreamHandle {
  const controller = new AbortController();

  const onExternalAbort = (): void => {
    controller.abort(opts.signal?.reason);
  };

  if (opts.signal) {
    if (opts.signal.aborted) {
      controller.abort(opts.signal.reason);
    } else {
      opts.signal.addEventListener('abort', onExternalAbort, { once: true });
    }
  }

  const reportError = opts.onError ?? fallbackOnError;

  const done = (async (): Promise<void> => {
    try {
      const response = await fetchImpl(url, {
        method: 'GET',
        headers: {
          Accept: 'text/event-stream',
          Authorization: `Bearer ${token}`,
          'Cache-Control': 'no-cache',
        },
        signal: controller.signal,
      });

      if (!response.ok) {
        let body: unknown;
        const text = await response.text().catch(() => '');
        try {
          body = text ? JSON.parse(text) : undefined;
        } catch {
          body = text || undefined;
        }
        const message =
          (typeof body === 'object' &&
          body !== null &&
          'error' in body &&
          typeof (body as { error: unknown }).error === 'string'
            ? (body as { error: string }).error
            : undefined) ||
          (typeof body === 'object' &&
          body !== null &&
          'message' in body &&
          typeof (body as { message: unknown }).message === 'string'
            ? (body as { message: string }).message
            : undefined) ||
          `SSE request failed with status ${response.status}`;

        throw new DeviceOSError(message, response.status, body);
      }

      opts.onOpen?.();

      if (!response.body) {
        return;
      }

      const reader = response.body.getReader();
      const decoder = new TextDecoder();

      let buffer = '';
      let eventType = '';
      let dataLines: string[] = [];

      const dispatchEvent = (): void => {
        if (dataLines.length === 0) {
          eventType = '';
          return;
        }

        const rawData = dataLines.join('\n');
        const currentEvent = eventType || 'message';
        eventType = '';
        dataLines = [];

        if (currentEvent !== 'device-event' && currentEvent !== 'message') {
          return;
        }

        try {
          const parsed = JSON.parse(rawData) as DeviceEvent;
          handler(parsed);
        } catch (err) {
          const parseErr =
            err instanceof Error
              ? err
              : new Error(`Failed to parse SSE payload: ${String(err)}`);
          reportError?.(parseErr);
        }
      };

      const processLine = (line: string): void => {
        if (line === '') {
          dispatchEvent();
          return;
        }
        if (line.startsWith(':')) {
          return;
        }
        const colonIdx = line.indexOf(':');
        const field = colonIdx === -1 ? line : line.slice(0, colonIdx);
        let value = colonIdx === -1 ? '' : line.slice(colonIdx + 1);
        if (value.startsWith(' ')) {
          value = value.slice(1);
        }

        if (field === 'event') {
          eventType = value;
        } else if (field === 'data') {
          dataLines.push(value);
        }
      };

      try {
        while (true) {
          const { value, done: streamDone } = await reader.read();
          if (streamDone) {
            break;
          }
          buffer += decoder.decode(value, { stream: true });

          let lineEnd = -1;
          while (true) {
            const lf = buffer.indexOf('\n');
            const cr = buffer.indexOf('\r');
            if (lf === -1 && cr === -1) {
              break;
            }
            if (cr !== -1 && (lf === -1 || cr < lf)) {
              if (cr === buffer.length - 1) {
                // Wait for next chunk in case this \r is followed by \n
                break;
              }
              lineEnd = cr;
              const line = buffer.slice(0, lineEnd);
              buffer =
                buffer[cr + 1] === '\n'
                  ? buffer.slice(cr + 2)
                  : buffer.slice(cr + 1);
              processLine(line);
            } else {
              lineEnd = lf;
              const line = buffer.slice(0, lineEnd);
              buffer = buffer.slice(lineEnd + 1);
              processLine(line);
            }
          }
        }

        buffer += decoder.decode();
        if (buffer.length > 0) {
          for (const line of buffer.split(/\r\n|\n|\r/)) {
            processLine(line);
          }
        }
        dispatchEvent();
      } finally {
        reader.releaseLock();
      }
    } catch (err) {
      if (controller.signal.aborted) {
        return;
      }
      const error = err instanceof Error ? err : new Error(String(err));
      if (reportError) {
        reportError(error);
        return;
      }
      throw error;
    } finally {
      opts.signal?.removeEventListener('abort', onExternalAbort);
    }
  })();

  const close = (): void => {
    controller.abort();
  };

  return {
    controller,
    done,
    close,
    abort: close,
  };
}
