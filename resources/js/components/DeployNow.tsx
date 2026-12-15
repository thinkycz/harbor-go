import { useTrustedServer } from './SudoSession';
import { router } from '@inertiajs/react';
import { Rocket } from 'lucide-react';
import { useState } from 'react';
import { postLocal } from './Manage';
import type { Project } from './Resources';
import type { Deployment } from './Deploy';
import { unlock } from './SudoSession';

type Pair = { liveRevision: string; candidateRevision: string };
export default function DeployNow({
    project,
    deployments,
    rollback = false,
}: {
    project: Project;
    deployments: Deployment[];
    rollback?: boolean;
}) {
    const trusted = useTrustedServer();
    const [pair, setPair] = useState<Pair>();
    const [status, set] = useState('');
    const [busy, wait] = useState(false);
    const target = rollback ? deployments.find((d) => d.status === 'success')?.previous : '';
    const active = deployments.find((d) => ['unknown', 'running', 'queued'].includes(d.status));
    async function run(rebuild?: Pair) {
        setPair(undefined);
        if (active) {
            router.visit('/operations/' + active.operationId);
            return;
        }
        if (rollback && !trusted && !confirm('Restore the previous release? This does not undo database changes.'))
            return;
        wait(true);
        set('Checking ' + project.branch + '…');
        try {
            if (!rollback && project.settings.current) {
                set('Checking access for the local backup…');
                await unlock(project.serverId);
            }
            const start = () =>
                postLocal<{ operationId: number; locked: boolean; message: string; rebuild?: Pair }>(
                    '/projects/' + project.id + '/deploy-now',
                    { rollback, target, ...rebuild },
                );
            let result = await start();
            if (result.locked) {
                set('Unlock administrator access to continue');
                await unlock(project.serverId);
                result = await start();
            }
            setPair(result.rebuild);
            if (result.operationId) router.visit('/operations/' + result.operationId);
            else set(result.message || 'Review deployment settings.');
        } catch {
            set('Check administrator access and Activity before retrying.');
        } finally {
            wait(false);
        }
    }
    if (rollback && (!target || active)) return null;
    return (
        <div className="max-w-sm text-right">
            <button
                type="button"
                className={rollback ? 'quick' : 'primary cta'}
                data-testid={rollback ? 'rollback' : 'deploy-now'}
                disabled={busy}
                onClick={() => run()}
            >
                {!rollback && <Rocket size={16} />}
                {active ? 'View deployment' : rollback ? 'Roll back' : busy ? 'Checking…' : 'Deploy Now'}
            </button>
            {pair && (
                <button className="quick" type="button" disabled={busy} onClick={() => run(pair)}>
                    Review a separate empty database…
                </button>
            )}
            {status && (
                <p
                    role="status"
                    className="mt-2 max-h-60 overflow-auto whitespace-pre-line break-words text-left text-sm"
                >
                    {status}
                    {(status.includes('database access') || status.includes('MySQL login')) && (
                        <button
                            type="button"
                            className="quick"
                            onClick={() => router.visit('/projects/' + project.id + '?tab=databases')}
                        >
                            Check database access →
                        </button>
                    )}
                </p>
            )}
        </div>
    );
}
