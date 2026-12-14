import type { Item } from './Resources';

export default function Certificates({ certificate: c, time }: { certificate: Item; time: (value: string) => string }) {
    const next = c.nextCheck;
    const fields = [
        ['Issued', c.issued],
        ['Time remaining', c.days ? (Number(c.days) < 0 ? 'Expired' : c.days + ' days') : 'Unknown'],
        ['Renewal method', c.renewal?.startsWith('Possible cron job') ? 'Cron · unconfirmed' : c.renewal],
        ...(c.switched ? [['Origin switched', time(c.switched)]] : []),
        ['Renewal simulation', c.simulation ? time(c.simulation) : 'No recorded dry run'],
        ['Automatic checks', c.timer || 'Unverified'],
        ['Scheduled replacement', c.lastRenewal ? time(c.lastRenewal) : 'Awaiting evidence'],
        ['Next check', next?.includes('T') && !Number.isNaN(Date.parse(next)) ? time(next) : next],
    ];
    return (
        <div className="mt-3 space-y-2 text-xs">
            <dl className="grid gap-3 rounded-lg bg-slate-50 p-3 sm:grid-cols-2 xl:grid-cols-4">
                {fields.map(([label, value]) => (
                    <div key={label}>
                        <dt className="text-slate-500">{label}</dt>
                        <dd className="mt-1 font-medium break-words">{value || 'Unknown'}</dd>
                    </div>
                ))}
            </dl>
            {c.renewalFailure && <p className="text-red-700">{c.renewalFailure}</p>}
            {c.fingerprint && (
                <details>
                    <summary>Certificate fingerprints</summary>
                    <p className="break-all font-mono">Current · {c.fingerprint}</p>
                    {c.previousFingerprint && <p className="break-all font-mono">Previous · {c.previousFingerprint}</p>}
                </details>
            )}
            {c.renewalHistory && (
                <details>
                    <summary>Deployment hook history</summary>
                    <p className="whitespace-pre-wrap">{c.renewalHistory}</p>
                </details>
            )}
            {c.localTLS && <p>{c.localTLS}</p>}
            {c.renewal === 'Cloudflare Origin CA' && <p>Verify the proxy and origin separately.</p>}
        </div>
    );
}
