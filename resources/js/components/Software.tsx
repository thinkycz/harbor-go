import { useEffect, useState } from 'react';
import { router } from '@inertiajs/react';
import { postLocal } from './Manage';
import { unlock } from './SudoSession';
import type { Machine, Observation, Project } from './Resources';

export function InstallSoftware({
    server,
    software,
    label,
    timezone = 'UTC',
}: {
    server: Machine;
    software: string;
    label: string;
    timezone?: string;
}) {
    const [pending, busy] = useState(false);
    const [message, set] = useState('');
    async function install() {
        busy(true);
        try {
            if (!software) {
                const probe = await fetch('/servers/' + server.id + '/setup-prerequisites', { cache: 'no-store' });
                if (!probe.ok) throw Error();
                const info = await probe.json();
                if (info.message) {
                    set(info.message);
                    return;
                }
                if (!info.bootstrap) await unlock(server.id);
            } else {
                await unlock(server.id);
            }
            const r = await postLocal<{ message: string }>('/servers/' + server.id + '/server-provisions', {
                software,
                timezone,
            });
            set(r.message);
            router.reload({ only: ['server', 'operations', 'inventory', 'readiness', 'attention'] });
        } catch {
            set('Check administrator access and Activity before continuing.');
        } finally {
            busy(false);
        }
    }
    return (
        <div>
            <button type="button" className="quick" disabled={pending} onClick={() => void install()}>
                {pending ? 'Reviewing…' : label}
            </button>
            {message && <p role="status">{message}</p>}
        </div>
    );
}

export function Software({
    server,
    inventory,
    dependencies,
}: {
    server: Machine;
    inventory: Observation[];
    dependencies: Record<string, string[]>;
}) {
    const [zone, setZone] = useState(new URLSearchParams(location.search).get('timezone') || 'UTC');
    const [history, save] = useState<
        { stage: string; operationId: number; updatedAt: string; status: string; spec: Record<string, string> }[]
    >([]);
    const [software, pick] = useState('php8.4');
    useEffect(() => {
        void fetch('/servers/' + server.id + '/server-provisions', { cache: 'no-store' })
            .then((r) => r.json())
            .then((h) => save(h ?? []))
            .catch(() => save([]));
    }, [server.id, inventory]);
    const tools = inventory.find((i) => i.kind === 'runtimes')?.items ?? [];
    const latest = history.find((h) => ['base', 'recover', 'refresh', 'reboot', 'bootstrap'].includes(h.stage));
    const ready =
        latest?.status === 'success' &&
        (latest.stage === 'reboot' ||
            ((latest?.stage === 'base' || latest?.stage === 'recover') && latest.spec.reboot !== 'yes'));
    return (
        <div className="space-y-4">
            <details className="surface space-y-3 p-5" open={location.search.includes('fresh=1') && !ready}>
                <summary className="cursor-pointer font-medium">
                    {ready ? 'Base server prepared' : 'Provision a fresh server'}
                </summary>
                <p>
                    For empty Ubuntu and Debian hosts only. Each stage checks access and requests approval before making
                    changes.
                </p>
                {!ready && (
                    <>
                        <label>
                            Timezone
                            <input value={zone} onChange={(e) => setZone(e.target.value)} />
                        </label>
                        <InstallSoftware
                            server={server}
                            software=""
                            timezone={zone}
                            label={
                                latest && latest.status !== 'success'
                                    ? 'Review recovery'
                                    : latest?.stage === 'base' || latest?.stage === 'recover'
                                      ? 'Review reboot'
                                      : latest?.stage === 'refresh'
                                        ? 'Review base installation'
                                        : 'Review next step'
                            }
                        />
                    </>
                )}
                {history.map((h, i) => (
                    <p key={i}>
                        {h.stage} · {h.status} · Activity #{h.operationId} · {new Date(h.updatedAt).toLocaleString()}
                    </p>
                ))}
            </details>
            <div className="surface space-y-3 p-5">
                <strong>Software</strong>
                {tools.map((t) => (
                    <div key={t.name} className="flex items-center justify-between border-t py-2">
                        <span>
                            {t.name}
                            <small className="block text-slate-500">{dependencies[t.name]?.join(', ')}</small>
                        </span>
                        <span className="text-right">
                            {t.version || t.state}
                            {/^php8\.\d$/.test(t.name) && t.state === 'Installed' && t.unit === 'not-found' && (
                                <InstallSoftware
                                    server={server}
                                    software={t.name + '-fpm'}
                                    label="Review installing FPM"
                                />
                            )}
                            {/^php8\.\d$/.test(t.name) && t.service === 'inactive' && t.unit === 'loaded' && (
                                <InstallSoftware
                                    server={server}
                                    software={'start-' + t.name + '-fpm'}
                                    label="Review starting FPM"
                                />
                            )}
                            {t.service && t.state === 'Installed' && <small className="block">{t.service}</small>}
                            {t.state === 'Missing' && t.available && (
                                <small className="block">Available {t.available}</small>
                            )}
                        </span>
                    </div>
                ))}
                <label>
                    Install on demand
                    <select value={software} onChange={(e) => pick(e.target.value)}>
                        {[
                            'php8.1',
                            'php8.2',
                            'php8.3',
                            'php8.4',
                            'php8.5',
                            'composer',
                            'node',
                            'node-22',
                            'node-24',
                            'pnpm',
                            'yarn',
                            'yarn-modern',
                            'go',
                            'go-1.27.5',
                            'mysql',
                            'postgresql',
                            'redis',
                        ].map((n) => (
                            <option key={n}>{n}</option>
                        ))}
                    </select>
                </label>
                <InstallSoftware software={software} server={server} label="Review installation" />
                <p>Mailpit and Meilisearch are provisioned when adding a development or staging website.</p>
            </div>
        </div>
    );
}

