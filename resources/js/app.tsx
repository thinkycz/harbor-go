import '../css/app.css';
import { createInertiaApp } from '@inertiajs/react';

if (typeof window !== 'undefined') {
    const saved = localStorage.getItem('theme');
    document.documentElement.dataset.theme =
        saved === 'dark' || saved === 'light'
            ? saved
            : window.matchMedia('(prefers-color-scheme: dark)').matches
              ? 'dark'
              : 'light';
}

void createInertiaApp({
    serverHead: true,
    progress: {
        color: '#0f172a',
    },
});
