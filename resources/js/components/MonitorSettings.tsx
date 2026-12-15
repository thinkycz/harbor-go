import { useTrustedServer } from './SudoSession';
import OutageProbe from './OutageProbe';
import { unlock } from './SudoSession';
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
    const trusted = useTrustedServer();
    const [drafts, setDrafts] = useState<Draft[]>([]);
    const [error, setError] = useState('');
    const [saving, setSaving] = useState(false);
    const [config, setConfig] = useState('');
    const [source, setSource] = useState('');
    const [review, setReview] = useState<{ revision: string; summary: string; configuration: string }>();
    const [route, setRoute] = useState('');
    function edit(value: string) {
        setConfig(value);
        setReview(undefined);
    }
    async function compare(load: boolean) {
        setSaving(true);
        setError('');
        setReview(undefined);
        try {
            await unlock(server.id);
            const { live, summary } = await postLocal<{
                live: { revision: string; configuration: unknown };
                summary: string;
            }>(endpoint + '/compare', { configuration: load ? '' : config });
            if (load) {
                if (live.revision === 'absent') {
                    setError('No monitor installed. Review a new local version to begin.');
                    return;
                }
                const value = JSON.stringify(live.configuration, null, 2);
                edit(value);
                setSource(value);
            } else setReview({ revision: live.revision, summary, configuration: config });
        } catch {
            setError('Could not read live monitoring. Check administrator access and try again.');
        } finally {
            setSaving(false);
        }
    }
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
                setReview(undefined);
                setSource('');
                edit(
                    rows[0]?.configuration ??
                        JSON.stringify(
                            {
                                mode: 'local',
                                routes: Object.fromEntries(
                                    (inventory.find((o) => o.kind === 'publicHTTP')?.items ?? [])
                                        .filter((i) => i.scheme === 'https')
                                        .map((i) => ['https://' + i.name + '/', 200]),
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
        <>
            {inventory
                .find((o) => o.kind === 'monitoring' && !o.issue)
                ?.items.filter((i) => i.review === 'redirect')
                .map((item) => {
                    const current = draft?.routes[item.url];
                    const observed = Number(item.observedStatus);
                    const staged = current === observed;
                    const canConfirm =
                        current === Number(item.expectedStatus) && [301, 302, 303, 307, 308].includes(observed);
                    function showEditor() {
                        const editor = document.querySelector<HTMLDetailsElement>('#monitor-editor');
                        if (editor) {
                            editor.open = true;
                            editor.scrollIntoView({ block: 'nearest' });
                        }
                    }
                    return (
                        <section key={item.url} className="surface space-y-3 p-5">
                            <h3 className="font-semibold break-all">{item.url} · Review redirect</h3>
                            <p>
                                This website redirects visitors (HTTP {observed}). The last check expected HTTP{' '}
                                {item.expectedStatus}.
                            </p>
                            {staged ? (
                                <p>
                                    Expected response set in this draft. Save and review the configuration, then run a
                                    fresh check to verify it.
                                </p>
                            ) : canConfirm ? (
                                <button
                                    onClick={() => {
                                        change('routes', { ...draft?.routes, [item.url]: observed });
                                        showEditor();
                                    }}
                                >
                                    Confirm redirect
                                </button>
                            ) : (
                                <p>
                                    Review the saved configuration for this URL before changing the expected response.
                                </p>
                            )}
                            <button onClick={showEditor}>Edit check</button>
                        </section>
                    );
                })}
            <details id="monitor-editor" className="surface p-5">
                <summary className="font-semibold">Configure local monitoring</summary>
                <div className="mt-4 space-y-3">
                    <p>
                        Review every URL and expected first HTTP response. Enter percentages from 1 to 100. Use exact
                        worker names and absolute scheduler marker paths. Keep credentials out of this configuration.
                    </p>
                    <p role="status">
                        {config === source && source
                            ? 'Loaded from server'
                            : selected
                              ? 'Saved draft · version ' + selected.id
                              : 'Unsaved changes'}{' '}
                        · Compare before applying
                    </p>
                    <button
                        disabled={saving}
                        onClick={() => {
                            if (
                                selected ||
                                source === config ||
                                trusted ||
                                window.confirm('Replace unsaved edits with live settings?')
                            )
                                void compare(true);
                        }}
                    >
                        Load live configuration
                    </button>
                    {drafts.length > 0 && (
                        <select
                            aria-label="Configuration history"
                            value={selected?.id || ''}
                            onChange={(e) =>
                                edit(drafts.find((d) => String(d.id) === e.target.value)?.configuration || config)
                            }
                        >
                            <option value="" disabled>
                                {source && source === config ? 'Loaded from server' : 'Unsaved changes'}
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
                            <label className="flex gap-2 items-center">
                                <input
                                    className="w-auto"
                                    type="checkbox"
                                    checked={!!draft.observationEnabled}
                                    onChange={(e) => change('observationEnabled', e.target.checked)}
                                />
                                Track continuous monitoring
                            </label>
                            <p className="text-sm">
                                Changing coverage or thresholds starts a new observation period. Previous measurements
                                remain available.
                            </p>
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
                                <div className="flex gap-2">
                                    <input
                                        type="url"
                                        aria-label="New HTTPS route"
                                        placeholder="https://example.com/"
                                        value={route}
                                        onChange={(e) => setRoute(e.target.value)}
                                    />
                                    <button
                                        disabled={!route.startsWith('https://') || route in draft.routes}
                                        onClick={() => {
                                            change('routes', { ...draft?.routes, [route]: 200 });
                                            setRoute('');
                                        }}
                                    >
                                        Add route
                                    </button>
                                </div>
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
                                Enter one name per line. Include the Certbot timer and every certificate hostname,
                                including www aliases.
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
                            <button disabled={saving} onClick={() => compare(false)}>
                                Compare with live settings
                            </button>
                            {review && review.configuration === config && (
                                <section aria-label="Monitoring changes" className="space-y-3">
                                    <h4>Monitoring changes</h4>
                                    <p className="whitespace-pre-wrap break-all">{review.summary || 'No changes'}</p>
                                    <button
                                        disabled={saving}
                                        onClick={async () => {
                                            setSaving(true);
                                            setReview(undefined);
                                            try {
                                                setError(
                                                    await administer(server.id, '', 0, selected.id, review.revision),
                                                );
                                            } finally {
                                                setSaving(false);
                                            }
                                        }}
                                    >
                                        Apply to server
                                    </button>
                                </section>
                            )}
                        </>
                    )}
                </div>
            </details>
            <OutageProbe key={source} live={source} />
        </>
    );
}
