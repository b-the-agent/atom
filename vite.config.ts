import inertia from '@inertiajs/vite';
import { svelte } from '@sveltejs/vite-plugin-svelte';
import tailwindcss from '@tailwindcss/vite';
import laravel from 'laravel-vite-plugin';
import { defineConfig, lazyPlugins } from 'vite-plus';

export default defineConfig({
    lint: {
        ignorePatterns: ['public/**', 'bootstrap/ssr/**', 'storage/**', 'packages/**', 'observe/**'],
        options: { denyWarnings: true, typeAware: true, typeCheck: true },
    },
    fmt: {
        printWidth: 120,
        tabWidth: 4,
        singleQuote: true,
        ignorePatterns: ['**/*.md', 'resources/views/**', '**/*.svelte', 'observe/**'],
    },
    plugins: lazyPlugins(() => [
        laravel({
            input: ['resources/css/app.css', 'resources/js/app.ts'],
            refresh: false,
            detectTls: false,
        }),
        inertia(),
        svelte(),
        tailwindcss(),
    ]),
    server: {
        host: 'localhost',
        watch: { ignored: ['**/storage/**'] },
        // Amp orb portals serve one origin, so Vite fronts the app and forwards every non-Vite path to Go.
        ...(process.env.DEV_BACKEND_URL && {
            origin: process.env.PUBLIC_URL,
            hmr: { clientPort: 443, path: '/@vite/hmr' },
            proxy: {
                '^/(?!@vite/|@id/|@fs/|resources/|node_modules/|uipreview/)': {
                    target: process.env.DEV_BACKEND_URL,
                    ws: true,
                    xfwd: true,
                },
            },
        }),
    },
});
