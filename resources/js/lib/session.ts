import { page } from '@inertiajs/svelte';
import type { Auth } from '@/types/deviceos';

export function currentAuth(): Auth | undefined {
    return page.props.auth as Auth | undefined;
}

export function currentTeamId(): number | null {
    return currentAuth()?.team?.id ?? null;
}

export function xsrfToken(): string {
    if (typeof document === 'undefined') {
        return '';
    }

    const match = /(?:^|; )XSRF-TOKEN=([^;]*)/.exec(document.cookie);

    return match ? decodeURIComponent(match[1]) : '';
}
