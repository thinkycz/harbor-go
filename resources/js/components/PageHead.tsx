import { Head } from '@inertiajs/react';
import { useEffect } from 'react';
import { useAccountPage } from '../i18n';

export default function PageHead({ title }: { title: string }) {
    const { app } = useAccountPage();

    useEffect(() => {
        document.documentElement.lang = app.locale;
    }, [app.locale]);

    return <Head title={`${title} · ${app.name}`} />;
}
