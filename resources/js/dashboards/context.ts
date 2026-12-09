import { getContext, setContext } from 'svelte';
import type { DataSource } from './types';

const key = Symbol('atom-dashboard');

export function setDashboardSource(source: DataSource) {
    setContext(key, source);
}

/** The data source of the dashboard a component renders in. */
export function dashboardSource(): DataSource {
    const source = getContext<DataSource | undefined>(key);
    if (!source) {
        throw new Error('Dashboard components must render inside DashboardView.');
    }
    return source;
}
