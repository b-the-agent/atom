import '../css/app.css';
import { createInertiaApp, http } from '@inertiajs/svelte';
import { currentTeamId } from '@/lib/session';

// Tells the server which team this page shows, so it can refuse a tab left on another team.
http.onRequest((config) => {
    const teamId = currentTeamId();
    if (teamId !== null) {
        config.headers = { ...config.headers, 'X-Team-ID': String(teamId) };
    }

    return config;
});

void createInertiaApp({
    progress: {
        color: '#f5f5f5',
    },
});
