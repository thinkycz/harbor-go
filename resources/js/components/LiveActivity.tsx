import { unlock } from './SudoSession';
import { postLocal } from './Manage';
import { Link } from '@inertiajs/react';
import { useEffect, useState } from 'react';
import { Activity, CheckCircle2, ChevronDown, ChevronUp, CircleAlert, LoaderCircle, X } from 'lucide-react';

type EventRow = { at: string; stage: string; status: string };
export type Task = {
    cancellable?: boolean;
    nextAction?: string;
    id: string;
    actor: string;
    serverId: number;
    operationId: number;
    title: string;
    started: string;
    finished?: string;
    events: EventRow[];
};
let cached: Task[] = [];
const hidden = new Set<string>();
let collapsed = false;
export function duration(ms: number) {
    const seconds = Math.max(0, Math.floor(ms / 1000));
    return Math.floor(seconds / 60) + ':' + String(seconds % 60).padStart(2, '0');
}
export default function LiveActivity({ server }: { server?: { id: number; name: string } }) {
    const [tasks, setTasks] = useState(cached);
    const [now, tick] = useState(Date.now);
    const [open, expand] = useState(!collapsed);
    const [offline, disconnect] = useState(false);
    useEffect(() => {
        const controller = new AbortController();
        let timer: number;
        async function refresh() {
            try {
                const response = await fetch('/activity/live', { signal: controller.signal, cache: 'no-store' });
                if (!response.ok) throw Error();
                const rows: Task[] = await response.json();
                if (!Array.isArray(rows)) throw Error();
                if (controller.signal.aborted) return;
                if (rows.some((t) => !cached.some((c) => c.id === t.id) && !t.finished)) {
                    collapsed = false;
                    expand(true);
                }
                cached = rows;
                setTasks(rows);
                disconnect(false);
            } catch {
                if (!controller.signal.aborted) disconnect(true);
            } finally {
                if (!controller.signal.aborted) {
                    tick(Date.now());
                    timer = window.setTimeout(refresh, 1000);
                }
            }
        }
        void refresh();
        return () => {
            controller.abort();
            window.clearTimeout(timer);
        };
    }, []);
    const visible = tasks
        .filter(
            (t) =>
                !hidden.has(t.id) &&
                (!t.finished ||
                    (t.events.at(-1)?.status === 'blocked' &&
                        !tasks.some(
                            (other) =>
                                other.serverId === t.serverId &&
                                other.title === t.title &&
                                Date.parse(other.started) > Date.parse(t.started),
                        )) ||
                    ['unknown', 'failed'].includes(t.events.at(-1)?.status ?? '') ||
                    now - Date.parse(t.finished) < 8000),
        )
        .sort((a, b) => Number(!!a.finished) - Number(!!b.finished));
    if (!visible.length) return null;
    const current = visible[0];
    return (
        <aside
            aria-label="Live activity"
            className="fixed bottom-4 right-4 z-40 w-[min(390px,calc(100vw-2rem))] overflow-hidden rounded-2xl border border-slate-200 bg-panel text-sm text-slate-800 shadow-xl"
        >
            <button
                type="button"
                className="flex w-full items-center gap-2 console-surface px-4 py-3 text-left"
                aria-expanded={open}
                onClick={() => {
                    collapsed = open;
                    expand(!open);
                }}
            >
                <Activity size={17} />
                <span className="min-w-0 flex-1 truncate">
                    {offline
                        ? 'Reconnecting to Harbor…'
                        : open
                          ? 'Live activity · ' + visible.length
                          : current.events.at(-1)?.stage}
                </span>
                {open ? <ChevronDown size={16} /> : <ChevronUp size={16} />}
            </button>
            {open && (
                <div className="max-h-[45vh] divide-y divide-slate-100 overflow-y-auto">
                    {visible.map((t) => {
                        const last = t.events[t.events.length - 1];
                        const needsAccess = last.status === 'unlock';
                        const Icon = needsAccess
                            ? CircleAlert
                            : !t.finished
                              ? LoaderCircle
                              : last.status === 'success'
                                ? CheckCircle2
                                : CircleAlert;
                        return (
                            <section className="space-y-2 p-4" key={t.id}>
                                <div className="flex items-center gap-2 text-xs text-slate-500">
                                    <strong>{t.actor}</strong> ·{' '}
                                    {server?.id === t.serverId ? server.name : 'Server ' + t.serverId}
                                    {t.operationId > 0 && (
                                        <Link className="text-teal-700" href={'/operations/' + t.operationId}>
                                            View #{t.operationId}
                                        </Link>
                                    )}
                                    <span className="ml-auto tabular-nums">
                                        {duration((t.finished ? Date.parse(t.finished) : now) - Date.parse(t.started))}
                                    </span>
                                    {t.finished && (
                                        <button
                                            aria-label={'Dismiss ' + t.title}
                                            onClick={() => {
                                                hidden.add(t.id);
                                                tick(Date.now() + 1);
                                            }}
                                        >
                                            <X size={15} />
                                        </button>
                                    )}
                                </div>
                                <h3 className="break-words font-semibold">{t.title}</h3>
                                <div
                                    role="status"
                                    className={
                                        'flex items-start gap-2 ' +
                                        (needsAccess ||
                                        last.status === 'waiting' ||
                                        (t.finished && last.status !== 'success')
                                            ? 'text-amber-700'
                                            : 'text-teal-700')
                                    }
                                >
                                    <Icon
                                        className={
                                            'mt-0.5 shrink-0 ' +
                                            (!needsAccess && !t.finished && last.status !== 'waiting'
                                                ? 'animate-spin'
                                                : '')
                                        }
                                        size={16}
                                    />
                                    {last.stage}
                                    {t.cancellable && (
                                        <button
                                            className="ml-auto"
                                            onClick={() =>
                                                void postLocal('/activity/cancel', { task: t.id }).catch(() =>
                                                    tick(Date.now()),
                                                )
                                            }
                                        >
                                            Cancel
                                        </button>
                                    )}
                                </div>
                                {needsAccess && <AccessButton server={t.serverId} />}
                                {t.nextAction && (
                                    <Link
                                        className="text-teal-700"
                                        href={t.operationId ? '/operations/' + t.operationId : '/operations'}
                                    >
                                        {t.nextAction} →
                                    </Link>
                                )}
                                <details className="break-words">
                                    <summary className="cursor-pointer text-xs text-slate-500">
                                        Step history · {t.events.length}
                                    </summary>
                                    <ol className="mt-2 space-y-1 text-xs">
                                        {t.events.map((e, i) => (
                                            <li className="flex gap-2" key={i}>
                                                <time className="text-slate-500 tabular-nums">
                                                    {duration(Date.parse(e.at) - Date.parse(t.started))}
                                                </time>
                                                {e.stage}
                                            </li>
                                        ))}
                                    </ol>
                                </details>
                            </section>
                        );
                    })}
                </div>
            )}
        </aside>
    );
}

function AccessButton({ server }: { server: number }) {
    const [pending, setPending] = useState(false);
    const [message, setMessage] = useState('');
    async function resume() {
        setMessage('');
        setPending(true);
        try {
            await unlock(server);
        } catch {
            setMessage('Access is still locked. Check the server session in Harbor.');
        } finally {
            setPending(false);
        }
    }
    return (
        <div>
            <button className="primary" type="button" disabled={pending} onClick={resume}>
                {pending ? 'Waiting for unlock…' : 'Unlock and continue'}
            </button>
            {message && <p role="status">{message}</p>}
        </div>
    );
}
