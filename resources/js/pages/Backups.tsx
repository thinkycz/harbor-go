import { useState } from 'react';
import { postLocal } from '../components/Manage';
import { unlock } from '../components/SudoSession';
import { Link, router } from '@inertiajs/react';
import Shell from '../layouts/Shell';
import { Panel, time, type Machine } from '../components/Resources';

type Snapshot = {
    siteFiles?: boolean;
    project: number;
    file: string;
    created: string;
    size: number;
    key: boolean;
    verified: string;
    operation: number;
    engine: string;
};
type Site = { engine?: string; id: string; domain: string };

export default function Backups({
    server,
    sites,
    files,
    retention,
    coverage,
    storageWarning,
}: {
    coverage: Site[];
    storageWarning: string;
    retention: number;
    server: Machine;
    sites: Site[];
    files: Snapshot[];
}) {
    const [site, select] = useState(sites[0]?.id ?? '');
    const [busy, setBusy] = useState(false);
    const [message, setMessage] = useState('');
    const location = '~/Harbor Backups/server-' + server.id;
    const [keep, setKeep] = useState(retention);
    function savePolicy() {
        setBusy(true);
        router.post(
            '/servers/' + server.id + '/backup-retention',
            { count: keep },
            {
                preserveScroll: true,
                onError: (e) => {
                    setKeep(retention);
                    setMessage(String(e.backup));
                },
                onSuccess: () => setMessage('Retention updated for future deployment backups.'),
                onFinish: () => setBusy(false),
            },
        );
    }
    async function restore(file: Snapshot) {
        setBusy(true);
        setMessage('Waiting for review, then restoring on this Mac…');
        try {
            const engine =
                file.engine ||
                (file.file.endsWith('.tar.gz.age')
                    ? 'static'
                    : sites.find((s) => s.id === file.file.split('-')[2])?.engine || 'mysql');
            const r = await postLocal<{ message?: string; path?: string }>('/servers/' + server.id + '/restores', {
                file: file.file,
                engine,
            });
            setMessage(
                r.path
                    ? 'Open the encrypted recovery image in Finder at ' + r.path
                    : r.message || 'Restore failed. Check your backup.',
            );
            if (r.path) router.reload({ only: ['files'] });
        } catch {
            setMessage('Could not confirm the restore. Check the local backup folder before retrying.');
        } finally {
            setBusy(false);
        }
    }
    async function verify(file?: string) {
        setBusy(true);
        setMessage('');
        try {
            if (!file) {
                setMessage('Unlock administrator access to review all sites.');
                try {
                    await unlock(server.id);
                } catch {
                    setMessage(
                        'Unlock timed out or was cancelled. No backup started. Unlock sudo, then choose Review all sites.',
                    );
                    return;
                }
            }
            setMessage('Review the request in Harbor. Keep the app open until recovery checks finish.');
            const result = await postLocal<{ task: string }>('/servers/' + server.id + '/backup-checks', {
                file: file ?? '',
                all: !file,
            });
            for (;;) {
                const response = await fetch('/activity/live', { cache: 'no-store' });
                if (!response.ok) throw Error();
                const rows: { id: string; finished?: string; events: { stage: string }[] }[] = await response.json();
                const task = rows.find((t) => t.id === result.task);
                if (!task) throw Error();
                setMessage(task.events.at(-1)?.stage ?? 'Checking recovery…');
                if (task.finished) break;
                await new Promise((resolve) => window.setTimeout(resolve, 1500));
            }
            router.reload({ only: ['files'] });
        } catch {
            setMessage('Could not confirm the restore test. Check Activity and refresh your backups.');
        } finally {
            setBusy(false);
        }
    }
    async function save() {
        setBusy(true);
        setMessage('');
        try {
            await unlock(server.id);
        } catch {
            setBusy(false);
            setMessage('Unlock administrator access in Harbor to save a new backup.');
            return;
        }
        try {
            const res = await postLocal<{ message: string }>('/servers/' + server.id + '/backups/' + site, {});
            setMessage(res.message);
            router.reload({ only: ['files'] });
        } catch {
            setMessage('Check the last backup task in Activity before retrying.');
        } finally {
            setBusy(false);
        }
    }
    return (
        <Shell title="Backups" subtitle={server.name}>
            <Panel title="Recovery checks">
                <div className="flex flex-wrap items-center justify-between gap-4 p-5">
                    <div className="min-w-0 flex-1 basis-64">
                        <strong>
                            {files.length
                                ? files.filter((f) => f.verified && f.key).length +
                                  ' of ' +
                                  files.length +
                                  ' snapshots verified'
                                : storageWarning
                                  ? 'Backup status unavailable'
                                  : 'No local snapshots found'}
                        </strong>
                        <p>
                            The next automatic backup runs before deployment. Review all sites to test existing backups
                            and create a fresh recovery point for each eligible website on this Mac.
                        </p>
                    </div>
                    <button disabled={busy} onClick={() => void verify()}>
                        Review all sites
                    </button>
                </div>
            </Panel>
            <Panel title="Website recovery">
                {storageWarning && (
                    <p role="alert" className="p-4 text-amber-800">
                        {storageWarning}
                    </p>
                )}
                <div className="divide-y divide-slate-200">
                    {coverage.map((p) => {
                        const rows = files
                            .filter((f) => !f.siteFiles && String(f.project) === p.id)
                            .sort((a, b) => Date.parse(b.created) - Date.parse(a.created));
                        const f = rows.find((x) => x.key && x.verified);
                        const db = f && !f.file.endsWith('.tar.gz.age');
                        return (
                            <details key={p.id} className="px-5 py-3">
                                <summary className="cursor-pointer">
                                    <strong>{p.domain}</strong> ·{' '}
                                    {f
                                        ? (db ? 'Database only' : 'Release archive') + ' · ' + time(f.created)
                                        : 'No verified recovery point'}
                                    {rows.some((x) => !x.key) && (
                                        <span className="text-amber-800">
                                            {' '}
                                            · Missing key — recover it before restoring
                                        </span>
                                    )}
                                    {f && rows[0] !== f && ' · Newest snapshot needs review'}
                                </summary>
                                <p className="mt-3 text-sm text-slate-500">
                                    Latest snapshot · {rows.length ? time(rows[0].created) : 'None saved'} · Restore
                                    tested · {f ? time(f.verified) : 'Not verified'} ·{' '}
                                    {retention ? 'Keep ' + retention : 'Keep all'}
                                </p>
                                {f ? (
                                    <>
                                        <p>
                                            Latest verified · {(f.size / 1048576).toFixed(2)} MiB · Key present ·{' '}
                                            {f.operation ? (
                                                <Link href={'/operations/' + f.operation}>
                                                    Deployment #{f.operation}
                                                </Link>
                                            ) : (
                                                'Manual backup'
                                            )}
                                        </p>
                                        <p>
                                            {db
                                                ? 'Recover code from the matching revision. Restore the database to an isolated instance. Recover uploaded files and environment settings separately.'
                                                : 'Extract to a separate directory. Supply environment settings, dependencies and shared storage separately. Verify any required database before switching.'}
                                        </p>
                                        <p>
                                            Verify application health in isolation. Production recovery requires
                                            separate approval.
                                        </p>
                                        <button disabled={busy} onClick={() => void restore(f)}>
                                            Restore a copy on this Mac
                                        </button>
                                    </>
                                ) : (
                                    <p>
                                        Check local storage and recovery keys, then use Review all sites to verify
                                        coverage.
                                    </p>
                                )}
                            </details>
                        );
                    })}
                </div>
            </Panel>
            <Panel title="Before each deployment">
                <div className="space-y-3 p-5">
                    <p>
                        Harbor encrypts each backup and tests a local restore. If either step fails, deployment stops.
                    </p>
                    <p>
                        Database sites include a MySQL or PostgreSQL dump. Static sites include the current release. No
                        scheduled backups.
                    </p>
                    <div className="flex flex-wrap gap-3">
                        <select
                            aria-label="Website"
                            value={site}
                            disabled={busy}
                            onChange={(e) => select(e.target.value)}
                        >
                            {sites.map((s) => (
                                <option key={s.id} value={s.id}>
                                    {s.domain}
                                </option>
                            ))}
                        </select>
                        <button className="primary cta" disabled={busy || !site} onClick={save}>
                            {busy ? 'Saving…' : 'Back up now'}
                        </button>
                    </div>
                    <p className="text-sm">Missing a website? Verify its database access in website settings.</p>
                    {message && <p role="status">{message}</p>}
                </div>
            </Panel>
            <Panel title="On this Mac">
                <div className="space-y-2 p-5">
                    <p>
                        {location} · {(files.reduce((sum, f) => sum + f.size, 0) / 1048576).toFixed(2)} MiB
                    </p>
                    <p className="text-sm">
                        Keep the matching key from ~/.harbor-recovery separately. Restore copy creates a new
                        password-protected disk image on this Mac. It leaves the live site unchanged.
                    </p>
                    {files.length > 0 && (
                        <div className="flex flex-wrap items-center gap-3">
                            <label>
                                Verified deployment backups per website{' '}
                                <select disabled={busy} value={keep} onChange={(e) => setKeep(Number(e.target.value))}>
                                    {[0, 3, 7, 14, 30].map((v) => (
                                        <option key={v} value={v}>
                                            {v || 'Keep all'}
                                        </option>
                                    ))}
                                </select>
                            </label>
                            <button disabled={busy || keep === retention} onClick={savePolicy}>
                                Review retention
                            </button>
                        </div>
                    )}
                    {!files.length ? (
                        <p>No local backups yet.</p>
                    ) : (
                        <div className="overflow-auto">
                            <table className="w-full text-left">
                                <thead>
                                    <tr>
                                        <th>Website</th>
                                        <th>Saved</th>
                                        <th>Size</th>
                                        <th>Deployment</th>
                                        <th>Restore test</th>
                                        <th>Recovery</th>
                                    </tr>
                                </thead>
                                <tbody>
                                    {files.map((f) => (
                                        <tr key={f.file}>
                                            <td>
                                                <details>
                                                    <summary>
                                                        {f.siteFiles && 'Private site files · '}
                                                        {sites.find((s) => s.id === f.file.split('-')[2])?.domain ??
                                                            'View file'}
                                                    </summary>
                                                    {f.file}
                                                </details>
                                            </td>
                                            <td>{time(f.created)}</td>
                                            <td>{(f.size / 1048576).toFixed(2)} MiB</td>
                                            <td>
                                                {f.operation ? (
                                                    <Link className="text-teal-700" href={'/operations/' + f.operation}>
                                                        #{f.operation}
                                                    </Link>
                                                ) : (
                                                    '—'
                                                )}
                                            </td>
                                            <td>{f.verified ? 'Passed · ' + time(f.verified) : 'Unverified'}</td>
                                            <td>
                                                {f.key ? (
                                                    <div className="flex gap-2">
                                                        <button disabled={busy} onClick={() => void verify(f.file)}>
                                                            Verify
                                                        </button>
                                                        <button disabled={busy} onClick={() => restore(f)}>
                                                            Restore copy
                                                        </button>
                                                    </div>
                                                ) : (
                                                    'Recover the missing key'
                                                )}
                                            </td>
                                        </tr>
                                    ))}
                                </tbody>
                            </table>
                        </div>
                    )}
                </div>
            </Panel>
        </Shell>
    );
}
