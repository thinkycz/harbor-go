import { Link } from '@inertiajs/react';
import {
    X,
    ArrowRight,
    ChevronRight,
    Fingerprint,
    KeyRound,
    Plus,
    Server,
    Terminal,
    Search,
    Layers3,
    Cpu,
    MemoryStick,
    HardDrive,
} from 'lucide-react';
import Shell from '../layouts/Shell';
import { Badge, Panel, time, useRefresh, type Observation, type Machine, type Operation } from './Resources';
import { useRef, useState, type ReactNode } from 'react';
import { useHarbor } from '../i18n';
import Connection from './Connection';
import HarborScene from './HarborScene';

export interface InventoryProps {
    overview?: ReactNode;
    checking: Record<number, boolean>;
    servers: Machine[] | null;
    inventory: Observation[];
    operations: Operation[];
    counts: Record<string, number>;
}

export default function Inventory({ servers, inventory, operations, counts, overview, checking }: InventoryProps) {
    const { t } = useHarbor();
    const dialog = useRef<HTMLDialogElement>(null);
    const [query, search] = useState('');
    const open = () => dialog.current?.showModal();
    const list = servers ?? [];
    const filtered = list.filter((s) =>
        [s.name, s.host, s.environment].join(' ').toLowerCase().includes(query.toLowerCase()),
    );
    useRefresh(
        3000,
        operations.some((o) => ['running', 'queued'].includes(o.status)) || Object.keys(checking).length > 0,
    );
    const activity = operations.filter((o) => o.kind !== 'Server scan').slice(0, 5);
    return (
        <Shell
            title={overview ? 'Dashboard' : t('servers')}
            action={
                <button className="primary" onClick={open}>
                    <Plus />
                    {t('add')}
                </button>
            }
        >
            {!list.length ? (
                <section className="surface">
                    <div className="grid gap-8 p-7 lg:grid-cols-[1.1fr_1fr] lg:items-center lg:p-10">
                        <div>
                            <div className="mb-5 grid size-12 place-items-center rounded-xl bg-teal-50 text-teal-700">
                                <Server size={25} />
                            </div>
                            <h2 className="text-xl font-semibold tracking-tight">Connect your first server</h2>
                            <p className="mt-2 mb-5 max-w-sm text-sm leading-6 text-slate-600">
                                Connect an existing Ubuntu or Debian server, or prepare a fresh VPS using SSH. Harbor
                                checks the connection without changing the server.
                            </p>
                            <button className="primary" onClick={open}>
                                Set up connection <ArrowRight />
                            </button>
                        </div>
                        <div className="space-y-5 rounded-lg bg-slate-50 p-6 text-sm">
                            <h3 className="font-semibold">Before you connect</h3>
                            {(
                                [
                                    [Terminal, 'Host or alias', 'Use an IP address, hostname or ~/.ssh/config alias.'],
                                    [KeyRound, 'SSH access', 'Load a key in your agent or select a local key path.'],
                                    [Fingerprint, 'Verified host', 'Confirm the host fingerprint in OpenSSH first.'],
                                ] as const
                            ).map(([Icon, label, description]) => (
                                <div key={label} className="flex gap-3">
                                    <Icon className="mt-0.5 shrink-0 text-slate-500" size={18} />
                                    <div>
                                        <p className="font-medium">{label}</p>
                                        <p className="mt-0.5 text-xs leading-5 text-slate-500">{description}</p>
                                    </div>
                                </div>
                            ))}
                        </div>
                    </div>
                </section>
            ) : (
                <>
                    {overview ?? (
                        <section className="harbor-banner relative overflow-hidden rounded-2xl border border-blue-100 bg-gradient-to-r from-[#eef5ff] to-[#e0efff] px-6 py-7 sm:px-8 sm:py-9">
                            <HarborScene />
                            <div className="relative sm:w-[50%]">
                                <p className="mb-2 text-xs font-semibold tracking-widest text-blue-700 uppercase">
                                    Server overview
                                </p>
                                <h2 className="text-xl font-semibold tracking-tight sm:text-2xl">
                                    {list.length === 1 ? '1 connected server' : list.length + ' connected servers'}
                                </h2>
                                <p className="mt-1.5 text-slate-600">
                                    Select a server to manage its websites and services.
                                </p>
                            </div>
                        </section>
                    )}
                    {list.length > 1 && (
                        <label className="relative max-w-md">
                            <Search className="absolute top-2.5 left-3 size-4 text-slate-400" />
                            <input
                                className="pl-9"
                                aria-label="Search servers"
                                placeholder="Search by name, address or environment"
                                value={query}
                                onChange={(e) => search(e.target.value)}
                            />
                        </label>
                    )}
                    <div className="space-y-3">
                        {filtered.map((s) => {
                            const obs = inventory.find((o) => o.serverId === s.id && o.kind === 'health');
                            const h = obs?.items[0];
                            return (
                                <Link
                                    key={s.id}
                                    href={'/servers/' + s.id + (overview ? '' : '/projects')}
                                    className="surface group block hover:border-blue-300 hover:shadow-md"
                                >
                                    <div className="flex flex-wrap items-center gap-4 p-5 sm:px-6">
                                        <span className="grid size-12 place-items-center rounded-xl bg-blue-50 text-blue-700">
                                            <Server />
                                        </span>
                                        <div className="min-w-0 flex-1">
                                            <div className="flex flex-wrap items-center gap-2">
                                                <h2 className="break-all text-lg font-semibold group-hover:text-blue-700">
                                                    {s.name}
                                                </h2>
                                                <Badge
                                                    state={
                                                        checking[s.id]
                                                            ? 'Checking…'
                                                            : obs?.issue
                                                              ? 'Check unavailable'
                                                              : h
                                                                ? 'Online'
                                                                : 'Unchecked'
                                                    }
                                                />
                                            </div>
                                            <div className="mt-1 flex flex-wrap gap-x-3 text-xs text-slate-500">
                                                <span>
                                                    {s.remoteUser}@{s.host}
                                                </span>
                                                <span>{h?.os || s.os}</span>
                                                <span className="capitalize">{s.environment}</span>
                                            </div>
                                        </div>
                                        <span className="hidden items-center gap-2 text-slate-600 sm:flex">
                                            <Layers3 size={16} />
                                            {counts[s.id] ?? 0} {counts[s.id] === 1 ? 'website' : 'websites'}
                                        </span>
                                        <ChevronRight className="size-5 text-slate-400 group-hover:text-blue-600" />
                                    </div>
                                    {obs?.issue && (
                                        <p className="px-6 pb-3 text-slate-600">{obs.issue} · Last known readings</p>
                                    )}
                                    <div className="grid grid-cols-3 items-center gap-4 border-t border-slate-100 px-5 py-4 sm:gap-8 sm:px-6 md:grid-cols-[1fr_1fr_1fr_auto]">
                                        {(
                                            [
                                                ['CPU', Cpu, h?.cpu],
                                                ['Memory', MemoryStick, h?.ram],
                                                ['Disk', HardDrive, h?.disk],
                                            ] as const
                                        ).map(([label, Icon, val]) => (
                                            <div key={label}>
                                                <div className="flex items-center justify-between gap-1 text-xs">
                                                    <span className="flex items-center gap-2 text-slate-500">
                                                        <Icon className="hidden size-4 sm:block" />
                                                        {label}
                                                    </span>
                                                    <b className="font-medium tabular-nums">{val ? val + '%' : '—'}</b>
                                                </div>
                                                <div className="mt-2 h-1.5 overflow-hidden rounded-full bg-slate-100">
                                                    <div
                                                        className={
                                                            'h-full rounded-full ' +
                                                            (Number(val) >= 85 ? 'bg-amber-500' : 'bg-blue-500')
                                                        }
                                                        style={{ width: (Number(val) || 0) + '%' }}
                                                    />
                                                </div>
                                            </div>
                                        ))}
                                        <div className="col-span-3 flex items-center justify-between gap-4 text-xs text-slate-500 md:col-span-1 md:block">
                                            {obs?.checkedAt
                                                ? 'Checked ' + time(obs.checkedAt)
                                                : 'Waiting for first check'}{' '}
                                            <span className="block font-medium text-teal-700 md:mt-1 md:text-right">
                                                {overview ? 'Overview' : 'View projects'} →
                                            </span>
                                        </div>
                                    </div>
                                </Link>
                            );
                        })}
                        {!filtered.length && <p>No servers match this search.</p>}
                    </div>
                    {!overview && !!activity.length && (
                        <Panel
                            title="Recent activity"
                            action={
                                <Link className="quick" href="/operations">
                                    View all <ArrowRight />
                                </Link>
                            }
                        >
                            {activity.map((o) => (
                                <Link
                                    className="flex flex-wrap items-center gap-3 border-b border-slate-100 px-5 py-3 last:border-0 hover:bg-slate-50"
                                    href={'/operations/' + o.id}
                                    key={o.id}
                                >
                                    <Badge state={o.status} />
                                    <span className="font-medium">{o.kind}</span>
                                    <span className="break-all text-slate-600">{o.target}</span>
                                    <span className="ml-auto text-xs text-slate-500">
                                        {list.find((s) => s.id === o.serverId)?.name} · {time(o.createdAt)}
                                    </span>
                                    <ChevronRight size={16} className="text-slate-400" />
                                </Link>
                            ))}
                        </Panel>
                    )}
                </>
            )}
            <dialog
                ref={dialog}
                className="m-auto max-h-[92dvh] w-[min(94vw,520px)] rounded-xl bg-panel text-slate-900 shadow-xl backdrop:bg-black/35"
                aria-labelledby="add-title"
            >
                <div className="flex items-center justify-between border-b border-slate-200 px-6 py-4">
                    <h2 id="add-title" className="text-lg font-semibold">
                        {t('add')}
                    </h2>
                    <button aria-label="Close" onClick={() => dialog.current?.close()}>
                        <X />
                    </button>
                </div>
                <Connection close={() => dialog.current?.close()} />
            </dialog>
        </Shell>
    );
}
