import { administer } from './AdminTasks';
import { useEffect, useState } from 'react';
import { postLocal } from './Manage';
import { time, type Machine, type Observation } from './Resources';

interface Draft {
    id: number;
    configuration: string;
    createdAt: string;
}
export default function MonitorSettings({ server, inventory }: { server: Machine; inventory: Observation[] }) {
    const endpoint = '/servers/' + server.id + '/monitoring';
    const [drafts, setDrafts] = useState<Draft[]>([]);
    const [error, setError] = useState('');
    const [saving, setSaving] = useState(false);
    const [config, edit] = useState('');
    const selected = drafts.find((d) => d.configuration === config);
    useEffect(() => {
        const controller = new AbortController();
        async function load() {
            try {
                const res = await fetch(endpoint, { cache: 'no-store', signal: controller.signal });
                if (!res.ok) throw new Error();
                const { drafts: rows }: { drafts: Draft[] } = await res.json();
                if (controller.signal.aborted) return;
                setDrafts(rows);
                edit(
                    rows[0]?.configuration ??
                        JSON.stringify(
                            {
                                mode: 'local',
                                routes: Object.fromEntries(
                                    (inventory.find((o) => o.kind === 'publicHTTP')?.items ?? [])
                                        .filter((i) => i.scheme === 'https')
                                        .map((i) => ['https://' + i.name + '/', Number(i.status) || 200]),
                                ),
                                workers: inventory.find((o) => o.kind === 'supervisor')?.items.map((i) => i.name) ?? [],
                                services: ['nginx.service', 'cron.service'],
                                schedulers: {},
                                renewals: [],
                                diskWarning: 85,
                                diskCritical: 95,
                                memoryWarning: 95,
                                observationEnabled: false,
                            },
                            null,
                            2,
                        ),
                );
            } catch {
                if (!controller.signal.aborted) setError('Could not load saved configurations.');
            }
        }
        void load();
        return () => controller.abort();
    }, [endpoint]);
    async function save() {
        setSaving(true);
        setError('');
        try {
            const normalized = JSON.parse(config);
            for (const field of ['workers', 'services', 'renewals']) {
                if (Array.isArray(normalized[field]))
                    normalized[field] = [...new Set(normalized[field].map((s: string) => s.trim()).filter(Boolean))];
            }
            const configuration = JSON.stringify(normalized, null, 2);
            const row = await postLocal<Draft>(endpoint, { configuration });
            edit(configuration);
            setDrafts((old) => [row, ...old].slice(0, 10));
        } catch {
            setError('Check the JSON, HTTPS routes, service names, scheduler markers and percentage thresholds.');
        } finally {
            setSaving(false);
        }
    }
    let draft:
        | {
              routes: Record<string, number>;
              services: string[];
              workers: string[];
              renewals: string[];
              schedulers: Record<string, string>;
              diskWarning: number;
              diskCritical: number;
              memoryWarning: number;
              observationEnabled: boolean;
          }
        | undefined;
    try {
        const parsed = JSON.parse(config);
        if (
            parsed?.routes &&
            typeof parsed.routes === 'object' &&
            ['services', 'workers', 'renewals'].every((k) => Array.isArray(parsed[k]))
        )
            draft = parsed;
    } catch {
        /* Allow incomplete JSON in the advanced editor. */
    }
    const change = (key: string, value: unknown) => edit(JSON.stringify({ ...draft, [key]: value }, null, 2));
    return (
        <details className="surface p-5">
            <summary className="font-semibold">Configure local monitoring</summary>
            <div className="mt-4 space-y-3">
                <p>
                    Review every URL and expected first HTTP response. Enter percentages from 1 to 100. Use exact worker
                    names and absolute scheduler marker paths. Keep credentials out of this configuration.
                </p>
                {drafts.length > 0 && (
                    <select
                        aria-label="Configuration history"
                        value={selected?.id || ''}
                        onChange={(e) =>
                            edit(drafts.find((d) => String(d.id) === e.target.value)?.configuration || config)
                        }
                    >
                        <option value="" disabled>
                            Unsaved changes
                        </option>
                        {drafts.map((d) => (
                            <option key={d.id} value={d.id}>
                                Version {d.id} · {time(d.createdAt)}
                            </option>
                        ))}
                    </select>
                )}
                {draft && (
                    <>
                        <div className="grid gap-3 sm:grid-cols-3">
                            {(
                                [
                                    ['diskWarning', 'Disk warning %'],
                                    ['diskCritical', 'Disk critical %'],
                                    ['memoryWarning', 'Memory warning %'],
                                ] as const
                            ).map(([field, label]) => (
                                <label key={field}>
                                    {label}
                                    <input
                                        type="number"
                                        min={1}
                                        max={100}
                                        value={draft?.[field]}
                                        onChange={(e) => change(field, Number(e.target.value))}
                                    />
                                </label>
                            ))}
                        </div>
                        <fieldset className="space-y-2">
                            <legend>Expected HTTP responses</legend>
                            {Object.entries(draft.routes).map(([url, status]) => (
                                <label key={url} className="flex items-center justify-between gap-2 break-all">
                                    {url}
                                    <input
                                        className="max-w-24"
                                        type="number"
                                        min={200}
                                        max={399}
                                        value={status}
                                        onChange={(e) =>
                                            change('routes', { ...draft?.routes, [url]: Number(e.target.value) })
                                        }
                                    />
                                </label>
                            ))}
                        </fieldset>
                        <div className="grid gap-3 md:grid-cols-3">
                            {(['services', 'workers', 'renewals'] as const).map((k) => (
                                <label key={k} className="capitalize">
                                    {k}
                                    <textarea
                                        rows={5}
                                        value={draft?.[k].join('\n')}
                                        onChange={(e) => change(k, e.target.value.split('\n'))}
                                    />
                                </label>
                            ))}
                        </div>
                        <p className="text-xs">
                            Enter one name per line. Include the Certbot timer and every certificate hostname, including
                            www aliases.
                        </p>
                    </>
                )}
                <details>
                    <summary>Advanced configuration · routes and scheduler markers</summary>
                    <textarea
                        className="font-mono text-xs"
                        rows={14}
                        aria-label="Local monitor configuration"
                        value={config}
                        onChange={(e) => edit(e.target.value)}
                    />
                </details>
                <button className="primary" disabled={!config || saving || !!selected} onClick={save}>
                    Save local version
                </button>
                {error && <p role="alert">{error}</p>}
                {selected && (
                    <>
                        <button onClick={async () => setError(await administer(server.id, '', 0, selected.id))}>
                            Apply to server
                        </button>
                    </>
                )}
            </div>
        </details>
    );
}
