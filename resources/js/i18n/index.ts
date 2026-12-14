import { usePage } from '@inertiajs/react';
import cs from './cs.json';
import en from './en.json';
import sk from './sk.json';

const messages = { en, cs, sk };
type Locale = keyof typeof messages;
export function useHarbor() {
    const { props } = usePage<{ app: { name: string; locale: Locale } }>();
    return { app: props.app, t: (key: keyof typeof en) => messages[props.app.locale]?.[key] ?? en[key] };
}
