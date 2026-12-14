import { HelperStatus } from './SudoSession';
import { Panel, time, type Observation } from './Resources';

export default function Diagnostics({ inventory }: { inventory: Observation[] }) {
    const diagnostics = inventory.find((i) => i.kind === 'diagnostics');
    const routes = inventory.find((i) => i.kind === 'publicHTTP');
    return (
        <Panel title="Server diagnostics">
            <div className="space-y-4 p-5">
                <p className="text-sm">Last route check {time(routes?.checkedAt ?? null)}.</p>
                {[diagnostics, routes].map(
                    (x, i) =>
                        x?.issue && (
                            <p role="alert" key={i} className="text-amber-800">
                                {x.kind} · {x.issue}. Showing previous readings.
                            </p>
                        ),
                )}
                <div className="grid gap-3 md:grid-cols-2 xl:grid-cols-3">
                    {diagnostics?.items
                        .filter(
                            (x) =>
                                x.name === 'Management helper' ||
                                !['Requires sudo', 'Interactive sudo required', 'Noninteractive sudo denied'].includes(
                                    x.state,
                                ),
                        )
                        .map((x) => (
                            <div key={x.name} className="rounded-lg border border-slate-200 p-3">
                                <strong>{x.name}</strong>{' '}
                                {x.name === 'Management helper' ? (
                                    <HelperStatus background={diagnostics.issue ? undefined : x.state} />
                                ) : (
                                    <>
                                        <span
                                            className={
                                                x.state === 'Healthy'
                                                    ? 'text-teal-700'
                                                    : x.state === 'Unused'
                                                      ? 'text-slate-500'
                                                      : 'text-amber-800'
                                            }
                                        >
                                            {x.state}
                                        </span>
                                        <p className="text-sm">{x.detail}</p>
                                    </>
                                )}
                                {x.remedy && (x.name !== 'Management helper' || x.state === 'Inaccessible') && (
                                    <p className="mt-1 text-xs text-slate-500">{x.remedy}</p>
                                )}
                            </div>
                        ))}
                </div>
                <h3 className="font-semibold">Public routes</h3>
                <div className="overflow-auto">
                    <table>
                        <thead>
                            <tr>
                                {['Domain', 'Response', 'Latency', 'Public TLS expiry', 'Last 2xx / 3xx', 'Review'].map(
                                    (t) => (
                                        <th key={t}>{t}</th>
                                    ),
                                )}
                            </tr>
                        </thead>
                        <tbody>
                            {routes?.items.map((x) => (
                                <tr key={x.name}>
                                    <td>
                                        {x.scheme}://{x.name}
                                    </td>
                                    <td className={x.state === 'Healthy' ? 'text-teal-700' : 'text-amber-800'}>
                                        {x.status || x.state}
                                    </td>
                                    <td>{x.ms} ms</td>
                                    <td>{x.expires || '—'}</td>
                                    <td>{time(x.lastSuccess || null)}</td>
                                    <td>{x.review || '—'}</td>
                                </tr>
                            ))}
                        </tbody>
                    </table>
                </div>
                <p className="text-xs text-slate-500">
                    Checks run from this computer at scan time. Redirects are recorded without following them. Origin
                    certificates may differ from public certificates.
                </p>
            </div>
        </Panel>
    );
}
