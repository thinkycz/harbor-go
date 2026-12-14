import { useState } from 'react';
import { router } from '@inertiajs/react';
import { postLocal } from './Manage';
import { unlock } from './SudoSession';
import type { Machine, Observation } from './Resources';

const names: Record<string, string> = {
    git: 'Git for repository access',
    nginx: 'nginx for websites',
    crontab: 'Cron for scheduled jobs',
    supervisorctl: 'Supervisor for workers',
    certbot: 'Certbot for certificates',
};
export default function ServerSetup({ server, inventory }: { server: Machine; inventory: Observation[] }) {
    const [busy, setBusy] = useState(false);
    const [message, setMessage] = useState('');
    const runtime = inventory.find((row) => row.kind === 'runtimes');
    if (!/^(Ubuntu|Debian)( |$)/.test(server.os))
        return (
            <div className="surface p-5">
                <strong>Discovery mode · {server.os}</strong>
                <p>Browse available inventory over SSH. Managed changes require Ubuntu or Debian.</p>
            </div>
        );
    if (!runtime || runtime.issue) return null;
    if (runtime.items.some((i) => i.name === 'python3' && i.state === 'Missing'))
        return (
            <p className="surface p-5">
                Basic inventory only. Install Python 3 and sudo through your provider console, then refresh to enable
                full discovery and reviewed setup.
            </p>
        );
    const tools = runtime.items.filter((i) => i.state === 'Missing' && Object.hasOwn(names, i.name));
    if (!tools.length && !message) return null;
    async function install(tool: string) {
        setBusy(true);
        setMessage('');
        try {
            await unlock(server.id);
            const r = await postLocal<{ message: string }>('/servers/' + server.id + '/setup', { tool });
            setMessage(r.message);
            router.reload({ only: ['operations', 'inventory'] });
        } catch {
            setMessage('Unlock administrator access and refresh the server before retrying.');
        } finally {
            setBusy(false);
        }
    }
    return (
        <details className="surface p-5">
            <summary className="cursor-pointer font-medium">
                Optional server tools · {tools.length} available to install
            </summary>
            <p className="my-3 text-slate-500">
                Choose only what your websites need. Review package dependencies before installation.
            </p>
            {tools.map((t) => (
                <div key={t.name} className="flex items-center justify-between border-t border-slate-100 py-2">
                    {names[t.name]}
                    <button disabled={busy} onClick={() => void install(t.name)}>
                        Review setup
                    </button>
                </div>
            ))}
            {message && <p role="status">{message}</p>}
        </details>
    );
}
