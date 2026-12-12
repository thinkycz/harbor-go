import { Form, Link } from '@inertiajs/react';
import { Activity, LogOut, Settings } from 'lucide-react';
import type { ReactNode } from 'react';
import { Brand, FlashAlerts } from '../components/account-ui';
import PageHead from '../components/PageHead';
import { useAccountPage } from '../i18n';

const iconButton =
    'flex size-10 items-center justify-center rounded-lg text-on-surface-variant transition hover:bg-surface-container-low focus-visible:outline-2 focus-visible:outline-primary md:size-8';

function LogoutButton() {
    const { t } = useAccountPage();

    return (
        <Form action="/logout" method="post">
            {({ processing }) => (
                <button
                    type="submit"
                    title={t('logout')}
                    aria-label={t('logout')}
                    disabled={processing}
                    className={`${iconButton} cursor-pointer hover:bg-error-red/10 hover:text-error-red disabled:opacity-50`}
                >
                    <LogOut size={16} aria-hidden="true" />
                </button>
            )}
        </Form>
    );
}

export default function AccountLayout({ title, children }: { title: string; children: ReactNode }) {
    const { t, user, url } = useAccountPage();
    const path = url.split('?')[0];
    const accountLinks = [
        { href: '/dashboard', label: t('dashboard'), icon: Activity },
        { href: '/settings', label: t('settings'), icon: Settings },
    ];

    return (
        <>
            <PageHead title={title} />
            <a
                href="#main-content"
                className="sr-only focus:not-sr-only focus:absolute focus:top-4 focus:left-4 focus:z-50 focus:rounded-xl focus:bg-primary focus:px-4 focus:py-2 focus:text-xs focus:font-bold focus:text-white"
            >
                {t('skipToMain')}
            </a>
            <div className="min-h-svh bg-surface-bg antialiased md:flex">
                <aside className="sticky top-0 hidden h-svh w-64 shrink-0 flex-col border-r border-outline-glass bg-surface-container px-4 py-6 md:flex">
                    <div className="mb-8 px-2">
                        <Brand href="/dashboard" />
                    </div>
                    <nav className="flex-1 space-y-1.5" aria-label={t('overview')}>
                        {accountLinks.map(({ href, label, icon: Icon }) => (
                            <Link
                                key={href}
                                href={href}
                                aria-current={path === href ? 'page' : undefined}
                                className={`flex items-center gap-3 rounded-xl px-3 py-2 text-xs font-semibold transition ${path === href ? 'border-r-2 border-primary bg-surface-container-low text-primary' : 'text-on-surface-variant hover:bg-surface-container-low'}`}
                            >
                                <Icon size={16} aria-hidden="true" />
                                {label}
                            </Link>
                        ))}
                    </nav>
                    {user && (
                        <div className="flex items-center justify-between gap-2 border-t border-outline-glass pt-4">
                            <div className="flex min-w-0 items-center gap-2">
                                <span
                                    aria-hidden="true"
                                    className="flex size-8 shrink-0 items-center justify-center rounded-lg bg-primary text-[10px] font-bold text-white"
                                >
                                    {user.email.slice(0, 2).toUpperCase()}
                                </span>
                                <div className="min-w-0">
                                    <p className="truncate text-xs font-semibold">{user.email.split('@')[0]}</p>
                                    <p className="truncate text-[10px] text-on-surface-variant">{user.email}</p>
                                </div>
                            </div>
                            <LogoutButton />
                        </div>
                    )}
                </aside>

                <header className="sticky top-0 z-10 flex h-16 items-center justify-between gap-2 border-b border-outline-glass bg-white/80 px-4 shadow-sm backdrop-blur-md md:hidden">
                    <Brand href="/dashboard" />
                    <nav className="flex shrink-0 items-center gap-1" aria-label={t('overview')}>
                        {accountLinks.map(({ href, label, icon: Icon }) => (
                            <Link
                                key={href}
                                href={href}
                                title={label}
                                aria-label={label}
                                aria-current={path === href ? 'page' : undefined}
                                className={`${iconButton} ${path === href ? 'bg-surface-container-low text-primary' : ''}`}
                            >
                                <Icon size={16} aria-hidden="true" />
                            </Link>
                        ))}
                        <LogoutButton />
                    </nav>
                </header>

                <main id="main-content" tabIndex={-1} className="min-w-0 flex-1 p-4 md:p-8">
                    <div className="mx-auto flex w-full max-w-2xl flex-col gap-6">
                        <FlashAlerts />
                        {children}
                    </div>
                </main>
            </div>
        </>
    );
}
