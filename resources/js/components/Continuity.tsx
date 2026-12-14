import { usePage } from '@inertiajs/react';
import { administer } from './AdminTasks';
import MonitorSettings from './MonitorSettings';
import { useState } from 'react';
import { Badge, Metrics, Panel, time, type Observation, type Operation, type Machine } from './Resources';
import Diagnostics from './Diagnostics';

export function TerminalJob({
    server,
    job,
    snapshot,
}: {
    server: number;
    job: 'backup' | 'verify' | 'monitor' | 'audit';
    snapshot?: string;
}) {
    const [status, setStatus] = useState('Copy command');
    const { cli } = usePage<{ cli: string }>().props;
    const command =
        cli +
        ' ' +
        (job === 'audit' ? 'server:audit' : 'server:continuity --job=' + job) +
        ' --server=' +
        server +
        (snapshot ? ' --snapshot=' + snapshot : '');
    return (
        <div className="flex flex-wrap items-center justify-between gap-2 rounded-lg bg-slate-50 p-3">
            <code className="min-w-0 flex-1 break-all text-xs">{command}</code>
            <button
                type="button"
                className="quick"
                onClick={async () => {
                    try {
                        await navigator.clipboard.writeText(command);
                        setStatus('Copied');
                    } catch {
                        setStatus('Select command to copy');
                    }
                }}
            >
                {status}
            </button>
        </div>
    );
}

export function Access({ server, inventory, audit }: { server: number; inventory: Observation[]; audit?: Operation }) {
    const diagnostics = inventory.find((r) => r.kind === 'diagnostics');
    return (
        <Panel title="Administrative access">
            <div className="space-y-4 p-5">
                <p>Unlock administrator access once to scan private catalogs and run reviewed actions.</p>
                <RunCheck server={server} task="audit" />
                {audit ? (
                    <details>
                        <summary>Last verified administrator session · {time(audit.finishedAt)}</summary>
                        {audit.steps.map((item, i) => (
                            <div key={i} className="flex flex-wrap justify-between border-b border-slate-100 py-2">
                                <strong>{item.name}</strong>
                                <span>{item.detail}</span>
                            </div>
                        ))}
                    </details>
                ) : (
                    <p>No saved audit yet. Run the command above and refresh this page.</p>
                )}
                <dl className="divide-y divide-slate-100">
                    {['health', 'rootCron', 'mysql', 'postgresql'].map((kind, i) => {
                        const row = inventory.find((r) => r.kind === kind);
                        const status = diagnostics?.items.find((v) => v.name.toLowerCase() === kind);
                        return (
                            <div key={kind} className="flex flex-wrap justify-between gap-2 py-3">
                                <dt>
                                    {['SSH health check', 'Root schedules', 'MySQL catalog', 'PostgreSQL catalog'][i]}
                                </dt>
                                <dd>
                                    {row?.issue ||
                                        (!row?.checkedAt
                                            ? 'Unchecked'
                                            : status?.state === 'Unused'
                                              ? 'Unused'
                                              : kind === 'health'
                                                ? time(row.checkedAt)
                                                : row.items.length + ' observed')}
                                </dd>
                            </div>
                        );
                    })}
                    <div className="flex flex-wrap justify-between gap-2 py-3">
                        <dt>Provider recovery</dt>
                        <dd>Verify directly in the provider console</dd>
                    </div>
                </dl>
                <p className="text-xs text-slate-500">
                    The audit does not grant access to the web app. Verify an independent console login and SSH recovery
                    before changing credentials.
                </p>
            </div>
        </Panel>
    );
}

