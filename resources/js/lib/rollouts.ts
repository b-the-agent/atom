import type { CheckResult, Rollout, RolloutStatus, RolloutWave, WaveMember, WaveStatus } from '@/types/atom';

// Matches the tones of components/Status.svelte, which a .ts module can't import types from.
type Tone = 'live' | 'idle' | 'busy' | 'warn' | 'danger';

// Green stays reserved for live devices, so a finished rollout, wave or check is a solid neutral dot.
export function rolloutTone(status: RolloutStatus): Tone {
    switch (status) {
        case 'waiting':
            return 'warn';
        case 'halted':
            return 'danger';
        case 'running':
            return 'busy';
        default:
            return 'idle';
    }
}

export function waveTone(status: WaveStatus): Tone {
    switch (status) {
        case 'waiting':
            return 'warn';
        case 'failed':
            return 'danger';
        case 'pending':
            return 'idle';
        default:
            return 'busy';
    }
}

export function checkTone(status: CheckResult['status']): Tone {
    if (status === 'failed') {
        return 'danger';
    }
    return status === 'pending' ? 'idle' : 'busy';
}

export function memberTone(status: WaveMember['status']): Tone {
    switch (status) {
        case 'failed':
            return 'danger';
        case 'staged':
            return 'warn';
        case 'pending':
        case 'not_offered':
            return 'idle';
        default:
            return 'busy';
    }
}

const memberLabels: Record<WaveMember['status'], string> = {
    pending: 'Offered',
    deferred: 'Deferred',
    downloading: 'Downloading',
    staged: 'Staged',
    flashing: 'Flashing',
    rebooting: 'Rebooting',
    succeeded: 'Installed',
    failed: 'Failed',
    already_installed: 'Already on this version',
    not_offered: 'Not offered',
};

export function memberLabel(status: WaveMember['status']): string {
    return memberLabels[status] ?? status;
}

export function statusLabel(status: string): string {
    return status.charAt(0).toUpperCase() + status.slice(1);
}

export function formatSoak(seconds: number): string {
    if (seconds <= 0) {
        return 'none';
    }
    if (seconds % 86400 === 0) {
        return `${seconds / 86400}d`;
    }
    if (seconds % 3600 === 0) {
        return `${seconds / 3600}h`;
    }
    if (seconds % 60 === 0) {
        return `${seconds / 60}m`;
    }
    return `${seconds}s`;
}

export function waveSelector(wave: RolloutWave): string {
    if (wave.rest) {
        return 'Rest of fleet';
    }
    if (wave.tag) {
        return `Tag ${wave.tag}`;
    }
    return (wave.devices ?? []).join(', ');
}

export function currentWave(rollout: Rollout): RolloutWave | undefined {
    return rollout.waves?.[Math.min(rollout.current_wave, (rollout.waves?.length ?? 1) - 1)];
}

export function isFinished(rollout: Rollout): boolean {
    return rollout.status === 'completed' || rollout.status === 'aborted';
}
