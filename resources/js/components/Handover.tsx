import { useEffect, useState } from 'react';
import { Badge, Panel } from './Resources';
import EvidenceReview from './EvidenceReview';
import { unlock } from './SudoSession';
import { postLocal } from './Manage';

type Check = {
    key: string;
    label: string;
    status: string;
    passed: boolean;
    manual: boolean;
    detail: string;
    evidenceScope?: string;
};
type Group = { id: number; name: string; scope: string; checks: Check[] };
type Report = {
    status: string;
    nextAction: string;
    history?: { recordedAt: string };
    groups: Group[];
    renewals: Check[] | null;
    recovery:
        | {
              domain: string;
              projectId: number;
              latest?: string;
              verified?: string;
              failed?: boolean;
              scope: string;
              keyAvailable: boolean;
              readable: boolean;
              previousRecorded: boolean;
              restoreMs?: number;
              components: Check[];
          }[]
        | null;
    observation: {
        checked: number;
        active: boolean;
        since?: number;
        healthyHours: number;
        requiredHours: number;
        verified: boolean;
        windows?: { start: number; end: number }[];
        offlineVerified: boolean;
        routes: number;
        alerts: number;
    };
};

function label(state: string) {
    if (state === 'not_applicable') return 'Not applicable';
    return state === 'collecting_evidence' ? 'Collecting evidence' : state.charAt(0).toUpperCase() + state.slice(1);
}
function when(stamp: number) {
    return new Date(stamp * 1000).toLocaleString();
}
function Checks({ checks, review }: { checks: Check[]; review?: { path: string; group: Group; reload: () => void } }) {
    return checks.map((c) => (
        <div key={c.key + c.label} className="border-t border-slate-100 py-3 wrap-anywhere">
            <Badge state={label(c.status)} /> <strong>{c.label}</strong>
            {!c.passed && <p className="mt-1 text-sm">{c.detail}</p>}
            {c.passed && c.detail && (
                <details className="mt-1 text-sm">
                    <summary className="cursor-pointer">Evidence</summary>
                    {c.detail}
                </details>
            )}
            {review && c.manual && (
                <EvidenceReview
                    path={review.path}
                    scope={c.evidenceScope ?? review.group.scope}
                    projectId={review.group.id}
                    criterion={c.key}
                    passed={c.passed}
                    reload={review.reload}
                />
            )}
        </div>
    ));
}

