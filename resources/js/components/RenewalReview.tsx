import { Panel, time, type Operation, type Observation } from './Resources';

export default function RenewalReview({ inventory, audit }: { inventory: Observation[]; audit?: Operation }) {
    const schedules = inventory.find((r) => r.kind === 'systemCron');
    const certificates = inventory.find((r) => r.kind === 'certificates');
    const sites = inventory.find((r) => r.kind === 'nginx');
    const jobs = schedules?.items.filter((j) => j.task === 'Certificate renewal') || [];
    return (
        <Panel title="Renewal ownership">
            <div className="space-y-3 p-5">
                <p>
                    Last administrator audit · {time(audit?.finishedAt ?? null)}. A scheduled check alone does not
                    confirm renewal.
                </p>
                {(schedules?.issue || certificates?.issue || sites?.issue) && (
                    <p role="alert">Inventory incomplete. Scan again before making changes.</p>
                )}
                {!jobs.length && <p>No legacy renewal jobs reported.</p>}
                {jobs.map((job) => {
                    const filename = job.source.split('/').at(-1);
                    const proof = audit?.steps.find((s) => s.name === 'Renewal ' + filename);
                    const cert = certificates?.items.find((c) => c.renewal === 'Possible cron job ' + job.source);
                    const hosts =
                        sites?.items.filter(
                            (i) =>
                                i.state === 'Enabled' && i.certificates?.split(' ').includes(cert?.name || 'missing'),
                        ) || [];
                    const names = cert?.domains?.split(' ').filter(Boolean) ?? [];
                    const site = hosts[0];
                    const eligible =
                        cert &&
                        hosts.length === 1 &&
                        names.length > 0 &&
                        names.every((n) => /^[a-z0-9][a-z0-9.-]+$/.test(n) && site.domains.split(' ').includes(n)) &&
                        names.length === site.domains.split(' ').length &&
                        /^[a-zA-Z0-9][a-zA-Z0-9._-]*$/.test(site.name) &&
                        !job.review &&
                        !schedules?.issue &&
                        !certificates?.issue &&
                        !sites?.issue;
                    return (
                        <div key={job.name} className="border-t border-slate-100 pt-3">
                            <strong>{cert?.domains || 'Unmatched schedule · ' + filename}</strong>
                            <p>
                                {proof?.detail ?? 'Authority unverified'} · {job.schedule}
                            </p>
                            {job.review && <p className="text-amber-800">{job.review}</p>}
                            {eligible ? (
                                <details className="mt-2 text-sm">
                                    <summary className="text-teal-700">Take over certificate renewal</summary>
                                    <ol className="list-decimal space-y-2 py-3 pl-5">
                                        <li>
                                            Confirm the approved maintenance window and domain control for{' '}
                                            {names.join(', ')}.
                                        </li>
                                        <li>
                                            Verify the HTTP challenge for every name against staging. Issue the
                                            dedicated Certbot lineage and enable the timer.
                                        </li>
                                        <li>
                                            Install the reviewed deployment hook and enroll the exact domain list.
                                            Preview on the server as administrator.
                                        </li>
                                    </ol>
                                    <code className="block break-all bg-slate-50 p-3">
                                        python3 -IB /usr/local/lib/harbor/takeover.py {site.name} {names[0]}{' '}
                                        {names.join(' ')}
                                    </code>
                                    <p className="mt-2">
                                        Review the preview digest before applying. Verify the served leaf, public trust
                                        and autonomous renewal before retiring the old job. Shared or unmatched bindings
                                        require manual review.
                                    </p>
                                </details>
                            ) : (
                                <p className="text-xs text-slate-500">Review certificate bindings before takeover.</p>
                            )}
                        </div>
                    );
                })}
            </div>
        </Panel>
    );
}
