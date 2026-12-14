import { Link, router } from '@inertiajs/react';
import Shell from '../layouts/Shell';
import { Badge, Panel, Scan, time, useRefresh, type Operation } from '../components/Resources';

const checkNames: Record<string, string> = { rootCron: 'Root schedules', mysql: 'MySQL', postgresql: 'PostgreSQL' };

export default function Detail({
    operation: o,
    advice,
    deployment,
    projectId,
    ownerJob,
}: {
    operation: Operation;
    advice?: string;
    projectId?: number;
    ownerJob?: boolean;
    deployment?: { requestId: string; candidate: string; previous: string; revision: string };
}) {
    const steps = o.steps ?? [];
    useRefresh(
        1500,
        ['running', 'queued'].includes(o.status) || (o.status === 'unknown' && ['Deploy', 'Rollback'].includes(o.kind)),
    );
    return (
        <Shell
            hasAccessAction={o.kind === 'Server scan' && steps.some((s) => s.status === 'requires sudo')}
            title={o.kind + ' #' + o.id}
            action={<Badge state={o.status} />}
        >
            <div className="flex flex-wrap items-center gap-4">
                <Link className="text-teal-700" href={projectId ? '/projects/' + projectId : '/servers/' + o.serverId}>
                    {o.target}
                </Link>
                {time(o.startedAt ?? o.createdAt)}{' '}
                {o.finishedAt && o.startedAt && (
                    <span>{((Date.parse(o.finishedAt) - Date.parse(o.startedAt)) / 1000).toFixed(1)} s</span>
                )}
            </div>
            {o.kind === 'Server scan' && steps.some((step) => step.status === 'requires sudo') && (
                <div className="surface flex flex-wrap items-center justify-between gap-3 p-4">
                    <p className="text-sm">Database and schedule checks need an administrator session.</p>
                    <Scan privileged server={o.serverId} />
                </div>
            )}
            {advice && (
                <section
                    data-testid="release-recovery"
                    role="alert"
                    className="space-y-3 rounded-xl border border-amber-300 bg-amber-50 p-5 text-amber-950"
                >
                    <h2 className="text-lg font-semibold">
                        {o.status === 'unknown'
                            ? 'Release status unconfirmed'
                            : o.kind === 'Rollback'
                              ? 'Rollback stopped'
                              : 'Deployment stopped'}
                    </h2>
                    <p>{o.summary}</p>
                    <p>{advice}</p>
                    {/backup|restore test/i.test(o.summary) ? (
                        <Link className="primary" href={'/servers/' + o.serverId + '/backups'}>
                            Check local backups
                        </Link>
                    ) : (
                        projectId && (
                            <Link className="primary" href={'/projects/' + projectId + '?tab=deployments'}>
                                Inspect releases
                            </Link>
                        )
                    )}
                </section>
            )}
            {deployment && (
                <details className="surface">
                    <summary className="p-4">
                        Release details · {deployment.revision?.slice(0, 10) || 'Pending'}
                    </summary>
                    <Panel title="Release record">
                        <div className="space-y-2 break-all p-5">
                            <p>Revision · {deployment.revision || 'Pending'}</p>
                            <p>Previous · {deployment.previous || 'None recorded'}</p>
                            <p>Candidate · {deployment.candidate || 'None recorded'}</p>
                            <p>
                                Remote job · {ownerJob ? '~/.local/state/harbor/jobs/' : '/var/lib/harbor/jobs/'}
                                {deployment.requestId}
                            </p>
                            {o.status === 'unknown' && (
                                <p className="text-amber-800">
                                    Do not repeat the deployment. Check the remote result, systemd unit and active
                                    release before taking further action.
                                </p>
                            )}
                        </div>
                    </Panel>
                </details>
            )}
            {projectId && !advice && (
                <div className="flex flex-wrap gap-4">
                    <Link className="quick" href={'/projects/' + projectId}>
                        Website overview
                    </Link>
                    <Link className="quick" href={'/projects/' + projectId + '?tab=logs'}>
                        View logs
                    </Link>
                    <Link className="quick" href={'/projects/' + projectId + '?tab=deployments'}>
                        Review releases and recovery
                    </Link>
                </div>
            )}
            {o.kind === 'Custom SSH' && o.status === 'unknown' && (
                <Panel title="Check remote state">
                    <div className="space-y-3 p-5">
                        <p>
                            The SSH connection ended without a confirmed outcome. Verify the server independently before
                            allowing further commands or deployments.
                        </p>
                        <button onClick={() => router.post('/operations/' + o.id + '/review')}>
                            Review on this Mac
                        </button>
                    </div>
                </Panel>
            )}
            <Panel title="Progress">
                {!advice && (
                    <p role="status" className="p-5">
                        {o.summary || 'Waiting for results…'}
                    </p>
                )}
                {steps
                    .filter((step) => step.status !== 'requires sudo')
                    .map((step, i) => (
                        <div className="flex flex-wrap items-center gap-3 border-t border-slate-100 px-5 py-3" key={i}>
                            <Badge state={step.status} />
                            <strong>{checkNames[step.name] ?? step.name}</strong>
                            {step.detail && (
                                <details className="min-w-0 flex-1 break-words" open={step.status === 'failed'}>
                                    <summary className="cursor-pointer">
                                        {step.status === 'failed' ? 'Failure details' : 'Details'}
                                    </summary>
                                    <pre className="whitespace-pre-wrap break-all py-2 text-sm">{step.detail}</pre>
                                </details>
                            )}
                        </div>
                    ))}
            </Panel>
            {steps.length > 0 && (
                <details className="surface p-4">
                    <summary>Technical output</summary>
                    <pre className="overflow-auto rounded-lg console-surface p-5 text-xs leading-6">
                        {steps.map((s) => time(s.at) + '  ' + s.name + '  ' + s.detail).join('\n') ||
                            o.summary ||
                            'Waiting for output…'}
                    </pre>
                </details>
            )}
        </Shell>
    );
}
