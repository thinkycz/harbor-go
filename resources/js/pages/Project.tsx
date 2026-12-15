import { Production } from '../components/Production';
import { ManagedServices } from '../components/Software';
import DeployNow from '../components/DeployNow';
import { HelperStatus } from '../components/SudoSession';
import { DatabaseAccess, SchedulerPolicy, type ReviewRecord } from '../components/ProjectControls';
import AdminTasks from '../components/AdminTasks';
import ProjectLogs from '../components/ProjectLogs';
import Review from '../components/Review';
import Removal from '../components/Removal';
import Manage from '../components/Manage';
import Deploy, { type Deployment } from '../components/Deploy';
import { useState } from 'react';
import { Link } from '@inertiajs/react';
import Shell, { useSection } from '../layouts/Shell';
import { Badge, time, Panel, type Machine, type Observation, type Project } from '../components/Resources';
export default function Detail({
    databaseReview,
    schedulePolicy,
    scheduleScope,
    reviewScope,
    project: p,
    deployments,
    server,
    inventory,
}: {
    databaseReview: ReviewRecord;
    schedulePolicy: ReviewRecord;
    scheduleScope: string;
    reviewScope: string;
    project: Project;
    deployments: Deployment[];
    server: Machine;
    inventory: Observation[];
}) {
    const [readiness, setReadiness] = useState('');
    const [output, setOutput] = useState('');
    async function inspect(source: string) {
        const show = source === 'readiness' && !p.settings.provision ? setReadiness : setOutput;
        show('Checking…');
        try {
            const result = await fetch('/projects/' + p.id + '/checks?source=' + encodeURIComponent(source), {
                cache: 'no-store',
            });
            show(result.ok ? await result.text() : 'Check failed. Verify the server connection.');
        } catch {
            show('Connection interrupted.');
        }
    }
    const observed = inventory.find((i) => i.kind === 'projects');
    const live = observed?.items.find((i) => i.root === p.root);
    const route = inventory.find((i) => i.kind === 'publicHTTP');
    const publicCheck = route?.items.find((i) => i.name === p.domain);
    const diagnostics = inventory.find((i) => i.kind === 'diagnostics');
    const helper = !diagnostics?.issue
        ? diagnostics?.items.find((x) => x.name === 'Management helper')?.state
        : undefined;
    const checks: [string, boolean][] = [
        [
            'Workflow · ' + (p.settings.workflow || 'Review'),
            !!p.settings.workflow && !p.settings.workflow.startsWith('blocked-'),
        ],
        [
            'Current release matches the local mapping',
            !!live && !observed?.issue && live.current === p.settings.current && live.releases === 'Yes',
        ],
        ['Repository, branch and observed commit', !!(p.repo && p.branch && live?.revision)],
        [
            'Exclusive nginx mapping',
            Object.entries(p.links).some(
                ([k, v]) => k.startsWith('nginx:') && v === 'exclusive' && live?.sites.split(' ').includes(k.slice(6)),
            ),
        ],
        ['No unresolved associations', !Object.values(p.links).includes('uncertain')],
        [
            'External deployment triggers · ' + (p.settings.trigger || 'unreviewed'),
            ['paused', 'none'].includes(p.settings.trigger),
        ],
        ['Public root · ' + (publicCheck?.status || 'unverified'), !route?.issue && publicCheck?.state === 'Healthy'],
    ];
    if (!helper || helper === 'Inaccessible') checks.push(['Management helper check', false]);
    const resources = inventory
        .map((obs) => ({
            ...obs,
            missing: obs.missing?.filter((item) => p.links[obs.kind + ':' + item.nativeId]),
            items: obs.items.filter((item) => p.links[obs.kind + ':' + item.name]),
        }))
        .filter((obs) => obs.items.length || obs.missing?.length);
    const titles: Record<string, string> = {
        overview: 'Overview',
        deployments: 'Deployments',
        services: 'Services',
        scheduler: 'Scheduler',
        databases: 'Databases',
        domains: 'Domains & SSL',
        environment: 'Configuration',
        logs: 'Logs',
        readiness: 'Readiness',
        settings: 'Project settings',
    };
    const requested = useSection('overview');
    const tab = Object.hasOwn(titles, requested) ? requested : 'overview';
    const base = '/projects/' + p.id;
    const groups: Record<string, string[]> = {
        services: ['supervisor', 'systemd'],
        scheduler: ['cron', 'rootCron', 'projectCron', 'systemCron'],
        databases: ['mysql', 'postgresql'],
        domains: ['nginx', 'certificates'],
    };
    const related = resources.filter((o) => groups[tab]?.includes(o.kind));
    const latest = deployments[0];
    const released = deployments.find((d) => d.status === 'success');
    const previous = deployments.filter((d) => d.status === 'success')[1];
    return (
        <Shell
            title={tab === 'overview' ? p.domain : titles[tab]}
            subtitle={[p.settings.environment, p.kind, p.settings.php, p.branch, live?.revision?.slice(0, 8)]
                .filter(Boolean)
                .join(' · ')}
            action={<DeployNow project={p} deployments={deployments} />}
        >
            {tab === 'overview' && p.settings.provision && (
                <section className="surface space-y-3 p-5">
                    <strong>Website resources</strong>
                    {Object.entries(groups).map(([key, kinds]) => {
                        const linked = resources.filter((o) => kinds.includes(o.kind));
                        const states = linked.flatMap((o) =>
                            o.items.map(
                                (item) =>
                                    item.name +
                                    ' · ' +
                                    (o.issue ? 'Unverified' : item.state || item.status || 'Linked'),
                            ),
                        );
                        return (
                            <Link
                                key={key}
                                href={base + '?tab=' + key}
                                className="flex flex-wrap justify-between gap-2 border-t pt-3 text-sm"
                            >
                                <span>{titles[key]} →</span>
                                <span className="min-w-0 break-all">{states.join(', ') || 'Review associations'}</span>
                            </Link>
                        );
                    })}
                </section>
            )}
            {['overview', 'services'].includes(tab) && p.settings.profile === 'laravel-production-v1' && (
                <Production project={p} server={server} />
            )}
            {['overview', 'services'].includes(tab) && <ManagedServices project={p} server={server} />}
            {['overview', 'deployments'].includes(tab) &&
                databaseReview?.id > 0 &&
                (databaseReview.scope !== reviewScope || databaseReview.state !== 'verified') && (
                    <div className="surface flex flex-wrap items-center justify-between gap-3 p-4">
                        <div>
                            <strong>Verify database access</strong>
                            <p>
                                Confirm the database login works with the active and previous releases before deploying.
                            </p>
                        </div>
                        <Link className="quick" href={base + '?tab=databases'}>
                            Review access →
                        </Link>
                    </div>
                )}
            {tab === 'deployments' && (
                <Panel title="Release history" action={<DeployNow project={p} deployments={deployments} rollback />}>
                    <div className="space-y-2 p-5">
                        <p>
                            Observed revision · <code>{live?.revision?.slice(0, 12) || 'Unchecked'}</code> · {p.branch}
                        </p>
                        {released && (
                            <p>
                                Last successful release · {released.revision.slice(0, 12) || 'Unrecorded'} ·{' '}
                                {time(released.createdAt)}
                            </p>
                        )}
                        {previous && (
                            <p>
                                Earlier successful release · {previous.revision.slice(0, 12)} ·{' '}
                                {time(previous.createdAt)}
                            </p>
                        )}
                        <p className="text-sm text-slate-500">
                            {released?.previous
                                ? 'A previous release is recorded. Harbor checks rollback eligibility before applying it.'
                                : 'No rollback target recorded.'}
                        </p>
                        {latest && (
                            <Link className="quick" href={'/operations/' + latest.operationId}>
                                View latest stages and logs →
                            </Link>
                        )}
                    </div>
                </Panel>
            )}
            {tab === 'overview' && (
                <>
                    <div className="grid gap-3 md:grid-cols-3">
                        <Link href={base + '?tab=domains'} className="surface space-y-3 p-5 hover:border-blue-300">
                            <p className="text-slate-500">Public route</p>
                            <Badge state={route?.issue ? 'Stale' : publicCheck?.state || 'Unchecked'} />{' '}
                            <span className="text-xs">{publicCheck?.status}</span>
                            <p className="break-all text-xs">{publicCheck?.review || p.domain}</p>
                        </Link>
                        <Link className="surface space-y-3 p-5 hover:border-blue-300" href={base + '?tab=deployments'}>
                            <p className="text-slate-500">Last deployment</p>
                            {latest ? (
                                <>
                                    <Badge state={latest.status} />
                                    <p className="text-xs">{time(latest.createdAt)}</p>
                                </>
                            ) : (
                                <p>No Harbor deployments</p>
                            )}
                        </Link>
                        <Link className="surface space-y-3 p-5 hover:border-blue-300" href={base + '?tab=services'}>
                            <p className="text-slate-500">Linked services</p>
                            <strong className="text-xl">
                                {resources
                                    .filter((o) => groups.services.includes(o.kind))
                                    .reduce((count, o) => count + o.items.length, 0)}
                            </strong>
                            <p className="quick block text-xs">Manage services →</p>
                        </Link>
                    </div>
                    {p.settings.workflow?.startsWith('blocked-') || p.settings.trigger === 'active' ? (
                        <Link
                            className="block rounded-lg bg-amber-50 p-4 text-amber-900"
                            href={base + '?tab=readiness'}
                        >
                            Deployment blocked · Review workflow and external deployment triggers →
                        </Link>
                    ) : null}
                    <Panel
                        title="Recent deployments"
                        action={
                            <Link className="quick" href={base + '?tab=deployments'}>
                                View all →
                            </Link>
                        }
                    >
                        {deployments.slice(0, 4).map((d) => (
                            <Link
                                className="flex items-center justify-between gap-3 border-t border-slate-100 px-5 py-3 hover:bg-slate-50"
                                href={'/operations/' + d.operationId}
                                key={d.id}
                            >
                                <Badge state={d.status} />
                                <code>{d.revision?.slice(0, 8) || 'Pending'}</code>
                                <span className="text-sm text-slate-500">{time(d.createdAt)}</span>
                            </Link>
                        ))}
                        {!latest && <p className="p-5">No deployments recorded in Harbor yet.</p>}
                    </Panel>
                    <details className="surface">
                        <summary className="p-4 font-medium">Website configuration</summary>
                        <Panel
                            title="Project details"
                            action={
                                /^[a-z0-9][a-z0-9.-]+$/i.test(p.domain) && (
                                    <a
                                        className="quick"
                                        href={(publicCheck?.scheme === 'http' ? 'http' : 'https') + '://' + p.domain}
                                        target="_blank"
                                        rel="noreferrer"
                                    >
                                        Visit site ↗
                                    </a>
                                )
                            }
                        >
                            <dl className="grid gap-4 p-5 sm:grid-cols-2">
                                {Object.entries({
                                    Type: p.kind,
                                    Owner: p.owner,
                                    Domain: p.domain,
                                    Repository: p.repo,
                                    Branch: p.branch,
                                    Root: p.root,
                                    'Current release': live?.current ?? 'Missing',
                                }).map(([field, value]) => (
                                    <div key={field}>
                                        <dt className="text-xs text-slate-500">{field}</dt>
                                        <dd className="mt-1 break-all">{value || '—'}</dd>
                                    </div>
                                ))}
                            </dl>
                        </Panel>
                    </details>
                    {p.settings.current && live?.current !== p.settings.current && (
                        <p className="text-amber-800">
                            Active path changed since adoption. Check the release before deploying.
                        </p>
                    )}
                </>
            )}
            {tab === 'settings' && !p.settings.provision && observed && live && !observed.issue && (
                <details className="rounded-xl border border-slate-200 bg-panel">
                    <summary className="cursor-pointer p-4 font-medium text-teal-700">
                        Review and edit local mapping
                    </summary>
                    <Review key={p.updatedAt} row={live} obs={observed} inventory={inventory} project={p} />
                </details>
            )}
            {(tab === 'readiness' || tab === 'deployments') && !p.settings.provision && (
                <details open={tab === 'readiness'} className="surface">
                    <summary className="p-4 font-medium">
                        Deployment readiness · {checks.filter((x) => !x[1]).length} checks to review
                    </summary>
                    <div className="space-y-2 p-5 text-sm">
                        <p className="break-all">Observed revision · {live?.revision || 'Unknown'}</p>
                        <p className="break-all">
                            Storage · {live?.storage || 'Unknown'} · Environment · {live?.environment || 'Unknown'}
                        </p>
                        <HelperStatus background={helper} />
                        {checks.map(([name, ok]) => (
                            <p key={name} className={ok ? 'text-teal-700' : 'text-slate-600'}>
                                {ok ? 'Verified' : 'Review'} · {name}
                            </p>
                        ))}
                        <p>
                            Run the live readiness check below. Verify Git key ownership, migration compatibility,
                            database access, backups, independent recovery and the deployment window before switching
                            authority.
                        </p>
                        <button onClick={() => void inspect('readiness')}>Run live checks</button>
                        {readiness && <pre className="whitespace-pre-wrap break-all">{readiness}</pre>}
                    </div>
                </details>
            )}
            {p.kind === 'Laravel PHP' && tab === 'scheduler' && (
                <SchedulerPolicy key={scheduleScope} project={p} scope={scheduleScope} policy={schedulePolicy} />
            )}
            {p.kind === 'Laravel PHP' && tab === 'databases' && (
                <DatabaseAccess
                    project={p}
                    server={server}
                    scope={reviewScope}
                    review={databaseReview}
                    generation={live?.databaseGeneration}
                />
            )}
            {tab === 'deployments' && <Deploy key={p.updatedAt} project={p} deployments={deployments} />}
            {tab === 'logs' && <ProjectLogs key={p.id} project={p} />}
            {tab === 'readiness' && p.settings.provision && (
                <Panel title="Live checks">
                    <div className="p-4">
                        <button onClick={() => void inspect('readiness')}>Check readiness</button>
                    </div>
                    {output && (
                        <pre className="max-h-80 overflow-auto console-surface p-4 text-xs leading-6">{output}</pre>
                    )}
                </Panel>
            )}
            {tab === 'environment' && (
                <Panel title="Runtime configuration">
                    <dl className="grid gap-3 p-5">
                        <dt>Runtime</dt>
                        <dd>
                            {p.kind} {p.settings.php}
                        </dd>
                        <dt>Shared environment</dt>
                        <dd>{live?.environment || 'Unknown'}</dd>
                        <dt>Persistent storage</dt>
                        <dd>{live?.storage || 'Unknown'}</dd>
                        <dt>Database configuration</dt>
                        <dd>{databaseReview.state || 'No verified receipt'}</dd>
                    </dl>
                </Panel>
            )}
            {['services', 'scheduler', 'databases', 'domains'].includes(tab) && (
                <>
                    <AdminTasks server={server} section={tab} project={p} />
                    <Manage
                        key={tab}
                        server={server}
                        project={p}
                        section={tab}
                        inventory={tab === 'environment' ? [] : related}
                    />
                    {tab !== 'environment' && !related.length && (
                        <div className="surface p-5">
                            No linked resources in this section.{' '}
                            <Link className="quick" href={base + '?tab=settings'}>
                                Review project settings
                            </Link>
                        </div>
                    )}
                </>
            )}
            {tab === 'settings' && !p.settings.provision && (!observed || !live || observed.issue) && (
                <p className="surface p-4">Scan this server again to edit the project mapping.</p>
            )}
            {tab === 'settings' && (
                <div className="surface flex gap-4 p-4">
                    <Link className="quick" href={base + '?tab=readiness'}>
                        Deployment checks
                    </Link>
                    {p.kind !== 'Static site' && (
                        <Link className="quick" href={base + '?tab=environment'}>
                            Runtime configuration
                        </Link>
                    )}
                </div>
            )}
            {tab === 'settings' && <Removal project={p} />}
        </Shell>
    );
}
