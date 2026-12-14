import { Software } from '../components/Software';
import { useState } from 'react';
import Handover from '../components/Handover';
import ServerSetup from '../components/ServerSetup';
import AdminTasks, { administer } from '../components/AdminTasks';

import RenewalReview from '../components/RenewalReview';
import { Access, Monitoring } from '../components/Continuity';
import Diagnostics from '../components/Diagnostics';

import Connection from '../components/Connection';
import Manage from '../components/Manage';
import { Link, router } from '@inertiajs/react';
import Shell, { useSection } from '../layouts/Shell';
import {
    Panel,
    IssueBadge,
    Metrics,
    Scan,
    History,
    time,
    useRefresh,
    type Machine,
    type Observation,
    type Operation,
} from '../components/Resources';

const sections: Record<string, [string, string[]]> = {
    overview: ['Overview', []],
    software: ['Software', []],

    monitoring: ['Monitoring', []],
    handover: ['Operational health', []],
    services: ['Services', ['supervisor', 'systemd']],
    security: ['Security', ['security']],
    maintenance: ['Maintenance', ['maintenance', 'runtimes']],
    databases: ['Databases', ['mysql', 'postgresql']],
    scheduler: ['Scheduler', ['cron', 'projectCron', 'systemCron', 'rootCron']],
    websites: ['Websites', ['nginx']],
    certificates: ['Certificates', ['certificates']],
    settings: ['Server settings', []],
};