function UsageChart({
    name,
    history,
    field,
    releases,
}: {
    name: string;
    history: number[][];
    field: number;
    releases: Operation[];
}) {
    const rows = history.filter((row) => row.length > field);
    const values = rows.map((row) => row[field]);
    const scale = name === 'Load' ? Math.max(1, ...values) : 100;
    const span = Math.max(1, rows.at(-1)![0] - rows[0][0]);
    const path = rows
        .map(
            (row, i) =>
                (!i || row[0] - rows[i - 1][0] > 900 ? 'M' : 'L') +
                ((300 * (row[0] - rows[0][0])) / span).toFixed(2) +
                ' ' +
                (100 - (row[field] / scale) * 100).toFixed(2),
        )
        .join(' ');

    return (
        <Panel
            title={name}
            action={
                <strong>
                    {values.at(-1)}
                    {name === 'Load' ? '' : '%'}
                </strong>
            }
        >
            <div className="p-4">
                <svg
                    className="h-28 w-full"
                    viewBox="0 0 300 100"
                    preserveAspectRatio="none"
                    role="img"
                    aria-label={name + ' usage over the last ' + values.length + ' samples'}
                >
                    {[25, 50, 75].map((y) => (
                        <path key={y} d={'M0 ' + y + ' H300'} stroke="#e2e8f0" />
                    ))}
                    {releases.map((op) => {
                        const x = (300 * (Date.parse(op.createdAt) / 1000 - rows[0][0])) / span;
                        return x >= 0 && x <= 300 ? (
                            <line
                                key={op.id}
                                x1={x}
                                x2={x}
                                y1="0"
                                y2="100"
                                stroke="currentColor"
                                className="text-blue-500"
                                strokeDasharray="3 3"
                            >
                                <title>{op.kind + ' · ' + op.target + ' · ' + time(op.createdAt)}</title>
                            </line>
                        ) : null;
                    })}
                    <path d={path} stroke="currentColor" className="text-teal-700" strokeWidth="1.5" fill="none" />
                </svg>
                <p className="text-xs text-slate-500">{values.length} samples · Five-minute timer</p>
            </div>
        </Panel>
    );
}

