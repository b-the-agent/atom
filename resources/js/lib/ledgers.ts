import type { LedgerDirection, LedgerScope } from '@/types/deviceos';

export const scopeLabel: Record<LedgerScope, string> = {
    device: 'Device',
    fleet: 'Fleet',
    team: 'Team',
};

export const directionLabel: Record<LedgerDirection, string> = {
    cloud_to_device: 'Cloud to device',
    device_to_cloud: 'Device to cloud',
};
