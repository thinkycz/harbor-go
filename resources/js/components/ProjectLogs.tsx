import { useEffect, useState } from 'react';
import { Panel, type Project } from './Resources';

export default function ProjectLogs({ project: p }: { project: Project }) {
    const [source, select] = useState('');
    const [follow, setFollow] = useState(false);
    const [filter, setFilter] = useState('');
    const [severity, level] = useState('');
    const [logs, setLogs] = useState('');
    const [error, setError] = useState('');
    const [refresh, reload] = useState(0);
    const sources = Object.keys(p.links).filter((k) => p.links[k] === 'exclusive' && /^(systemd|supervisor):/.test(k));
    if (['Laravel PHP', 'Laravel Go'].includes(p.kind) || (p.kind === 'Next.js' && p.settings.static !== 'yes'))
        sources.unshift('application');
    useEffect(() => {
        if (!source) return;
        const controller = new AbortController();
        let timer: number | undefined;
        async function read() {
            try {
                const res = await fetch('/projects/' + p.id + '/checks?source=' + encodeURIComponent(source), {
                    cache: 'no-store',
                    signal: controller.signal,
                });
                if (!res.ok) throw new Error();
                const text = await res.text();
                if (controller.signal.aborted) return;
                setLogs(text);
                setError('');
                if (follow) timer = window.setTimeout(read, 10000);
            } catch {
                if (!controller.signal.aborted) {
                    setError('Could not read logs. Check access and refresh.');
                    setFollow(false);
                }
            }
        }
        void read();
        return () => {
            controller.abort();
            window.clearTimeout(timer);
        };
    }, [p.id, source, refresh, follow]);
    const lines = logs
        .split('\n')
        .filter((l) => !severity || new RegExp(severity, 'i').test(l))
        .filter((l) => l.toLowerCase().includes(filter.toLowerCase()))
        .join('\n');
    function download() {
        const url = URL.createObjectURL(new Blob([lines], { type: 'text/plain' }));
        const a = document.createElement('a');
        a.href = url;
        a.download = 'project-' + p.id + '-logs.txt';
        a.click();
        setTimeout(() => URL.revokeObjectURL(url), 1000);
    }
    return (
        <Panel title="Logs">
            <div className="space-y-4 p-5">
                <p>
                    Latest 100 lines from the application or its exclusive workers. Review redacted output before
                    sharing.
                </p>
                {sources.length ? (
                    <select
                        aria-label="Log source"
                        value={source}
                        onChange={(e) => {
                            setLogs('');
                            setError('');
                            select(e.target.value);
                        }}
                    >
                        <option value="" disabled>
                            Choose log source
                        </option>
                        {sources.map((k) => (
                            <option key={k} value={k}>
                                {k === 'application' ? 'Application' : k}
                            </option>
                        ))}
                    </select>
                ) : (
                    <p>No linked log sources.</p>
                )}
                {source && (
                    <>
                        <div className="flex flex-wrap items-center gap-3">
                            <input
                                className="max-w-60"
                                type="search"
                                aria-label="Filter logs"
                                placeholder="Filter lines"
                                value={filter}
                                onChange={(e) => setFilter(e.target.value)}
                            />
                            <select
                                className="w-auto"
                                aria-label="Severity"
                                value={severity}
                                onChange={(e) => level(e.target.value)}
                            >
                                <option value="">All levels</option>
                                <option value="error|critical|emergency|alert|fatal|panic">Errors</option>
                                <option value="warn">Warnings</option>
                                <option value="info|notice">Information</option>
                                <option value="debug|trace">Debug</option>
                            </select>
                            <button onClick={() => reload((v) => v + 1)}>Refresh</button>
                            <label className="flex items-center gap-2">
                                <input type="checkbox" checked={follow} onChange={(e) => setFollow(e.target.checked)} />
                                Every 10 seconds
                            </label>
                            <button disabled={!lines || !!error} onClick={download}>
                                Download filtered logs
                            </button>
                        </div>
                        {error && <p role="alert">{error}</p>}
                        <pre className="max-h-96 overflow-auto rounded-lg console-surface p-4 text-xs leading-6">
                            {lines || 'No lines to show'}
                        </pre>
                    </>
                )}
            </div>
        </Panel>
    );
}
