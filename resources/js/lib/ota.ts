import type { OtaDeployment, OtaStatus, OtaStatusFrame } from '@/types/deviceos';

export function isOtaActive(status: OtaStatus): boolean {
    return status === 'pending' || status === 'downloading' || status === 'flashing' || status === 'rebooting';
}

export function otaLabel(status: OtaStatus): string {
    return status.charAt(0).toUpperCase() + status.slice(1);
}

export function applyOtaFrame(deployments: OtaDeployment[], frame: OtaStatusFrame, limit: number): OtaDeployment[] {
    const now = new Date().toISOString();
    const isTerminal = frame.status === 'succeeded' || frame.status === 'failed';
    const existing = deployments.find((d) => d.id === frame.deployment_id);

    const next: OtaDeployment = existing
        ? {
              ...existing,
              status: frame.status,
              progress: frame.progress,
              error_message: frame.error ?? (frame.status === 'failed' ? existing.error_message : ''),
              started_at: existing.started_at ?? now,
              completed_at: isTerminal ? now : existing.completed_at,
              updated_at: now,
          }
        : {
              id: frame.deployment_id,
              uid: `ota-${frame.deployment_id}`,
              release_id: frame.release_id,
              device_id: frame.device_id,
              status: frame.status,
              progress: frame.progress,
              error_message: frame.error ?? '',
              started_at: now,
              completed_at: isTerminal ? now : null,
              created_at: now,
              updated_at: now,
          };

    return [next, ...deployments.filter((d) => d.id !== frame.deployment_id)].slice(0, limit);
}
