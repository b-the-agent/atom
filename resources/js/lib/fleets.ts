import type { Fleet } from '@/types/atom';

export function fleetHref(name: string): string {
    return `/fleets/${encodeURIComponent(name)}`;
}

/** How many of the fleet's devices its released firmware applies to: all but development and locked devices. */
export function releasedCount(fleet: Fleet): number {
    return fleet.device_count - fleet.development_count - fleet.locked_count;
}
