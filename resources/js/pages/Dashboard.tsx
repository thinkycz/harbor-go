import { Link } from '@inertiajs/react';
import Inventory, { type InventoryProps } from '../components/Inventory';
import { Badge, IssueBadge, Metrics, Panel, time } from '../components/Resources';

type Finding = { title: string; detail: string; nextAction: string; url: string };
type Insights = {
    attention: Finding[] | null;
    maintenance: Finding[] | null;
    incidents:
        | { resource: string; evidence: string[]; possibleCause: string; nextAction: string; url: string }[]
        | null;
    progress: {
        sites: number;
        routes: number;
        active: boolean;
        hours: number;
        archives: number;
        renewed: number;
        certificates: number;
    };
};
function Findings({ items }: { items: Finding[] }) {
    return items.map((item, i) => (
        <Link
            key={i}
            href={item.url}
            className="flex flex-wrap items-center justify-between gap-3 border-t border-slate-100 px-5 py-3 hover:bg-slate-50"
        >
            <div className="min-w-0 flex-1 basis-52 wrap-anywhere">
                <strong>{item.title}</strong>
                <p className="text-sm text-slate-500">{item.detail}</p>
            </div>
            <span className="quick">{item.nextAction} →</span>
        </Link>
    ));
}
type Issue = { check: string; detail: string; severity: string; tab: string; nextAction: string };
type Release = {
    id: number;
    operationId: number;
    projectId: number;
    revision: string;
    status: string;
    createdAt: string;
};
export default function Dashboard({
    insights,
    issues,
    releases,
    domains,
    ...props
}: InventoryProps & {
    insights: Record<number, Insights>;
    issues: Record<number, Issue[]>;
    releases: Release[] | null;
    domains: Record<number, string>;
}) {
    const servers = props.servers ?? [];
    const rows = servers.flatMap((server) => (issues[server.id] ?? []).map((issue) => ({ ...issue, server })));
    const decisions = servers.flatMap((server) =>
        (insights[server.id]?.attention ?? [])
            .filter((f) => !rows.some((r) => r.server.id === server.id && r.detail === f.detail))
            .map((f) => ({ ...f, title: servers.length > 1 ? server.name + ' · ' + f.title : f.title })),
    );
    const urgent = rows.filter((i) => ['warning', 'critical'].includes(i.severity));
    const groups = [
        ['Needs attention', urgent],
        ['Requires confirmation', rows.filter((i) => i.severity === 'needs_confirmation')],
        ['Inventory and access', rows.filter((i) => ['waiting', 'unknown'].includes(i.severity))],
    ] as const;
    return (
        <Inventory
            {...props}
            overview={
                <>
                    <Metrics
                        items={[
                            ['Servers', String(servers.length)],
                            ['Websites', String(Object.values(props.counts).reduce((a, b) => a + b, 0))],
                            ['Needs attention', String(urgent.length)],
                        ]}
                    />
                    {groups.map(
                        ([title, list]) =>
                            list.length > 0 && (
                                <Panel key={title} title={title}>
                                    {list.map((i, index) => (
                                        <Link
                                            key={index}
                                            href={'/servers/' + i.server.id + '?tab=' + i.tab}
                                            className="flex flex-wrap items-center justify-between gap-4 border-t border-slate-100 px-5 py-4 hover:bg-slate-50"
                                        >
                                            <div className="min-w-0 flex-1 basis-52 break-words">
                                                <strong>
                                                    {i.server.name} ·{' '}
                                                    {i.check === 'administrator' ? 'Administrator access' : i.check}
                                                </strong>{' '}
                                                <IssueBadge severity={i.severity} />
                                                <p className="text-sm text-slate-500">{i.detail}</p>
                                            </div>
                                            <span className="quick">{i.nextAction} →</span>
                                        </Link>
                                    ))}
                                </Panel>
                            ),
                    )}
                    {decisions.length > 0 && (
                        <Panel title="Ready for review">
                            <Findings items={decisions} />
                        </Panel>
                    )}
                    {servers.map((server) => {
                        const report = insights[server.id];
                        if (!report?.progress.sites) return null;
                        const p = report.progress;
                        const url = '/servers/' + server.id + '?tab=handover';
                        return (
                            <Panel
                                key={server.id}
                                title={server.name + ' · Operational health'}
                                action={
                                    <Link className="quick" href={url}>
                                        View checks →
                                    </Link>
                                }
                            >
                                <div className="grid gap-4 px-5 py-4 text-sm sm:grid-cols-3">
                                    <div>
                                        <strong>{p.active ? p.routes + ' monitored routes' : 'Monitoring'}</strong>
                                        <p className="text-slate-500">
                                            {p.active
                                                ? p.hours >= 168
                                                    ? 'Seven days verified'
                                                    : p.hours + ' of 168 healthy hours'
                                                : 'Check current coverage'}
                                        </p>
                                    </div>
                                    <div>
                                        <strong>Certificate renewals</strong>
                                        <p className="text-slate-500">
                                            {p.certificates
                                                ? p.renewed + ' of ' + p.certificates + ' observed'
                                                : 'Waiting for inventory'}
                                        </p>
                                    </div>
                                    <div>
                                        <strong>Archive restores</strong>
                                        <p className="text-slate-500">
                                            {p.archives} of {p.sites} tested
                                        </p>
                                    </div>
                                </div>
                                {!!report.incidents?.length && (
                                    <details className="px-5 pb-3 text-sm">
                                        <summary className="cursor-pointer">Investigate current incidents</summary>
                                        {report.incidents.map((i) => (
                                            <div key={i.resource} className="my-3 wrap-anywhere">
                                                <strong>{i.resource}</strong>
                                                <p>{i.evidence.join(' · ')}</p>
                                                <p>{i.possibleCause}</p>
                                                <Link className="quick" href={i.url}>
                                                    {i.nextAction} →
                                                </Link>
                                            </div>
                                        ))}
                                    </details>
                                )}
                                {!!report.maintenance?.length && (
                                    <details>
                                        <summary className="cursor-pointer border-t border-slate-100 px-5 py-3 text-sm">
                                            Maintenance and recovery · {report.maintenance.length}
                                        </summary>
                                        <Findings items={report.maintenance} />
                                    </details>
                                )}
                            </Panel>
                        );
                    })}
                    {!!releases?.length && (
                        <Panel
                            title="Recent deployments"
                            action={
                                <Link className="quick" href="/operations">
                                    Activity →
                                </Link>
                            }
                        >
                            {releases.map((r) => (
                                <Link
                                    className="flex flex-wrap items-center gap-3 border-t border-slate-100 px-5 py-3 hover:bg-slate-50"
                                    href={'/operations/' + r.operationId}
                                    key={r.id}
                                >
                                    <Badge state={r.status} />
                                    <strong>{domains[r.projectId] || 'Website #' + r.projectId}</strong>
                                    <code>{r.revision.slice(0, 8)}</code>
                                    <span className="ml-auto text-sm text-slate-500">{time(r.createdAt)}</span>
                                </Link>
                            ))}
                        </Panel>
                    )}
                </>
            }
        />
    );
}