type Issue = { severity: string; check: string; detail: string; tab: string; nextAction: string };
export default function Server({
    readiness,
    dependencies = {},
    attention = [],
    server,
    inventory,
    operations,
    releaseMarkers = [],
    websites = {},
    audits = [],
}: {
    readiness?: { status: string; nextAction: string; checks: { label: string; state: string; tab: string }[] };
    dependencies?: Record<string, string[]>;
    attention?: Issue[];
    server: Machine;
    inventory: Observation[];
    operations: Operation[];
    releaseMarkers?: Operation[];
    websites?: Record<string, number>;
    audits?: Operation[];
}) {
    const current = useSection('overview');
    const section = Object.hasOwn(sections, current) ? current : 'overview';
    const [title, kinds] = sections[section] ?? sections.overview;
    const health = inventory.find((i) => i.kind === 'health');
    const restricted =
        ['overview', 'databases', 'scheduler', 'security'].includes(section) &&
        attention.some((i) => i.check === 'administrator');
    const h = health?.items[0];
    const active = operations.some((o) => ['queued', 'running'].includes(o.status));
    useRefresh(30000, !active && section === 'overview', server.id);
    useRefresh(1500, active && section !== 'settings');
    return (
        <Shell
            hasAccessAction={restricted}
            title={title}
            subtitle={
                server.name +
                ' · ' +
                server.remoteUser +
                '@' +
                server.host +
                (operations.some((o) => o.kind === 'Server scan' && ['running', 'queued'].includes(o.status))
                    ? ' · Checking…'
                    : '')
            }
            action={!restricted && section !== 'settings' && <Scan server={server.id} />}
        >
            {readiness && (section === 'overview' || section === 'software') && (
                <details className="surface p-5" open={section === 'software'}>
                    <summary className="cursor-pointer font-medium">
                        Server readiness · {readiness.status.replaceAll('_', ' ')}
                        <span className="ml-2 text-sm text-slate-500">
                            {readiness.checks.filter((c) => c.state === 'Verified').length} of {readiness.checks.length}{' '}
                            verified
                        </span>
                    </summary>
                    <p className="my-3 text-sm">{readiness.nextAction}</p>
                    <div className="grid gap-x-6 md:grid-cols-2">
                        {readiness.checks.map((c) => (
                            <Link
                                key={c.label}
                                className="flex justify-between gap-3 border-t py-2 text-sm"
                                href={'/servers/' + server.id + '?tab=' + c.tab}
                            >
                                <span>{c.label}</span>
                                <span className={c.state === 'Verified' ? 'text-teal-700' : 'text-right font-medium'}>
                                    {c.state} →
                                </span>
                            </Link>
                        ))}
                    </div>
                </details>
            )}
            {(section === 'overview' || section === 'maintenance') && (
                <ServerSetup server={server} inventory={inventory} />
            )}
            {restricted && (
                <section className="surface flex flex-wrap items-center justify-between gap-3 p-4">
                    <div>
                        <strong>Some checks need administrator access</strong>
                        <p className="text-sm">
                            Refresh protected database and schedule information. Previous results may be out of date.
                        </p>
                    </div>
                    <Scan privileged server={server.id} />
                </section>
            )}
            {section === 'software' ? (
                <Software dependencies={dependencies} server={server} inventory={inventory} />
            ) : section === 'settings' ? (
                <>
                    <Panel title="SSH connection">
                        <Connection server={server} close={() => router.visit('/servers/' + server.id)} />
                    </Panel>
                    <Access audit={audits[0]} server={server.id} inventory={inventory} />
                    <Panel title="Recovery">
                        <div className="p-5">
                            <a className="quick" href={'/servers/' + server.id + '/handover'} download>
                                Download inventory and recovery guide
                            </a>
                        </div>
                    </Panel>
                </>
            ) : section === 'handover' ? (
                <Handover key={server.id + server.checkedAt} server={server.id} />
            ) : section === 'monitoring' ? (
                <Monitoring releases={releaseMarkers} server={server} inventory={inventory} />
            ) : kinds.length ? (
                <>
                    {section === 'certificates' && (
                        <>
                            <TestRenewals inventory={inventory} server={server.id} websites={websites} />
                            {inventory.some(
                                (row) =>
                                    row.kind === 'systemCron' &&
                                    row.items.some((item) => item.task === 'Certificate renewal'),
                            ) && (
                                <details className="surface">
                                    <summary className="p-4">Review scheduled certificate jobs</summary>
                                    <RenewalReview inventory={inventory} audit={audits[0]} />
                                </details>
                            )}
                        </>
                    )}
                    {section === 'security' && (
                        <p>
                            Server scans read local package lists without refreshing them. Unlock administrator access
                            before scanning to include nftables and AppArmor summaries. Verify console recovery and key
                            ownership before revoking access.
                        </p>
                    )}
                    {section === 'services' && (
                        <p>
                            Open a{' '}
                            <Link className="quick" href={'/servers/' + server.id + '/projects'}>
                                project
                            </Link>{' '}
                            to manage its linked workers.
                        </p>
                    )}
                    <AdminTasks server={server} section={section} />
                    <Manage
                        key={section}
                        server={server}
                        section={section}
                        inventory={inventory.filter((i) => kinds.includes(i.kind))}
                    />
                    {!inventory.some((i) => kinds.includes(i.kind)) && <p>Run a server scan to load this section.</p>}
                </>
            ) : (
                <>
                    {health?.issue && (
                        <p className="rounded bg-amber-50 p-3 text-amber-900">{health.issue} · Last known readings</p>
                    )}
                    {h && (
                        <>
                            <Metrics
                                items={[
                                    ['CPU', h.cpu + '%'],
                                    ['Memory', h.ram + '%'],
                                    ['Disk', h.disk + '%'],
                                    ['Load average', h.load],
                                ]}
                            />
                            <p className="text-slate-500">
                                {h.os || server.os} · {h.arch} · Uptime {Math.floor(Number(h.uptime) / 3600)} hours ·
                                Checked {time(health?.checkedAt ?? null)}
                            </p>
                        </>
                    )}
                    <Attention
                        routes={inventory.find((i) => i.kind === 'publicHTTP')}
                        attention={attention}
                        server={server.id}
                    />
                    <Panel
                        title="Recent activity"
                        action={
                            <Link className="quick" href={'/servers/' + server.id + '/projects'}>
                                View websites →
                            </Link>
                        }
                    >
                        <History
                            operations={operations.filter((o, i) => o.kind !== 'Server scan' || i === 0).slice(0, 4)}
                        />
                    </Panel>
                    <details className="surface">
                        <summary className="p-4 font-medium">Issue history</summary>
                        {inventory
                            .flatMap((row) =>
                                (row.issueHistory ?? []).map((event) => ({ ...event, section: row.kind })),
                            )
                            .sort((a, b) => Date.parse(b.at) - Date.parse(a.at))
                            .slice(0, 40)
                            .map((event, i) => (
                                <div key={i} className="flex flex-wrap gap-3 border-t border-slate-100 p-4 text-sm">
                                    <strong>{event.state}</strong>
                                    <span className="min-w-0 flex-1 break-all">
                                        {event.section} · {event.name}
                                    </span>
                                    <span>
                                        {event.expectedStatus && 'HTTP ' + event.expectedStatus + ' · '}
                                        {event.lastObserved && event.lastObserved !== event.at
                                            ? 'First seen ' +
                                              time(event.at) +
                                              ' · Last seen ' +
                                              time(event.lastObserved)
                                            : time(event.at)}
                                    </span>
                                </div>
                            ))}
                    </details>
                    <details className="surface">
                        <summary className="p-4 font-medium">Access and technical diagnostics</summary>
                        <Diagnostics inventory={inventory} />
                    </details>
                </>
            )}
        </Shell>
    );
}