function ObservationReview({ report, path, reload }: { report: Report; path: string; reload: () => void }) {
    const o = report.observation;
    const [message, setMessage] = useState('');
    const [saving, setSaving] = useState(false);
    const [index, select] = useState(0);
    const interval = o.windows?.[index];
    const [confirm, setConfirm] = useState(false);
    async function save(key: string, file?: File) {
        const c = report.groups[0].checks.find((item) => item.key === key);
        if (!c || saving) return;
        setSaving(true);
        try {
            if (file && file.size > 128 * 1024) throw Error();
            await postLocal(path, {
                key,
                scope: c.evidenceScope,
                projectId: 0,
                confirmOffline: confirm,
                start: interval?.start,
                end: interval?.end,
                evidence: await file?.text(),
            });
            reload();
        } catch {
            setMessage(
                'Could not verify this evidence. Refresh the report and check the interval and monitoring configuration.',
            );
        } finally {
            setSaving(false);
        }
    }
    return (
        <Panel title="Unattended operation">
            <div className="space-y-3 p-5 text-sm">
                <strong>
                    Server monitoring · {o.healthyHours} / {o.requiredHours} hours
                </strong>
                <progress
                    aria-label="Continuous healthy hours"
                    className="block w-full accent-blue-600"
                    max={o.requiredHours}
                    value={Math.min(o.healthyHours, o.requiredHours)}
                />
                <p>
                    Harbor can stay open. A changed configuration, failed check or gap over 15 minutes resets the
                    interval.
                </p>
                {o.verified ? (
                    <Badge state="Verified" />
                ) : o.healthyHours >= o.requiredHours ? (
                    <label>
                        Import reviewed seven-day evidence{' '}
                        <input
                            type="file"
                            accept=".json"
                            className="block w-full"
                            disabled={saving}
                            onChange={(event) => {
                                const file = event.target.files?.[0];
                                if (file) void save('observation', file);
                                event.target.value = '';
                            }}
                        />
                    </label>
                ) : (
                    <Badge state={o.active ? 'Collecting evidence' : 'Unknown'} />
                )}
                <hr className="border-slate-200" />
                {o.since && <p>Current interval started {when(o.since)}.</p>}
                <strong>One hour with Harbor closed</strong>
                {o.offlineVerified ? (
                    <p>{report.groups[0].checks.find((c) => c.key === 'offline_hour')?.detail}</p>
                ) : (
                    <>
                        <p>
                            Harbor automatically matches clean quits with server samples when you reopen it. Allow about
                            70 minutes. Only confirm older intervals if you personally verified them.
                        </p>
                        {interval && (
                            <>
                                <label className="block">
                                    Healthy interval to review
                                    <select
                                        className="block w-full"
                                        value={index}
                                        onChange={(event) => {
                                            setConfirm(false);
                                            select(Number(event.target.value));
                                        }}
                                    >
                                        {o.windows?.map((w, i) => (
                                            <option value={i} key={w.end}>
                                                {when(w.start)} – {when(w.end)}
                                            </option>
                                        ))}
                                    </select>
                                </label>
                                <label className="block">
                                    <input
                                        type="checkbox"
                                        checked={confirm}
                                        onChange={(e) => setConfirm(e.target.checked)}
                                    />{' '}
                                    I verified worker and scheduler activity and Harbor stayed closed from{' '}
                                    {when(interval.start)} to {when(interval.end)}.
                                </label>
                                <button disabled={!confirm || saving} onClick={() => void save('offline_hour')}>
                                    Record offline test
                                </button>
                            </>
                        )}
                    </>
                )}
                <p role="status">{message}</p>
            </div>
        </Panel>
    );
}

