import { Form, Link } from '@inertiajs/react';
import { SubmitButton, TextField, textLinkClass } from '../../components/account-ui';
import { useAccountPage } from '../../i18n';
import AuthLayout from '../../layouts/AuthLayout';

export default function ForgotPassword() {
    const { t } = useAccountPage();

    return (
        <AuthLayout title={t('forgotTitle')} subtitle={t('forgotSubtitle')}>
            <Form action="/forgot-password" method="post" className="space-y-5">
                {({ errors, processing }) => (
                    <>
                        <TextField
                            id="email"
                            label={t('email')}
                            type="email"
                            autoComplete="email"
                            error={errors.email}
                        />
                        <SubmitButton className="w-full" disabled={processing}>
                            {t('sendReset')}
                        </SubmitButton>
                    </>
                )}
            </Form>
            <p className="text-center text-xs">
                <Link href="/login" className={textLinkClass}>
                    {t('backToLogin')}
                </Link>
            </p>
        </AuthLayout>
    );
}
