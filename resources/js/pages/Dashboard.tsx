import { Link } from '@inertiajs/react';
import Inventory, { type InventoryProps } from '../components/Inventory';
import { Badge, IssueBadge, Metrics, Panel, time } from '../components/Resources';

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
    issues,
    releases,
    domains,
    ...props
}: InventoryProps & { issues: Record<number, Issue[]>; releases: Release[] | null; domains: Record<number, string> }) {
    const servers = props.servers ?? [];
    const rows = servers.flatMap((server) => (issues[server.id] ?? []).map((issue) => ({ ...issue, server })));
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