function Attention({ attention, server, routes }: { attention: Issue[]; server: number; routes?: Observation }) {
    const stale =
        !routes?.checkedAt ||
        !!routes.issue ||
        !routes.items.length ||
        Date.now() - Date.parse(routes.checkedAt) > 900000;
    const down = routes?.items.filter((r) => r.state !== 'Healthy') ?? [];
    const issues = attention
        .filter((i) => i.check !== 'administrator')
        .map((i) => [i.check, i.detail, i.tab, i.nextAction, i.severity]);
    if (!issues.length && !routes?.items.length) return null;
    return (
        <Panel
            title={issues.length ? 'Checks to review' : 'Website health'}
            action={
                <Link className="quick" href={'/servers/' + server + '/projects'}>
                    {stale ? 'Check routes' : (routes?.items.length ?? 0) - down.length + ' healthy routes'} →
                </Link>
            }
        >
            {issues.map(([label, info, tab, action, severity], index) => (
                <div
                    key={label + index}
                    className="flex flex-wrap items-center justify-between gap-3 border-t border-slate-100 p-4"
                >
                    <div className="min-w-0 flex-1 basis-52 break-words">
                        <strong>{label}</strong> <IssueBadge severity={severity} />
                        <p className="text-sm text-slate-500">{info}</p>
                    </div>
                    {tab === 'overview' ? (
                        <Scan server={server} />
                    ) : (
                        <Link className="quick" href={'/servers/' + server + '?tab=' + tab}>
                            {action} →
                        </Link>
                    )}
                </div>
            ))}
            {!issues.length && !stale && !down.length && (
                <p className="p-4 text-teal-700">All checked public routes are responding.</p>
            )}
        </Panel>
    );
}

function TestRenewals({
    inventory,
    websites,
    server,
}: {
    inventory: Observation[];
    websites: Record<string, number>;
    server: number;
}) {
    const certs = inventory.find((x) => x.kind === 'certificates');
    const [message, setMessage] = useState('');
    const [busy, setBusy] = useState(false);
    const hosts = Object.keys(websites).filter((domain) =>
        certs?.items.some((c) => c.domains?.split(' ').includes(domain) && c.renewal === 'Certbot deploy hook'),
    );
    const [host, select] = useState('');
    if (!hosts.length || certs?.issue) return null;
    return (
        <Panel title="Test automatic renewal">
            <div className="space-y-3 p-4">
                <p>
                    Use a staging certificate to test validation. Your live certificate stays in place. Harbor checks
                    the timer and served names during the next scan.
                </p>
                <div className="flex flex-wrap gap-3">
                    <select
                        className="flex-1"
                        aria-label="Certificate to test"
                        value={host}
                        disabled={busy}
                        onChange={(e) => {
                            select(e.target.value);
                            setMessage('');
                        }}
                    >
                        <option value="">Select a website…</option>
                        {hosts.map((name) => (
                            <option key={name}>{name}</option>
                        ))}
                    </select>
                    <button
                        disabled={busy || !websites[host]}
                        onClick={async () => {
                            setBusy(true);
                            setMessage(await administer(server, 'renewal', websites[host]));
                            setBusy(false);
                        }}
                    >
                        {busy ? 'Testing…' : 'Test renewal'}
                    </button>
                </div>
                <p role="status">{message}</p>
            </div>
        </Panel>
    );
}
