import { usePage } from '@inertiajs/react';
export function useDefaults() {
    return usePage<{
        defaults: {
            username: string;
            port: string;
            keyPath: string;
            php: string;
            folder: string;
        };
    }>().props.defaults;
}