export function ManagedServices({ project, server }: { project: Project; server: Machine }) {
    const names = ['mailpit', 'meilisearch'].filter((n) => project.settings[n] === 'yes');
    const [status, set] = useState<Record<string, string>>({});
    const [busy, working] = useState(false);
    const [model, choose] = useState('');
    async function run(name: string, action: string) {
        working(true);
        try {
            await unlock(server.id);
            const r = await postLocal<{ state: string; version: string; count: number; memory: string }>(
                '/projects/' + project.id + '/managed-services',
                { name, action, class: action === 'reindex' ? model : '' },
            );
            set((prev) => ({
                ...prev,
                [name]: [
                    r.state,
                    r.version,
                    r.state === 'active' && r.count + ' ' + (name === 'mailpit' ? 'messages' : 'indexes'),
                    Number(r.memory) > 0 && Math.round(Number(r.memory) / 1048576) + ' MiB',
                ]
                    .filter(Boolean)
                    .join(' · '),
            }));
        } catch {
            set((prev) => ({ ...prev, [name]: 'Unverified. Check Activity and administrator access.' }));
        } finally {
            working(false);
        }
    }
    if (!names.length) return null;
    return (
        <section className="surface space-y-3 p-5">
            <strong>Managed services</strong>
            {names.map((name) => (
                <div key={name} className="space-y-3 border-t py-3">
                    <p>
                        {name === 'mailpit' ? 'Mailpit' : 'Meilisearch'} · {status[name] || 'Refresh to verify'}
                    </p>
                    {name === 'meilisearch' && (
                        <>
                            <p>Database backups exclude search indexes.</p>
                            <input
                                aria-label="Scout model"
                                placeholder="App\Models\Product"
                                value={model}
                                onChange={(e) => choose(e.target.value)}
                            />
                        </>
                    )}
                    <div className="flex flex-wrap gap-2">
                        {[
                            'status',
                            'start',
                            'stop',
                            'restart',
                            ...(name === 'mailpit' ? ['open', 'clear'] : ['reindex']),
                        ].map((a) => (
                            <button
                                type="button"
                                className="quick"
                                key={a}
                                disabled={busy || (a === 'reindex' && !model)}
                                onClick={() => void run(name, a)}
                            >
                                {(
                                    { status: 'Refresh', open: 'Open inbox', clear: 'Clear inbox' } as Record<
                                        string,
                                        string
                                    >
                                )[a] ?? a[0].toUpperCase() + a.slice(1)}
                            </button>
                        ))}
                    </div>
                </div>
            ))}
        </section>
    );
}
