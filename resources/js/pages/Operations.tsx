import { useState } from 'react';
import { Link } from '@inertiajs/react';
import { type Task, duration } from '../components/LiveActivity';
import Shell from '../layouts/Shell';
import { History, Panel, useRefresh, type Machine, type Operation } from '../components/Resources';

export default function Operations({
    operations,
    servers,
    tasks,
}: {
    tasks: Task[];
    operations: Operation[];
    servers: Machine[];
}) {
    const [server, setServer] = useState('');
    const [search, setSearch] = useState('');
    const [status, setStatus] = useState('');
    useRefresh(
        2000,
        tasks.some((t) => !t.finished) ||
            operations.some(
                (o) =>
                    ['running', 'queued'].includes(o.status) ||
                    (o.status === 'unknown' && ['Deploy', 'Rollback'].includes(o.kind)),
            ),
    );
    return (
        <Shell title="Activity" subtitle="Deployment history, server scans and management actions">
            <div className="grid gap-3 sm:grid-cols-[1fr_auto_auto]">
                <input
                    aria-label="Search activity"
                    placeholder="Search action, server or project"
                    value={search}
                    onChange={(e) => setSearch(e.target.value)}
                />
                <select aria-label="Server" value={server} onChange={(e) => setServer(e.target.value)}>
                    <option value="">All servers</option>
                    {servers.map((s) => (
                        <option key={s.id} value={s.id}>
                            {s.name}
                        </option>
                    ))}
                </select>
                <select
                    aria-label="Result"
                    className="max-w-40"
                    value={status}
                    onChange={(e) => setStatus(e.target.value)}
                >
                    <option value="">All results</option>
                    {[
                        ...new Set([
                            ...operations.map((o) => o.status),
                            ...tasks.map((t) => t.events.at(-1)?.status || 'unknown'),
                        ]),
                    ].map((s) => (
                        <option key={s}>{s}</option>
                    ))}
                </select>
            </div>
            {tasks.length > 0 && (
                <Panel title="Recent tasks">
                    <div className="max-h-80 divide-y divide-slate-200 overflow-auto">
                        {tasks
                            .filter(
                                (t) =>
                                    (!server || Number(server) === t.serverId) &&
                                    (!status || status === t.events.at(-1)?.status) &&
                                    [t.actor, t.title, servers.find((s) => s.id === t.serverId)?.name]
                                        .join(' ')
                                        .toLowerCase()
                                        .includes(search.toLowerCase()),
                            )
                            .map((t) => {
                                const last = t.events.at(-1);
                                const home = '/servers/' + t.serverId;
                                const backup = /backup|back up|restore/i.test(t.title);
                                return (
                                    <details className="px-5 py-3" key={t.id}>
                                        <summary className="cursor-pointer">
                                            <span className="float-right text-xs tabular-nums">
                                                {last?.status} ·{' '}
                                                {duration(
                                                    (t.finished ? Date.parse(t.finished) : Date.now()) -
                                                        Date.parse(t.started),
                                                )}
                                            </span>
                                            <strong>{t.title}</strong>
                                            <div className="text-xs text-slate-500">
                                                {servers.find((s) => s.id === t.serverId)?.name} · {t.actor} ·{' '}
                                                {new Date(t.started).toLocaleString()} · {last?.stage}
                                            </div>
                                        </summary>
                                        <ol className="my-3 space-y-1 text-sm">
                                            {t.events.map((e, i) => (
                                                <li key={i}>
                                                    <time className="mr-3 tabular-nums">
                                                        {new Date(e.at).toLocaleTimeString()}
                                                    </time>
                                                    {e.stage}
                                                </li>
                                            ))}
                                        </ol>
                                        {t.nextAction && <p>{t.nextAction}</p>}
                                        <Link
                                            className="text-teal-700"
                                            href={
                                                t.operationId
                                                    ? '/operations/' + t.operationId
                                                    : home + (backup ? '/backups' : '')
                                            }
                                        >
                                            {t.operationId
                                                ? 'Review operation'
                                                : backup
                                                  ? 'Check snapshots'
                                                  : 'Review server'}
                                        </Link>
                                    </details>
                                );
                            })}
                    </div>
                </Panel>
            )}
            <Panel title="History">
                <History
                    operations={operations.filter(
                        (o) =>
                            (!server || o.serverId === Number(server)) &&
                            (!status || o.status === status) &&
                            [o.kind, o.target, o.summary, servers.find((s) => s.id === o.serverId)?.name]
                                .join(' ')
                                .toLowerCase()
                                .includes(search.toLowerCase()),
                    )}
                />
            </Panel>
        </Shell>
    );
}