export function Monitoring({
    server,
    inventory,
    releases,
}: {
    server: Machine;
    inventory: Observation[];
    releases: Operation[];
}) {
    const row = inventory.find((r) => r.kind === 'monitoring');
    const report = row?.items.find((i) => i.name === 'Monitor');
    const [hours, range] = useState(24);
    const samples: number[][] = JSON.parse(report?.history || '[]');
    const history = samples.filter((row) => row[0] >= (samples.at(-1)?.[0] || 0) - hours * 3600);
    const incidents: number[][] = JSON.parse(report?.incidents || '[]');
    const local = report?.mode === 'local';
    const timer = inventory
        .find((r) => r.kind === 'diagnostics' && !r.issue)
        ?.items.find((i) => i.name === 'Harbor monitor');
    const disabled = timer?.state === 'Disabled';
    const routes = row?.items.filter((i) => i.host) ?? [];
    const stale = row?.issue || !report || Date.now() - Number(report.checked) * 1000 > 900000;
    return (
        <>
            <Panel
                title="Server monitoring"
                action={
                    <Badge
                        state={
                            disabled
                                ? 'Disabled'
                                : report
                                  ? stale
                                      ? 'Stale'
                                      : report.state
                                  : 'Waiting for first check'
                        }
                    />
                }
            >
                <div className="space-y-4 p-5">
                    {row?.issue && <p role="alert">{row.issue}</p>}
                    {report ? (
                        <>
                            <p>
                                Last sample {time(new Date(Number(report.checked) * 1000).toISOString())} ·{' '}
                                {local ? 'Server only' : 'External heartbeat ' + report.heartbeat.toLowerCase()}
                            </p>
                            <Metrics
                                items={[
                                    ['Routes', report.routes],
                                    ['Workers', report.workers],
                                    ['Schedulers', report.schedulers],
                                    ['Services', report.services || '0'],
                                    ['Open alerts', report.alerts ?? String(history.at(-1)?.[3] ?? 0)],
                                ]}
                            />
                            <div>
                                <p>
                                    {stale
                                        ? 'Waiting for a fresh monitoring sample'
                                        : report.state === 'Healthy'
                                          ? 'All configured checks passed'
                                          : 'Latest monitoring sample'}
                                </p>
                            </div>
                            {row?.items
                                .filter((i) => i.detail)
                                .map((item) => (
                                    <p
                                        key={item.name}
                                        className={
                                            stale
                                                ? 'text-slate-500'
                                                : item.severity === 'critical'
                                                  ? 'text-red-800'
                                                  : item.severity === 'warning'
                                                    ? 'text-amber-800'
                                                    : 'text-slate-600'
                                        }
                                    >
                                        {item.detail}
                                    </p>
                                ))}
                        </>
                    ) : (
                        <p>
                            {disabled
                                ? 'Scheduled monitoring is off. Configure checks below to enable it.'
                                : 'Waiting for the first check. Configure monitoring below or refresh the server.'}
                        </p>
                    )}
                    {!disabled && <RunCheck server={server.id} task="monitor" />}
                </div>
            </Panel>
            <p className="text-sm text-slate-600">
                Server-only monitoring cannot notify you of a complete outage. Refresh after reconnecting to see gaps.
                Harbor saves backups on this Mac before deployment.
            </p>
            {!!routes.length && (
                <Panel title="Availability · last 30 days">
                    <div className="divide-y divide-slate-100 px-5">
                        {routes.map((r) => (
                            <div key={r.name} className="flex flex-wrap justify-between gap-2 py-3">
                                <strong>{r.name}</strong>
                                {r.observedStatus && (
                                    <span>
                                        HTTP {r.observedStatus} ·{' '}
                                        {r.review
                                            ? 'Review redirect'
                                            : r.observedStatus === r.expectedStatus && r.observedStatus.startsWith('3')
                                              ? 'Expected redirect'
                                              : 'Expected ' + r.expectedStatus}
                                    </span>
                                )}
                                <span>
                                    {r.uptime}% · {r.samples} checks ·{' '}
                                    {r.latency ? r.latency + ' ms average' : 'No response'}
                                </span>
                            </div>
                        ))}
                    </div>
                </Panel>
            )}
            <MonitorSettings key={server.id} server={server} inventory={inventory} />
            {samples.length > 0 && (
                <div className="flex items-center gap-2">
                    <span className="mr-auto text-slate-500">
                        {releases.length > 0 && 'Dashed lines mark deployments and rollbacks · '}
                        {history.length} available samples ·{' '}
                        {history.length ? new Date(history[0][0] * 1000).toLocaleString() : ''} onward
                    </span>
                    {[1, 24, 168, 720].map((h) => (
                        <button
                            key={h}
                            disabled={h > 24 && samples.at(-1)![0] - samples[0][0] < h * 3600 - 900}
                            className={h === hours ? 'primary' : ''}
                            aria-pressed={h === hours}
                            onClick={() => range(h)}
                        >
                            {h >= 168 ? h / 24 + 'd' : h + 'h'}
                        </button>
                    ))}
                </div>
            )}
            {history.length > 0 && (
                <div className="grid gap-4 md:grid-cols-2">
                    <UsageChart releases={releases} name="Disk" history={history} field={1} />
                    <UsageChart releases={releases} name="Memory" history={history} field={2} />
                    {history.some((s) => s.length > 4) && (
                        <UsageChart releases={releases} name="CPU" history={history} field={4} />
                    )}
                    {history.some((s) => s.length > 5) && (
                        <UsageChart releases={releases} name="Load" history={history} field={5} />
                    )}
                </div>
            )}
            {incidents.length > 0 && (
                <Panel title="Incident history">
                    <div className="divide-y divide-slate-100 px-5">
                        {incidents
                            .slice()
                            .reverse()
                            .map(([stamp, count], i) => (
                                <p key={stamp + '-' + i} className="py-3">
                                    {time(new Date(stamp * 1000).toISOString())} ·{' '}
                                    {count ? count + ' active alerts' : 'Recovered'}
                                </p>
                            ))}
                    </div>
                </Panel>
            )}
            <Diagnostics inventory={inventory} />
        </>
    );
}

function RunCheck({ server, task }: { server: number; task: string }) {
    const [message, set] = useState('');
    return (
        <div>
            <button
                disabled={message === 'Checking…'}
                onClick={async () => {
                    set('Checking…');
                    set(await administer(server, task));
                }}
            >
                {task === 'audit' ? 'Check administrator access' : 'Run monitoring check'}
            </button>
            <p role="status">{message}</p>
        </div>
    );
}
