import type { ReactNode } from 'react';
import { Brand, FlashAlerts } from '../components/account-ui';
import PageHead from '../components/PageHead';

interface Props {
    title: string;
    subtitle: string;
    children: ReactNode;
}

export default function AuthLayout({ title, subtitle, children }: Props) {
    return (
        <main className="flex min-h-svh items-center justify-center bg-surface-bg p-6 antialiased md:p-10">
            <PageHead title={title} />
            <div className="w-full max-w-md space-y-6 rounded-2xl border border-outline-glass bg-white p-8 shadow-xl md:p-10">
                <header className="flex flex-col items-center gap-4 text-center">
                    <Brand href="/login" />
                    <div className="mt-2 space-y-1.5">
                        <h1 className="font-heading text-lg leading-tight font-black">{title}</h1>
                        <p className="text-xs leading-relaxed text-on-surface-variant">{subtitle}</p>
                    </div>
                </header>
                <FlashAlerts />
                {children}
            </div>
        </main>
    );
}
