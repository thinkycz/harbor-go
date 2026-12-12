import { Form, Link } from '@inertiajs/react';
import { SubmitButton, textLinkClass } from '../../components/account-ui';
import { useAccountPage } from '../../i18n';
import AccountLayout from '../../layouts/AccountLayout';

export default function VerifyEmail() {
    const { t, user } = useAccountPage();
    const verified = Boolean(user?.email_verified_at);

    return (
        <AccountLayout title={t('verify')}>
            <h1 className="font-heading text-2xl font-bold tracking-tight">{t('verify')}</h1>
            <section className="max-w-xl space-y-5 rounded-2xl border border-outline-glass bg-white p-6 shadow-sm">
                <p className="text-sm leading-relaxed text-on-surface-variant">
                    {verified ? t('emailVerified') : t('verifyDescription')}
                </p>
                {verified ? (
                    <Link href="/dashboard" className={`${textLinkClass} text-xs`}>
                        {t('dashboard')}
                    </Link>
                ) : (
                    <Form action="/verify-email" method="post">
                        {({ processing }) => <SubmitButton disabled={processing}>{t('sendVerification')}</SubmitButton>}
                    </Form>
                )}
            </section>
        </AccountLayout>
    );
}
