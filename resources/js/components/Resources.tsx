import { unlock, useSudoState } from './SudoSession';
import Certificates from './Certificates';
import { Link, router } from '@inertiajs/react';
import { RefreshCw, CheckCircle2, CircleAlert, CircleX, Clock3, Info, LoaderCircle } from 'lucide-react';
import type { ReactNode } from 'react';
import { useEffect, useState } from 'react';

export interface Machine {
    id: number;
    name: string;
    host: string;
    username: string;
    port: number;
    remoteUser: string;
    environment: string;
    os: string;
    checkedAt: string;
}
export type Item = Record<string, string>;
export interface Observation {
    id: number;
    serverId: number;
    kind: string;
    checkedAt: string | null;
    issue: string;
    items: Item[];
    issueHistory?: { name: string; state: string; at: string; lastObserved?: string; expectedStatus?: string }[];
    missing: { nativeId: string; lastSeen: string; resolution?: string }[];
}
export interface Operation {
    id: number;
    serverId: number;
    kind: string;
    target: string;
    status: string;
    summary: string;
    createdAt: string;
    startedAt: string | null;
    finishedAt: string | null;
    steps: { name: string; status: string; detail: string; at: string }[];
}
export interface Project {
    updatedAt: string;
    id: number;
    serverId: number;
    name: string;
    root: string;
    kind: string;
    owner: string;
    domain: string;
    repo: string;
    branch: string;
    links: Item;
    settings: Item;
}
export function time(value: string | null) {
    return value ? new Date(value).toLocaleString() : 'Never';
}
export function IssueBadge({ severity }: { severity: string }) {
    const labels: Record<string, string> = {
        critical: 'Critical',
        warning: 'Warning',
        needs_confirmation: 'Needs confirmation',
        unknown: 'Unknown',
        waiting: 'Waiting',
    };
    return <Badge state={labels[severity] ?? 'Information'} />;
}
export function Badge({ state }: { state: string }) {
    const [tone, Icon] = statusStyle(state);
    return (
        <span
            className={'inline-flex items-center gap-1 rounded-full px-2 py-1 text-xs font-medium capitalize ' + tone}
        >
            <Icon size={13} aria-hidden="true" />
            {state}
        </span>
    );
}
function statusStyle(state: string): [string, typeof Info] {
    if (
        [
            'success',
            'active',
            'Online',
            'Healthy',
            'Configured',
            'Enabled',
            'RUNNING',
            'Installed',
            'Verified',
        ].includes(state)
    )
        return ['bg-emerald-50 text-emerald-800', CheckCircle2];
    if (['Offline', 'Inaccessible', 'failed', 'Failed', 'FATAL', 'Critical', 'Expired', 'critical'].includes(state))
        return ['bg-red-50 text-red-800', CircleX];
    if (['warning', 'Warning', 'Degraded'].includes(state)) return ['bg-amber-50 text-amber-900', CircleAlert];
    if (['running', 'Running', 'Checking…', 'verifying'].includes(state))
        return ['bg-blue-50 text-blue-800', LoaderCircle];
    if (['queued', 'Waiting', 'Pending', 'Stale', 'Waiting for evidence'].includes(state))
        return ['bg-slate-100 text-slate-600', Clock3];
    return ['bg-slate-100 text-slate-600', Info];
}
export function Panel({ title, children, action }: { title: string; children: ReactNode; action?: ReactNode }) {
    return (
        <section className="overflow-hidden rounded-xl border border-slate-200 bg-panel shadow-xs">
            <div className="flex flex-wrap items-center justify-between gap-2 border-b border-slate-100 px-5 py-3">
                <h2 className="font-semibold">{title}</h2>
                {action}
            </div>
            {children}
        </section>
    );
}
export function Scan({ server, privileged = false }: { server: number; privileged?: boolean }) {
    const state = useSudoState();
    const [busy, wait] = useState(false);
    const [message, setMessage] = useState('');
    async function scan() {
        wait(true);
        setMessage('');
        try {
            if (privileged) await unlock(server);
            router.post(
                '/servers/' + server + '/scans',
                {},
                { onFinish: () => wait(false), onError: () => setMessage('Check the server connection and retry.') },
            );
        } catch {
            setMessage('Unlock cancelled or expired. Try again when ready.');
            wait(false);
        }
    }
    return (
        <>
            <button className="primary" onClick={scan} disabled={busy}>
                <RefreshCw />
                {busy ? 'Checking…' : privileged && state !== 'unlocked' ? 'Unlock sudo and scan' : 'Scan server'}
            </button>
            {message && <span role="alert">{message}</span>}
        </>
    );
}
export function useRefresh(ms: number, enabled = true, health?: number) {
    useEffect(() => {
        if (!enabled) return;
        let loading = false;
        const timer = setInterval(() => {
            if ((document.hidden && health) || loading) return;
            loading = true;
            const onFinish = () => {
                loading = false;
            };
            if (health) router.post('/servers/' + health + '/health', {}, { preserveScroll: true, onFinish });
            else router.reload({ onFinish });
        }, ms);
        return () => clearInterval(timer);
    }, [ms, enabled, health]);
}
export function History({ operations }: { operations: Operation[] }) {
    return operations.length ? (
        <div className="overflow-auto">
            <table>
                <thead>
                    <tr>
                        {['Action', 'Target', 'Status', 'Started', 'Result'].map((h) => (
                            <th key={h}>{h}</th>
                        ))}
                    </tr>
                </thead>
                <tbody>
                    {operations.map((o) => (
                        <tr key={o.id}>
                            <td>
                                <Link className="text-teal-700" href={'/operations/' + o.id}>
                                    {o.kind} #{o.id}
                                </Link>
                            </td>
                            <td>{o.target}</td>
                            <td>
                                <Badge state={o.status} />
                            </td>
                            <td>{time(o.startedAt ?? o.createdAt)}</td>
                            <td>{o.summary || '—'}</td>
                        </tr>
                    ))}
                </tbody>
            </table>
        </div>
    ) : (
        <p className="p-5 text-slate-500">No operations yet.</p>
    );
}
export function Metrics({ items }: { items: [string, string | number][] }) {
    return (
        <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
            {items.map(([label, value]) => (
                <div key={label} className="rounded-xl border border-slate-200 bg-panel px-5 py-4">
                    <p className="text-xs font-medium text-slate-500">{label}</p>
                    <p className="mt-1 text-lg font-semibold tabular-nums">{value}</p>
                </div>
            ))}
        </div>
    );
}
export function InventoryTable({ obs, controls }: { obs: Observation; controls?: (item: Item) => ReactNode }) {
    const [query, setQuery] = useState('');
    const labels: Record<string, string> = {
        nginx: 'Website domains',
        security: 'Ubuntu security and SSH access',
        maintenance: 'System maintenance',
        runtimes: 'Installed runtimes',
        mysql: 'MySQL',
        postgresql: 'PostgreSQL',
        systemd: 'System services',
        supervisor: 'Supervisor workers',
        systemCron: 'System schedules',
        rootCron: 'Root schedules',
        cron: 'User schedules',
        projectCron: 'Project schedules',
        certificates: 'Certificates',
    };
    const label = labels[obs.kind] ?? obs.kind;
    const rows = obs.items.filter((row) => Object.values(row).join(' ').toLowerCase().includes(query.toLowerCase()));
    const locked = obs.issue === 'Requires sudo' || obs.issue === 'Noninteractive sudo denied';
    const missing = (obs.missing || []).filter((i) => !i.resolution || !!obs.issue);
    const retired = (obs.missing || []).filter((i) => i.resolution && !obs.issue);
    const certificates = obs.kind === 'certificates';
    if (certificates) rows.sort((a, b) => (a.expires || '').localeCompare(b.expires || ''));
    const nginx = obs.kind === 'nginx';
    const disabled = (row: Item) => nginx && row.state === 'Disabled';
    const fallback = (row: Item) => nginx && row.state === 'Enabled' && row.domains?.trim() === '_';
    const visible = rows.filter((row) => !disabled(row) && !fallback(row));
    const count = nginx ? obs.items.filter((row) => !disabled(row) && !fallback(row)).length : obs.items.length;
    const renderRows = (group: Item[]) => (
        <div className="divide-y divide-slate-100">
            {group.map((row) => {
                const name = fallback(row) ? 'Catch-all' : row.domains || row.task || row.name;
                const entries = Object.entries(row).filter(
                    ([k, v]) => v && v !== name && !['identity', 'state', 'review'].includes(k),
                );
                const primary = entries.filter(([key]) =>
                    ['schedule', 'owner', 'expires', 'version', 'renewal', 'timer'].includes(key),
                );
                const more = entries.filter(
                    (e) =>
                        !primary.includes(e) &&
                        (!certificates ||
                            ![
                                'issued',
                                'renewal',
                                'lastRenewal',
                                'nextCheck',
                                'localTLS',
                                'renewalFailure',
                                'renewalHistory',
                            ].includes(e[0])),
                );
                return (
                    <div key={row.identity || row.name} className="px-5 py-4">
                        <div className="flex flex-wrap items-start justify-between gap-3">
                            <div className="min-w-0 flex-1 basis-52">
                                <div className="flex flex-wrap items-center gap-2">
                                    <strong className="break-all font-semibold text-slate-900">{name}</strong>
                                    {certificates &&
                                        row.days &&
                                        Number(row.days) <= 30 &&
                                        (Number(row.days) < 0 ? (
                                            <Badge state="Expired" />
                                        ) : (
                                            <span className="font-medium text-amber-800">Expires within 30 days</span>
                                        ))}
                                    {row.state && <Badge state={row.state} />}
                                </div>
                                <div className="mt-1 flex flex-wrap gap-x-4 gap-y-1 text-[13px] text-slate-600">
                                    {primary.map(([key, value]) => (
                                        <span className="break-all" key={key}>
                                            <span className="mr-1 capitalize text-slate-500">{key}</span>
                                            {value}
                                        </span>
                                    ))}
                                </div>
                                {row.review && <p className="mt-1 text-xs text-amber-800">{row.review}</p>}
                            </div>
                            {controls && <div className="max-w-full text-xs text-slate-500">{controls(row)}</div>}
                        </div>
                        {certificates && (
                            <details className="mt-2 text-xs">
                                <summary>Renewal history and certificate details</summary>
                                <Certificates certificate={row} time={time} />
                            </details>
                        )}
                        {more.length > 0 && (
                            <details className="mt-1 text-xs">
                                <summary className="py-1 font-medium text-teal-700">Details</summary>
                                <dl className="mt-1 grid gap-x-4 gap-y-2 rounded-lg bg-slate-50 p-3 sm:grid-cols-[auto_1fr]">
                                    {more.map(([key, value]) => (
                                        <div className="contents" key={key}>
                                            <dt className="capitalize text-slate-500">
                                                {key.replace(/([A-Z])/g, ' $1')}
                                            </dt>
                                            <dd className="break-all">{value}</dd>
                                        </div>
                                    ))}
                                </dl>
                            </details>
                        )}
                    </div>
                );
            })}
        </div>
    );
    return (
        <Panel
            title={
                locked
                    ? label + ' · ' + (obs.checkedAt ? 'Last known' : 'Access required')
                    : obs.issue && !obs.checkedAt
                      ? label
                      : label + ' · ' + count
            }
            action={<small>Last verified {time(obs.checkedAt)}</small>}
        >
            {obs.issue && !locked && (
                <p className="bg-amber-50 px-5 py-3 text-amber-900">
                    {obs.issue} {obs.checkedAt ? 'Showing cached results.' : 'No verified results.'}
                </p>
            )}
            {retired.length > 0 && (
                <details className="p-4 text-sm text-slate-500">
                    <summary>Migration history · {retired.length} retired</summary>
                    {retired.map((i) => (
                        <p className="mt-2" key={i.nativeId}>
                            {i.resolution} · {time(i.lastSeen)}
                        </p>
                    ))}
                </details>
            )}
            {missing.length > 0 && (
                <details className="bg-amber-50 px-5 py-3 text-amber-900">
                    <summary className="cursor-pointer">{missing.length} inventory changes to review</summary>
                    <p className="my-2">
                        {obs.kind === 'systemCron'
                            ? 'Scan again and compare missing jobs with the expected website schedules. Verify certificate coverage before retiring renewal jobs.'
                            : 'Scan again. Compare these entries with the current configuration before restoring or retiring them.'}
                    </p>
                    {missing.map((item) => (
                        <p key={item.nativeId} className="break-all">
                            {item.nativeId} · Last seen {time(item.lastSeen)}
                        </p>
                    ))}
                </details>
            )}
            {obs.items.length > 12 && (
                <input
                    className="m-3 max-w-56"
                    aria-label={'Filter ' + label}
                    placeholder="Filter resources"
                    value={query}
                    onChange={(e) => setQuery(e.target.value)}
                />
            )}
            {certificates && (
                <p className="px-5 pt-4 text-xs text-slate-600">
                    Origin certificates by expiration date. A scheduled check does not confirm renewal.
                </p>
            )}
            {rows.length ? (
                <>
                    {renderRows(visible)}
                    {nginx &&
                        [
                            {
                                title: 'Disabled configurations',
                                detail: 'Saved nginx files with no matching enabled site. These entries are kept for reference and recovery.',
                                items: rows.filter(disabled),
                            },
                            {
                                title: 'Default routing',
                                detail: 'The catch-all handles requests for unrecognized hostnames.',
                                items: rows.filter(fallback),
                            },
                        ].map(
                            (g) =>
                                g.items.length > 0 && (
                                    <details
                                        key={g.title}
                                        className="border-t border-slate-200"
                                        open={query.trim() !== ''}
                                    >
                                        <summary className="cursor-pointer px-5 py-4 text-sm font-medium">
                                            {g.title} · {g.items.length}
                                        </summary>
                                        <p className="px-5 pb-2 text-sm text-slate-500">{g.detail}</p>
                                        {renderRows(g.items)}
                                    </details>
                                ),
                        )}
                </>
            ) : (
                !obs.issue && (
                    <p className="p-4 text-slate-500">
                        {obs.kind === 'rootCron' && !query && obs.checkedAt
                            ? 'Root crontab is empty.'
                            : 'No matching resources.'}
                    </p>
                )
            )}
        </Panel>
    );
}
