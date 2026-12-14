import { useState } from 'react';
import { postLocal } from './Manage';

export default function EvidenceReview({
    path,
    projectId,
    scope,
    criterion,
    passed,
    reload,
}: {
    path: string;
    projectId: number;
    scope: string;
    criterion: string;
    passed: boolean;
    reload: () => void;
}) {
    const [reference, setReference] = useState('');
    const [saving, setSaving] = useState(false);
    const [failed, setFailed] = useState(false);
    async function submit() {
        setSaving(true);
        try {
            await postLocal(path, {
                projectId,
                scope,
                key: criterion,
                reference: reference.trim(),
                personallyVerified: !passed,
                revoke: passed,
            });
            reload();
        } catch {
            setFailed(true);
        } finally {
            setSaving(false);
        }
    }
    return (
        <details className="mt-2 text-sm">
            <summary className="cursor-pointer">{passed ? 'Withdraw confirmation' : 'Record a review'}</summary>
            <form
                onSubmit={(event) => {
                    event.preventDefault();
                    void submit();
                }}
                className="mt-2 space-y-3"
            >
                {passed ? (
                    <p>Withdraw this confirmation and keep its history.</p>
                ) : (
                    <label>
                        Confirm only evidence you checked personally. Optional note without credentials.
                        <input
                            className="mt-1 block w-full"
                            value={reference}
                            minLength={3}
                            maxLength={80}
                            onChange={(event) => setReference(event.target.value)}
                            placeholder="Review record or operation number"
                        />
                    </label>
                )}
                <button type="submit" disabled={saving}>
                    {passed ? 'Withdraw review' : 'Confirm verified evidence'}
                </button>
                {failed && (
                    <p role="status">
                        Check the reference and refresh the report. Use letters, numbers, spaces, periods, parentheses,
                        underscores or hyphens.
                    </p>
                )}
            </form>
        </details>
    );
}
