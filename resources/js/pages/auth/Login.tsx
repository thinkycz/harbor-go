import { Form, Link } from '@inertiajs/react';
import { SubmitButton, TextField, textLinkClass } from '../../components/account-ui';
import { useAccountPage } from '../../i18n';
import AuthLayout from '../../layouts/AuthLayout';

export default function Login() {
    const { t } = useAccountPage();

    return (
        <AuthLayout title={t('login')} subtitle={t('loginSubtitle')}>
            <Form action="/login" method="post" className="space-y-5" resetOnError={['password']}>
                {({ errors, processing }) => (
                    <>
                        <TextField
                            id="email"
                            label={t('email')}
                            type="email"
                            autoComplete="email"
                            error={errors.email}
                        />
                        <TextField
                            id="password"
                            label={t('password')}
                            type="password"
                            autoComplete="current-password"
                            error={errors.password}
                            hint={
                                <Link href="/forgot-password" className={textLinkClass}>
                                    {t('forgot')}
                                </Link>
                            }
                        />
                        <SubmitButton className="w-full" disabled={processing}>
                            {t('login')}
                        </SubmitButton>
                    </>
                )}
            </Form>
            <p className="text-center text-xs text-on-surface-variant">
                {t('needAccount')}{' '}
                <Link href="/register" className={textLinkClass}>
                    {t('register')}
                </Link>
            </p>
        </AuthLayout>
    );
}
