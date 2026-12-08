import type { Atom, Device, FirmwareRelease } from '@atom/sdk';

/**
 * Resolve a device reference by numeric ID, uid, or exact name.
 */
export async function resolveDevice(
  client: Atom,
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
 * Resolve a release reference by numeric ID, uid, or exact version. When a
 * version exists in several fleets, fleet picks one.
 */
export async function resolveRelease(
  client: Atom,
  ref: string,
  fleet?: string,
): Promise<FirmwareRelease> {
  const trimmed = ref.trim();
  if (!trimmed) {
    throw new Error('Release reference cannot be empty.');
  }

  const all = await client.releases.list();
  const byId = all.find((r) => String(r.id) === trimmed);
  if (byId) return byId;
  const byUid = all.find((r) => r.uid === trimmed);
  if (byUid) return byUid;

  let byVersion = all.filter((r) => r.version === trimmed);
  if (byVersion.length > 1 && fleet) {
    byVersion = byVersion.filter((r) => r.fleet === fleet);
  }
  if (byVersion.length === 1) return byVersion[0]!;
  if (byVersion.length > 1) {
    throw new Error(
      `Version "${trimmed}" matches releases ${byVersion.map((r) => `#${r.id} (${r.fleet}/${r.platform})`).join(', ')}; pass the release ID.`,
    );
  }

  throw new Error(
    `Release "${trimmed}" not found (searched by id, uid, and exact version).`,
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
