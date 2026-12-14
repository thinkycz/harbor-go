import { useState } from 'react';
import probe from '../../../ops/outage_probe.py?raw';

function download(name: string, content: string) {
    const url = URL.createObjectURL(new Blob([content], { type: 'text/plain' }));
    const a = document.createElement('a');
    a.href = url;
    a.download = name;
    a.click();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
}

export default function OutageProbe({ live }: { live: string }) {
    const [selected, setSelected] = useState<string[]>([]);
    const routes: Record<string, number> = live ? JSON.parse(live).routes : {};
    const chosen = Object.entries(routes).filter(([url]) => selected.includes(url));
    return (
        <details className="surface space-y-3 p-5">
            <summary>Optional external outage checks</summary>
            <p>
                Run a separate check on another host you control to detect outages while Harbor is closed. Downloads
                stay on this Mac. Nothing is activated or sent automatically.
            </p>
            {live ? (
                <fieldset className="space-y-2">
                    <legend>Select public routes from the loaded server configuration</legend>
                    {Object.entries(routes).map(([url, status]) => (
                        <label key={url} className="flex items-center gap-2 break-all">
                            <input
                                type="checkbox"
                                className="w-auto"
                                checked={selected.includes(url)}
                                onChange={(e) =>
                                    setSelected(
                                        e.target.checked ? [...selected, url] : selected.filter((item) => item !== url),
                                    )
                                }
                            />
                            {url} · HTTP {status}
                        </label>
                    ))}
                </fieldset>
            ) : (
                <p>
                    Load live configuration in monitoring settings to choose public routes. Leave private paths out of
                    the export.
                </p>
            )}
            <div className="flex flex-wrap gap-2">
                <button onClick={() => download('outage_probe.py', probe)}>Download Python probe</button>
                <button
                    disabled={!chosen.length}
                    onClick={() => download('routes.json', JSON.stringify(Object.fromEntries(chosen), null, 2))}
                >
                    Download selected routes ({chosen.length})
                </button>
            </div>
            <ol className="list-decimal space-y-2 pl-5 text-sm">
                <li>Review both files and transfer them to the independent host.</li>
                <li>
                    Run <code>python3 outage_probe.py &lt;routes.json</code> there every five minutes. Set a four-minute
                    timeout.
                </li>
                <li>
                    Configure alerts there for repeated failures (exit 1) and recovery (0). Check invalid input (2) and
                    review redirects (3) separately. Export again when expectations change.
                </li>
            </ol>
        </details>
    );
}
