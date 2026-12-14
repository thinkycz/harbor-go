import { useEffect, useState } from 'react';
import { Badge, Panel } from './Resources';
type Report = {
    decision: string;
    blockers: number;
    groups: {
        name: string;
        checks: { key: string; label: string; passed: boolean; manual: boolean; detail: string }[];
    }[];
};
export default function Handover({ server }: { server: number }) {
    const [report, set] = useState<Report>();
    const [failed, fail] = useState(false);
    const [revision, reload] = useState(0);
    useEffect(() => {
        const controller = new AbortController();
        fetch('/servers/' + server + '/readiness', { signal: controller.signal, cache: 'no-store' })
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
    }, [server, revision]);
    return (
        <>
            <Panel
                title="Forge handover"
                action={
                    <button
                        onClick={() => {
                            fail(false);
                            set(undefined);
                            reload(revision + 1);
                        }}
                    >
                        Refresh report
                    </button>
                }
            >
                <div className="space-y-2 p-5">
                    <p>
                        {failed
                            ? 'Report unavailable. Refresh to try again.'
                            : report
                              ? report.decision + ' · ' + report.blockers + ' outstanding checks'
                              : 'Checking saved evidence…'}
                    </p>
                    <p className="text-sm text-slate-500">
                        The final configuration needs 168 continuous hours of offline observation. Opening Harbor
                        interrupts that interval. Retirement requires separate approval.
                    </p>
                    <a className="quick" href={'/servers/' + server + '/handover'} download>
                        Download inventory and recovery guide
                    </a>
                </div>
            </Panel>
            {report?.groups.map((group, i) => (
                <Panel key={i} title={group.name}>
                    {group.checks.map((check) => (
                        <div key={check.key} className="border-t border-slate-100 p-4">
                            <Badge
                                state={check.passed ? 'Healthy' : check.manual ? 'Waiting for evidence' : 'Review'}
                            />{' '}
                            <strong>{check.label}</strong>
                            <p className="mt-1 text-sm text-slate-500">{check.detail}</p>
                        </div>
                    ))}
                </Panel>
            ))}
        </>
    );
}
