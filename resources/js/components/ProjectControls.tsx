import { router } from '@inertiajs/react';
import { administer } from './AdminTasks';
import { useState } from 'react';
import { postLocal } from './Manage';
import { time, type Machine, type Project } from './Resources';

export interface ReviewRecord {
    id: number;
    scope: string;
    state: string;
    databaseName: string;
    runtime: string;
    migration: string;
    generation: string;
    createdAt: string;
}

export function SchedulerPolicy({ project, scope, policy }: { project: Project; scope: string; policy: ReviewRecord }) {
    const [saved, setSaved] = useState(policy);
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState('');
    async function save(state: string) {
        setBusy(true);
        setError('');
        try {
            setSaved(await postLocal<ReviewRecord>('/projects/' + project.id + '/schedule-policy', { state, scope }));
        } catch {
            setError('Refresh the project before saving this policy.');
        } finally {
            setBusy(false);
        }
    }
    const current = saved.scope === scope ? saved.state : 'review';
    return (
        <section className="surface space-y-3 p-5">
            <h2 className="font-semibold">Expected scheduler state</h2>
            <p className="text-sm text-slate-600">
                Save the intended state in Harbor. The next inventory scan compares it with cron. This choice never
                changes scheduled jobs.
            </p>
            <div className="flex flex-wrap gap-2">
                {Object.entries({ active: 'Active', inactive: 'Intentionally inactive', review: 'Needs review' }).map(
                    ([key, label]) => (
                        <button
                            key={key}
                            disabled={busy}
                            aria-pressed={key === current}
                            className={key === current ? 'primary' : 'quick'}
                            onClick={() => void save(key)}
                        >
                            {label}
                        </button>
                    ),
                )}
            </div>
            <p role="status" className="text-sm">
                {error ||
                    (saved.id && saved.scope === scope
                        ? 'Saved locally · ' + time(saved.createdAt)
                        : 'Review the current release.')}
            </p>
        </section>
    );
}

const tasks = {
    isolate: [
        'Prepare and switch',
        'Create dedicated accounts, update DB_USERNAME and DB_PASSWORD, refresh both release caches, restart linked workers and verify the site in one session.',
    ],
    stage: [
        'Prepare accounts',
        'Creates two localhost logins on the existing schema and checks their grants. No application edits.',
    ],
    activate: [
        'Switch login',
        'Updates DB_USERNAME and DB_PASSWORD in the shared environment, rebuilds both release caches and restarts linked workers. Review the recovery path first.',
    ],
    migrate: [
        'Run migration',
        'Runs php artisan migrate --force on the live release with a separate login. Review pending migrations first. Release rollback cannot undo schema changes.',
    ],
    recover: [
        'Restore prior login',
        'Restores the preceding login and refreshes both caches and linked workers. Data and accounts are preserved.',
    ],
};
export function DatabaseAccess({
    project,
    server,
    review,
    scope,
    generation,
    preview = false,
}: {
    project: Project;
    server: Machine;
    review: ReviewRecord;
    scope: string;
    generation?: string;
    preview?: boolean;
}) {
    const [task, choose] = useState<keyof typeof tasks | null>(null);
    const [busy, setBusy] = useState(false);
    const canVerify = !!review.id && !!review.databaseName && !!review.runtime && !!review.migration;
    const layoutIssue = review.state === 'layout_review' && review.scope === scope;
    async function run(action: string) {
        setBusy(true);
        setMessage('');
        try {
            setMessage(await administer(server.id, 'db-' + action, project.id));
            if (action === 'verify') router.reload({ only: ['databaseReview', 'reviewScope', 'inventory'] });
        } finally {
            setBusy(false);
        }
    }
    const changed = review.id > 0 && (review.scope !== scope || generation !== review.generation);
    const age = Date.now() - Date.parse(review.createdAt);
    const ready = review.state === 'verified' && !!generation && !changed && age >= 0 && age < 90 * 86400000;
    const [message, setMessage] = useState('');
    return (
        <section className="surface space-y-3 p-5">
            <div className="flex flex-wrap items-center justify-between gap-2">
                <h2 className="font-semibold">Database isolation</h2>
                <span className={ready ? 'text-sm text-teal-700' : 'text-sm text-amber-800'}>
                    {ready
                        ? 'Verified'
                        : layoutIssue
                          ? 'Review release settings'
                          : changed
                            ? 'Review changed configuration'
                            : review.state === 'verified'
                              ? 'Verification expired'
                              : review.state === 'review' || review.state === 'layout_review'
                                ? 'Review access'
                                : review.state || 'Not verified'}
                </span>
            </div>
            {review.id > 0 && (
                <dl className="grid gap-3 text-sm md:grid-cols-3">
                    {Object.entries({
                        Schema: review.databaseName,
                        Runtime: review.runtime,
                        Migration: review.migration,
                    }).map(([label, value]) => (
                        <div key={label}>
                            <dt className="text-slate-500">{label}</dt>
                            <dd className="break-all font-mono">{value}</dd>
                        </div>
                    ))}
                </dl>
            )}
            {preview ? (
                <p className="text-sm">
                    Deployment and rollback check both cached database logins for isolated projects. Run reviewed schema
                    changes separately in Databases.
                </p>
            ) : (
                <>
                    <p className="text-sm text-slate-600">
                        Runtime access is limited to reading and changing records. Only the migration login can change
                        the schema. Credentials stay on the server.
                    </p>
                    {project.settings.rebuildSchema && (
                        <p className="text-sm">
                            This site was rebuilt with isolated storage. Harbor checks each release against its recorded
                            database and storage location.
                        </p>
                    )}
                    {layoutIssue && (
                        <p className="text-sm">
                            The last check verified grants and the migration lock. The releases lack a common
                            environment file. Check which database and storage each release uses before rollback or
                            clearing cached settings.
                        </p>
                    )}
                    {!project.settings.current?.includes('/releases/') ||
                    !['paused', 'none'].includes(project.settings.trigger) ? (
                        <p>Pause external deployments and confirm both release targets first.</p>
                    ) : (
                        <>
                            {canVerify ? (
                                <div className="space-y-2">
                                    <p className="text-sm">
                                        Harbor will check the saved database, migration lock and both releases without
                                        changing permissions or files.
                                    </p>
                                    <button className="primary" disabled={busy} onClick={() => run('verify')}>
                                        Verify permissions
                                    </button>
                                </div>
                            ) : (
                                <p>
                                    There is no saved database account for this website. Review the mapping before
                                    setting up access.
                                </p>
                            )}
                            <p role="status" className="text-sm">
                                {busy ? 'Waiting for Harbor…' : message}
                            </p>
                            {project.settings.trigger === 'paused' && (
                                <details className="space-y-3">
                                    <summary>Change database access or run migrations</summary>
                                    <div className="flex flex-wrap gap-2">
                                        {(Object.keys(tasks) as Array<keyof typeof tasks>).map((key) => (
                                            <button
                                                key={key}
                                                disabled={busy}
                                                aria-pressed={task === key}
                                                className={task === key ? 'primary' : 'quick'}
                                                onClick={() => {
                                                    choose(key);
                                                    setMessage('');
                                                }}
                                            >
                                                {tasks[key][0]}
                                            </button>
                                        ))}
                                    </div>
                                    {task && (
                                        <>
                                            <p className="text-sm">{tasks[task][1]}</p>
                                            <button disabled={busy} onClick={() => run(task)}>
                                                Review and continue
                                            </button>
                                        </>
                                    )}
                                </details>
                            )}
                        </>
                    )}
                </>
            )}
        </section>
    );
}