export default function Handover({ server }: { server: number }) {
    const [report, set] = useState<Report>();
    const [failed, fail] = useState(false);
    const [revision, reload] = useState(0);
    const [includeSiteFiles, setIncludeSiteFiles] = useState(false);
    const [recovering, setRecovering] = useState(false);
    const [feedback, setFeedback] = useState('');
    async function verify(projectId = 0) {
        setRecovering(true);
        setFeedback('Review the local restore in Harbor.');
        try {
            if (includeSiteFiles) {
                try {
                    await unlock(server);
                } catch {
                    setFeedback('Administrator access unavailable. No files copied.');
                    return;
                }
            }
            const result = await postLocal<{ task: string }>(base + '/backup-checks', {
                latest: true,
                projectId,
                includeSiteFiles,
            });
            setIncludeSiteFiles(false);
            for (;;) {
                const response = await fetch('/activity/live', { cache: 'no-store' });
                if (!response.ok) throw Error();
                const rows: { id: string; finished?: string; events: { stage: string }[] }[] = await response.json();
                const task = rows.find((t) => t.id === result.task);
                if (!task) throw Error();
                setFeedback(task.events.at(-1)?.stage ?? 'Checking recovery…');
                if (task.finished) break;
                await new Promise((resolve) => window.setTimeout(resolve, 1500));
            }
            refresh();
        } catch {
            setFeedback('Check Activity for a running restore and review access to local backups before retrying.');
        } finally {
            setRecovering(false);
        }
    }
    const base = '/servers/' + server;
    const path = base + '/readiness';
    function refresh() {
        fail(false);
        set(undefined);
        reload((n) => n + 1);
    }
    useEffect(() => {
        const controller = new AbortController();
        fetch(path, { signal: controller.signal, cache: 'no-store' })
            .then((r) => {
                if (!r.ok) throw Error();
                return r.json();
            })
            .then((r) => {
                if (!controller.signal.aborted) set(r);
            })
            .catch(() => {
                if (!controller.signal.aborted) fail(true);
            });
        return () => controller.abort();
    }, [path, revision]);
    if (!report)
        return (
            <Panel title="Operational health">
                <div role="status" className="p-5">
                    {failed ? (
                        <>
                            <p>Report unavailable.</p>
                            <button onClick={refresh}>Try again</button>
                        </>
                    ) : (
                        'Checking saved evidence…'
                    )}
                </div>
            </Panel>
        );
    const o = report.observation;
    const sites = report.groups.slice(1);
    const gaps = sites.filter((g) => g.checks.some((c) => c.key === 'monitor' && c.status === 'review'));
    return (
        <>
            <Panel title="Operational health" action={<button onClick={refresh}>Refresh report</button>}>
                <div className="space-y-3 p-5">
                    <p role="status">
                        <Badge state={label(report.status)} /> {report.nextAction}
                    </p>
                    <p>
                        {sites.length} websites ·{' '}
                        {o.checked
                            ? o.routes + ' monitored routes · ' + o.alerts + ' alerts · ' + when(o.checked)
                            : 'Refresh inventory for current monitoring data'}
                    </p>
                    <div className="flex flex-wrap gap-3 text-sm">
                        <a className="quick" href={base + '?tab=monitoring'}>
                            Monitoring
                        </a>
                        <a className="quick" href={base + '?tab=certificates'}>
                            Certificates
                        </a>
                        <a className="quick" href={base + '/backups'}>
                            Backups
                        </a>
                        <a className="quick" href={base + '/handover'} download>
                            Download recovery guide
                        </a>
                    </div>
                </div>
            </Panel>
            <Panel title="Infrastructure">
                <div className="px-5">
                    <Checks
                        review={{ path, group: report.groups[0], reload: refresh }}
                        checks={report.groups[0].checks.filter((c) => !['observation', 'offline_hour'].includes(c.key))}
                    />
                </div>
            </Panel>
            <Panel title="Managed certificate renewal">
                <div className="space-y-2 p-5">
                    {gaps.map((g) => (
                        <p key={g.id}>
                            <Badge state="Review" /> {g.name} · {g.checks.find((c) => c.key === 'monitor')?.detail}
                        </p>
                    ))}
                    {report.renewals?.length ? (
                        <details>
                            <summary className="cursor-pointer">
                                {report.renewals.filter((c) => c.passed).length} of {report.renewals.length} scheduled
                                renewals verified
                            </summary>
                            <Checks checks={report.renewals} />
                        </details>
                    ) : (
                        <p>Refresh certificate inventory to check automatic renewals.</p>
                    )}
                </div>
            </Panel>
            <Panel title="Website recovery">
                <div className="p-5">
                    <p className="mb-3 text-sm">
                        Test the latest encrypted archives on this Mac. Temporary restores are discarded. A database
                        test covers only the database.
                    </p>
                    <label className="mb-3 flex items-start gap-2 text-sm">
                        <input
                            type="checkbox"
                            checked={includeSiteFiles}
                            disabled={recovering}
                            onChange={(e) => setIncludeSiteFiles(e.target.checked)}
                        />
                        Also save new encrypted copies of application files, uploads and private settings from eligible
                        dynamic sites. Requires administrator access. Keep the archives and keys private on this Mac.
                    </label>
                    <button
                        className="mb-3"
                        disabled={recovering || !report.recovery?.some((b) => b.latest && b.keyAvailable)}
                        onClick={() => void verify()}
                    >
                        Verify all websites
                    </button>
                    {feedback && (
                        <p role="status" className="mb-3 text-sm">
                            {feedback}
                        </p>
                    )}
                    {report.recovery?.map((b) => (
                        <details key={b.projectId} className="border-t border-slate-100 py-2 wrap-anywhere">
                            <summary className="cursor-pointer">
                                <Badge
                                    state={
                                        b.failed
                                            ? 'Restore failed'
                                            : !b.readable
                                              ? 'Unknown'
                                              : b.verified && b.keyAvailable
                                                ? b.components.every((c) => c.passed)
                                                    ? 'Verified'
                                                    : 'Archive verified'
                                                : 'Review'
                                    }
                                />{' '}
                                {b.domain} · {b.scope}
                            </summary>
                            <p className="text-sm">
                                {!b.readable
                                    ? 'Backup folder unavailable.'
                                    : !b.latest
                                      ? 'No local backup found.'
                                      : 'Latest backup ' +
                                        new Date(b.latest).toLocaleString() +
                                        (b.keyAvailable ? ' · Key available' : ' · Key missing') +
                                        (b.verified
                                            ? ' · Restore tested ' + new Date(b.verified).toLocaleString()
                                            : ' · Restore test pending')}
                            </p>
                            <p className="text-sm">
                                {b.restoreMs ? 'Restore duration ' + (b.restoreMs / 1000).toFixed(1) + ' s · ' : ''}
                                {b.previousRecorded
                                    ? 'Previous release recorded. Check database compatibility before rollback.'
                                    : 'No previous release recorded for rollback.'}
                            </p>
                            {b.latest && b.keyAvailable ? (
                                <button disabled={recovering} onClick={() => void verify(b.projectId)}>
                                    Verify recovery
                                </button>
                            ) : (
                                <a className="quick" href={base + '/backups'}>
                                    Review backups →
                                </a>
                            )}
                            <Checks
                                checks={b.components}
                                review={{
                                    path,
                                    group: { id: b.projectId, name: b.domain, scope: '', checks: b.components },
                                    reload: refresh,
                                }}
                            />
                            <details className="my-4 space-y-3">
                                <summary>Rebuild {b.domain} on a fresh server</summary>
                                <ol className="list-decimal space-y-3 pl-5 text-sm">
                                    <li>
                                        Open{' '}
                                        <a className="underline" href={'/projects/' + b.projectId}>
                                            website settings
                                        </a>{' '}
                                        and record the revision, runtime versions and service definitions.
                                    </li>
                                    <li>
                                        Use{' '}
                                        <a className="underline" href="/servers">
                                            Add server
                                        </a>{' '}
                                        for an isolated test host. Verify the host identity and install the matching
                                        runtime. Keep public DNS unchanged and disable outbound messages, workers and
                                        scheduled jobs.
                                    </li>
                                    <li>
                                        Deploy the verified revision with test settings. Keep production credentials and
                                        data on this Mac. Check the encrypted environment and secret recovery procedure
                                        privately.
                                    </li>
                                    <li>
                                        Open{' '}
                                        <a className="underline" href={base + '/backups'}>
                                            Backups
                                        </a>{' '}
                                        to test a separate local restore. Verify uploads and database integrity. Use
                                        only synthetic fixtures on the isolated server.
                                    </li>
                                    <li>
                                        Test sign-in, a file upload, queue processing, one scheduled run and rollback.
                                        Record each result above. Record the full rebuild only after testing the
                                        reconstructed website.
                                    </li>
                                </ol>
                            </details>
                        </details>
                    ))}
                </div>
            </Panel>
            <ObservationReview report={report} path={path} reload={refresh} />
            <Panel title="Website checks">
                <div className="px-5">
                    {sites.map((g) => {
                        const count = g.checks.filter((c) => !c.passed).length;
                        return (
                            <details key={g.id} className="border-t border-slate-100 py-3 wrap-anywhere">
                                <summary className="cursor-pointer">
                                    <Badge
                                        state={
                                            count
                                                ? g.checks.some((c) => c.status === 'unknown')
                                                    ? 'Unknown'
                                                    : 'Review'
                                                : 'Healthy'
                                        }
                                    />{' '}
                                    {g.name} {count > 0 && '· ' + count + ' to check'}
                                </summary>
                                <a className="quick" href={'/projects/' + g.id}>
                                    Open website
                                </a>
                                <Checks checks={g.checks} review={{ path, group: g, reload: refresh }} />
                            </details>
                        );
                    })}
                </div>
            </Panel>
            {report.history && (
                <Panel title="Server history">
                    <div className="p-5">
                        <p>Forge retired and subscription cancelled</p>
                        <p className="text-sm">
                            Owner confirmation recorded {new Date(report.history.recordedAt).toLocaleString()}
                        </p>
                    </div>
                </Panel>
            )}
        </>
    );
}
