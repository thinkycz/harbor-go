import { useTrustedServer } from './SudoSession';
import { router } from '@inertiajs/react';
import { useState } from 'react';
import { Panel, type Project } from './Resources';
import { postLocal } from './Manage';
type Plan = { message: string; revision?: string; text?: string; ok: boolean; operationId: number };
export default function Removal({ project: p }: { project: Project }) {
    const trusted = useTrustedServer();
    const [plan, setPlan] = useState<Plan>();
    const [pending, setPending] = useState(false);
    const [name, setName] = useState('');
    const path = '/projects/' + p.id;
    async function review(action: string) {
        setPending(true);
        try {
            const result = await postLocal<Plan>(path + '/deletions', {
                action,
                revision: plan?.revision,
                confirm: trusted ? p.name : name,
            });
            setPlan(result);
            setName('');
            if (action === 'delete' && result.ok) router.visit('/operations/' + result.operationId);
        } catch {
            setPlan({
                ok: false,
                operationId: 0,
                message: 'Check remote state and operation history before retrying.',
            });
        } finally {
            setPending(false);
        }
    }
    return (
        <Panel title="Removal">
            <div className="space-y-4 p-5">
                <p>
                    Removing the local mapping leaves the server untouched. Server deletion requires a verified,
                    dedicated site.
                </p>
                <div className="flex flex-wrap gap-3">
                    <button
                        disabled={pending}
                        onClick={() => {
                            if (
                                trusted ||
                                confirm(
                                    'Remove this local mapping? All files, services and databases stay on the server.',
                                )
                            )
                                router.delete(path);
                        }}
                    >
                        Remove from Harbor
                    </button>
                    <button disabled={pending} className="text-red-700" onClick={() => void review('preview')}>
                        Preview server deletion
                    </button>
                </div>
                {plan && <p role="status">{plan.message}</p>}
                {plan?.revision && (
                    <>
                        <p className="whitespace-pre-line break-all">{plan.text}</p>
                        {!trusted && (
                            <label>
                                Type {p.name} to confirm
                                <input autoComplete="off" value={name} onChange={(e) => setName(e.target.value)} />
                            </label>
                        )}
                        <button
                            className="text-red-700"
                            disabled={pending || (!trusted && name !== p.name)}
                            onClick={() => void review('delete')}
                        >
                            Delete from server
                        </button>
                    </>
                )}
            </div>
        </Panel>
    );
}
