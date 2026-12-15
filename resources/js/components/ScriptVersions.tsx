import { useTrustedServer } from './SudoSession';
import { useEffect, useState } from 'react';
import { postLocal } from './Manage';
import { time } from './Resources';

type Steps = { build: string; migrate: string; post: string };
type Version = Steps & { id: number; createdAt: string };
export default function ScriptVersions({
    project,
    steps,
    restore,
}: {
    project: number;
    steps: Steps;
    restore: (steps: Steps) => void;
}) {
    const url = '/projects/' + project + '/script-versions';
    const trusted = useTrustedServer();
    const [versions, list] = useState<Version[]>([]);
    const [selected, select] = useState(0);
    const [message, notify] = useState('');
    const [saving, setSaving] = useState(false);
    const chosen = versions.find((v) => v.id === selected);
    useEffect(() => {
        const controller = new AbortController();
        void fetch(url, { cache: 'no-store', signal: controller.signal })
            .then(async (r) => {
                if (!r.ok) throw Error();
                const rows: Version[] = await r.json();
                if (!controller.signal.aborted)
                    list((current) =>
                        [...current, ...(rows || []).filter((row) => !current.some((c) => c.id === row.id))].slice(
                            0,
                            20,
                        ),
                    );
            })
            .catch(() => {
                if (!controller.signal.aborted) notify('Could not load versions.');
            });
        return () => controller.abort();
    }, [url]);
    async function save() {
        setSaving(true);
        try {
            const { build, migrate, post } = steps;
            const version = await postLocal<Version>(url, { build, migrate, post });
            list((v) => [version, ...v].slice(0, 20));
            select(version.id);
            notify('Draft saved locally. Nothing deployed.');
        } catch {
            notify('Could not save. Check the step lengths, reset commands and credentials.');
        } finally {
            setSaving(false);
        }
    }
    return (
        <div className="my-3 space-y-3 rounded-lg bg-slate-50 p-3">
            <div className="flex flex-wrap gap-2">
                <select
                    className="min-w-40 flex-1"
                    aria-label="Compare draft"
                    value={selected}
                    onChange={(e) => select(Number(e.target.value))}
                >
                    <option value="0">Compare a saved draft</option>
                    {versions.map((v) => (
                        <option key={v.id} value={v.id}>
                            #{v.id} · {time(v.createdAt)}
                        </option>
                    ))}
                </select>
                <button type="button" disabled={saving} onClick={() => void save()}>
                    Save version
                </button>
            </div>
            {message && <p role="status">{message}</p>}
            {chosen && (
                <>
                    {(['build', 'migrate', 'post'] as const).map((key) =>
                        chosen[key] === steps[key] ? null : (
                            <div key={key}>
                                <strong className="capitalize">{key}</strong>
                                <div className="grid gap-3 text-xs md:grid-cols-2">
                                    <div>
                                        Editor<pre>{steps[key] || 'Empty'}</pre>
                                    </div>
                                    <div>
                                        Saved<pre>{chosen[key] || 'Empty'}</pre>
                                    </div>
                                </div>
                            </div>
                        ),
                    )}
                    <button
                        type="button"
                        onClick={() => {
                            if (trusted || confirm('Replace the three editor fields with this draft?'))
                                restore({ build: chosen.build, migrate: chosen.migrate, post: chosen.post });
                        }}
                    >
                        Load into editor
                    </button>
                </>
            )}
        </div>
    );
}
