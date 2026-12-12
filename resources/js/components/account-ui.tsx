import { Link } from '@inertiajs/react';
import type { ComponentProps } from 'react';
import { isMessage, languages, useAccountPage } from '../i18n';

const labelClass = 'block text-xs font-semibold text-on-surface';
const fieldClass =
    'h-10 w-full rounded-xl border bg-white px-3 text-xs text-on-surface outline-none transition focus-visible:ring-2 focus-visible:ring-primary/20';

export const primaryButtonClass =
    'inline-flex h-10 cursor-pointer items-center justify-center rounded-xl border border-primary/20 bg-linear-to-b from-primary-container to-primary px-4 text-xs font-semibold text-white shadow-sm transition hover:brightness-110 disabled:cursor-not-allowed disabled:opacity-50';

export const textLinkClass = 'font-semibold text-primary hover:underline';

export function Brand({ href }: { href: string }) {
    const { app } = useAccountPage();

    return (
        <Link href={href} className="flex items-center gap-3 text-left">
            <span
                aria-hidden="true"
                className="flex size-9 items-center justify-center rounded-xl bg-primary font-heading text-base font-bold text-white shadow-md"
            >
                S
            </span>
            <span className="font-heading text-sm font-bold tracking-tight text-on-surface">{app.name}</span>
        </Link>
    );
}

export function FlashAlerts() {
    const { flash, t } = useAccountPage();
    const success = flash?.success;
    const error = flash?.error;

    return (
        <>
            {isMessage(success) && (
                <p
                    role="status"
                    className="rounded-xl border border-success/20 bg-success/5 px-4 py-3 text-xs font-medium text-success"
                >
                    {t(success)}
                </p>
            )}
            {isMessage(error) && (
                <p
                    role="alert"
                    className="rounded-xl border border-error-red/20 bg-error-red/5 px-4 py-3 text-xs font-medium text-error-red"
                >
                    {t(error)}
                </p>
            )}
        </>
    );
}

export function SubmitButton({ className = '', ...props }: ComponentProps<'button'>) {
    return <button type="submit" className={`${primaryButtonClass} ${className}`} {...props} />;
}

export function FieldError({ id, error }: { id: string; error?: string }) {
    const { t } = useAccountPage();

    if (!error) {
        return null;
    }
    return (
        <p id={`${id}-error`} className="text-xs font-medium text-error-red">
            {isMessage(error) ? t(error) : error}
        </p>
    );
}

interface FieldProps extends ComponentProps<'input'> {
    id: string;
    label: string;
    error?: string;
    hint?: React.ReactNode;
}

export function TextField({ id, label, error, hint, ...input }: FieldProps) {
    return (
        <div className="space-y-2">
            <label htmlFor={id} className={labelClass}>
                {label}
            </label>
            <input
                id={id}
                name={id}
                className={`${fieldClass} ${error ? 'border-error-red' : 'border-outline-glass'}`}
                required
                aria-invalid={Boolean(error)}
                aria-describedby={error ? `${id}-error` : undefined}
                {...input}
            />
            {(error || hint) && (
                <div className="flex items-start justify-between gap-3 text-xs">
                    <FieldError id={id} error={error} />
                    {hint && <div className="ml-auto shrink-0">{hint}</div>}
                </div>
            )}
        </div>
    );
}

export function LocaleField({ error }: { error?: string }) {
    const { app, t } = useAccountPage();

    return (
        <div className="space-y-2">
            <label htmlFor="locale" className={labelClass}>
                {t('locale')}
            </label>
            <select
                id="locale"
                name="locale"
                defaultValue={app.locale}
                className={`${fieldClass} ${error ? 'border-error-red' : 'border-outline-glass'}`}
                required
                aria-invalid={Boolean(error)}
                aria-describedby={error ? 'locale-error' : undefined}
            >
                {app.locales.map((locale) => (
                    <option key={locale} value={locale}>
                        {languages[locale]}
                    </option>
                ))}
            </select>
            <FieldError id="locale" error={error} />
        </div>
    );
}
