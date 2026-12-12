import { usePage } from '@inertiajs/react';
import cs from './cs.json';
import en from './en.json';
import sk from './sk.json';

const messages = { en, cs, sk };
type Locale = keyof typeof messages;
export type Message = keyof typeof en;

export const languages: Record<Locale, string> = {
    en: 'English',
    cs: 'Čeština',
    sk: 'Slovenčina',
};

interface SharedProps {
    [key: string]: unknown;
    app: { name: string; locale: Locale; locales: Locale[] };
    auth: { user: { id: number; email: string; locale: Locale; email_verified_at: string | null } | null };
}

export function useAccountPage() {
    const { props, flash, url } = usePage<SharedProps>();
    const { app, auth } = props;

    return { app, user: auth.user, flash, url, t: (key: Message) => messages[app.locale]?.[key] ?? en[key] };
}

export function isMessage(value: unknown): value is Message {
    return typeof value === 'string' && Object.hasOwn(en, value);
}
