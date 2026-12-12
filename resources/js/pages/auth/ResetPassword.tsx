import { Form, Link } from '@inertiajs/react';
import { FieldError, SubmitButton, TextField, textLinkClass } from '../../components/account-ui';
import { useAccountPage } from '../../i18n';
import AuthLayout from '../../layouts/AuthLayout';

export default function ResetPassword({ email }: { email: string }) {
    const { t, url } = useAccountPage();
    const token = url.split('?')[0].split('/').at(-1) ?? '';

    return (
        <AuthLayout title={t('reset')} subtitle={t('resetSubtitle')}>
            <Form
                action="/reset-password"
                method="post"
                className="space-y-5"
                resetOnError={['password', 'password_confirmation']}
            >
                {({ errors, processing }) => (
                    <>
                        <input type="hidden" name="token" value={token} />
                        <FieldError id="token" error={errors.token} />
                        <TextField
                            id="email"
                            label={t('email')}
                            type="email"
                            autoComplete="username"
                            defaultValue={email}
                            readOnly={Boolean(email)}
                            error={errors.email}
                        />
                        <TextField
                            id="password"
                            label={t('newPassword')}
                            type="password"
                            autoComplete="new-password"
                            error={errors.password}
                        />
                        <TextField
                            id="password_confirmation"
                            label={t('confirmPassword')}
                            type="password"
                            autoComplete="new-password"
                            error={errors.password_confirmation}
                        />
                        <SubmitButton className="w-full" disabled={processing}>
                            {t('resetSubmit')}
                        </SubmitButton>
                    </>
                )}
            </Form>
            <p className="text-center text-xs">
                <Link href="/forgot-password" className={textLinkClass}>
                    {t('forgot')}
                </Link>
            </p>
        </AuthLayout>
    );
}
