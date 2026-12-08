import type { Device, DeviceOS } from '@diy-deviceos/sdk';

/**
 * Resolve a device reference by numeric ID, uid, or exact name.
 */
export async function resolveDevice(
  client: DeviceOS,
  ref: string,
): Promise<Device> {
  const trimmed = ref.trim();
  if (!trimmed) {
    throw new Error('Device reference cannot be empty.');
  }

  // If purely numeric, try direct lookup first
  if (/^\d+$/.test(trimmed)) {
    try {
      return await client.devices.get(Number(trimmed));
    } catch {
      // Fall through to list scan (in case a device is named with digits)
    }
  }

  const all = await client.devices.list();
  const byUid = all.find((d) => d.uid === trimmed);
  if (byUid) return byUid;

  const byName = all.find((d) => d.name === trimmed);
  if (byName) return byName;

  const byId = all.find((d) => String(d.id) === trimmed);
  if (byId) return byId;

  throw new Error(
    `Device "${trimmed}" not found (searched by id, uid, and exact name).`,
  );
}

/**
 * Parse a CLI string value into a typed JS primitive or JSON object/array.
 */
export function parseTypedValue(raw: string): unknown {
  if (raw === 'true') return true;
  if (raw === 'false') return false;
  if (raw === 'null') return null;
  if (raw !== '' && !Number.isNaN(Number(raw)) && /^-?\d+(\.\d+)?$/.test(raw)) {
    return Number(raw);
  }
  if (
    (raw.startsWith('{') && raw.endsWith('}')) ||
    (raw.startsWith('[') && raw.endsWith(']'))
  ) {
    try {
      return JSON.parse(raw);
    } catch {
      return raw;
    }
  }
  return raw;
}
