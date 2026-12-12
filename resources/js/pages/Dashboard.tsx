import { Link } from '@inertiajs/react';
import { primaryButtonClass, textLinkClass } from '../components/account-ui';
import { useAccountPage } from '../i18n';
import AccountLayout from '../layouts/AccountLayout';

export default function Dashboard() {
    const { t, user } = useAccountPage();
    const verified = Boolean(user?.email_verified_at);

    return (
        <AccountLayout title={t('dashboard')}>
            <h1 className="font-heading text-2xl font-bold tracking-tight">{t('dashboard')}</h1>
            <section className="space-y-5 rounded-2xl border border-outline-glass bg-white p-6 shadow-sm">
                <h2 className="font-heading text-base font-bold">{t('overview')}</h2>
                <dl className="grid gap-5 text-sm sm:grid-cols-2">
                    <div className="min-w-0">
                        <dt className="text-xs font-semibold text-on-surface-variant">{t('email')}</dt>
                        <dd className="mt-1 break-all">{user?.email}</dd>
                    </div>
                    <div>
                        <dt className="text-xs font-semibold text-on-surface-variant">{t('verificationStatus')}</dt>
                        <dd className={`mt-1 font-medium ${verified ? 'text-success' : 'text-on-surface'}`}>
                            {t(verified ? 'verified' : 'unverified')}
                        </dd>
                    </div>
                </dl>
                <div className="flex flex-wrap items-center gap-4 border-t border-outline-glass pt-4 text-xs">
                    {!verified && (
                        <Link href="/verify-email" className={primaryButtonClass}>
                            {t('verify')}
                        </Link>
                    )}
                    <Link href="/settings" className={textLinkClass}>
                        {t('settings')}
                    </Link>
                </div>
            </section>
        </AccountLayout>
    );
}
