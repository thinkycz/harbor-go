import { postLocal } from './Manage';
import { unlock } from './SudoSession';
import { useState } from 'react';
import type { Machine, Project } from './Resources';
const serverActions: Record<string, string[][]> = {
    services: [['restart', 'Restart a system service']],
    maintenance: [
        ['ubuntu-security', 'Verify Ubuntu security source and refresh package lists'],
        ['ubuntu-patches', 'Review security upgrades without service restarts'],
        ['disk', 'Analyze disk usage'],
        ['clean-cache', 'Review package cache cleanup'],
        ['audit', 'Run read-only administrator audit'],
        ['packages', 'Preview and upgrade an installed package'],
        ['restart', 'Restart a system service'],
    ],
    databases: [
        ['mysql-create', 'Create a MySQL schema and local user'],
        ['database', 'Inspect or change MySQL data grants'],
    ],
    security: [['firewall', 'Review UFW and allow HTTP or HTTPS']],
};
const projectActions: Record<string, string[][]> = {
    services: [
        ['process', 'Start, stop or restart a linked Supervisor group'],
        ['worker', 'Add, edit or remove a Harbor Supervisor worker'],
    ],
    scheduler: [['schedule', 'Create, edit, pause or remove a Harbor scheduler']],
    domains: [
        ['renew-due', 'Renew a certificate if due'],
        ['renewal', 'Test certificate renewal against staging'],
        ['php', 'Review the site PHP-FPM version'],
    ],
    databases: serverActions.databases,
};
export default function AdminTasks({
    server,
    project,
    section,
}: {
    server: Machine;
    project?: Project;
    section: string;
}) {
    const actions = ((project ? projectActions : serverActions)[section] || []).filter(([task]) => {
        if (!project || project.kind === 'Laravel PHP') return true;
        return task === 'renewal' || task === 'renew-due';
    });
    const [selection, select] = useState('');
    const task = actions.find(([key]) => key === selection);
    const projectId = section === 'databases' ? 0 : project?.id || 0;
    const [busy, setBusy] = useState(false);
    const [message, setMessage] = useState('');
    if (!actions.length) return null;
    return (
        <div className="surface p-4">
            <div className="flex flex-wrap gap-3">
                <select
                    className="flex-1"
                    aria-label="Management action"
                    value={selection}
                    disabled={busy}
                    onChange={(e) => {
                        select(e.target.value);
                        setMessage('');
                    }}
                >
                    <option value="">Choose an action…</option>
                    {actions.map(([key, label]) => (
                        <option key={key} value={key}>
                            {label}
                        </option>
                    ))}
                </select>
                <button
                    disabled={!task || busy}
                    onClick={async () => {
                        setBusy(true);
                        setMessage('');
                        try {
                            setMessage(await administer(server.id, selection, projectId));
                        } finally {
                            setBusy(false);
                        }
                    }}
                >
                    {busy ? 'Working…' : 'Continue'}
                </button>
            </div>
            {message && (
                <p role="status" className="mt-3 whitespace-pre-wrap text-sm">
                    {message}
                </p>
            )}
        </div>
    );
}
export async function administer(server: number, task: string, projectId = 0, draft = 0, revision = '') {
    try {
        await unlock(server);
        const base = '/servers/' + server;
        const input = draft
            ? { draft, revision }
            : await postLocal<{ ticket: string }>(base + '/admin-plans', { task, projectId });
        const result = await postLocal<{ ok: boolean; output: string }>(base + '/admin-executions', input);
        if (task === 'db-verify' && result.output) return result.output;
        if (result.ok)
            return (result.output || 'Completed.') + ' Inventory refresh requested. Check Activity for results.';
    } catch {
        if (draft) return 'Update unconfirmed. Check Activity and compare with live settings again.';
        return 'Unlock administrator access in Harbor and retry after checking Activity.';
    }
    return 'No success confirmation. Check Activity and scan the server before retrying.';
}
