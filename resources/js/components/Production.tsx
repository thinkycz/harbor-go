import { useState } from 'react';
import { postLocal } from './Manage';
import { unlock } from './SudoSession';
import { Panel, type Machine, type Project } from './Resources';

interface Status {
    access: 'private' | 'public';
    revision: string;
    configured: string[];
    required: string[];
    blockers: string[];
    ownerChecks: string[];
    publicPreview: boolean;
    previewVerified: boolean;
    capturedMail: boolean;
    attested: boolean;
    nextAction: string;
}

export function Production({ project, server }: { project: Project; server: Machine }) {
    const [state, set] = useState<Status>();
    const [busy, working] = useState(false);
    const [error, report] = useState('');
    async function run(action: string) {
        working(true);
        report('');
        try {
            await unlock(server.id);
            const result = await postLocal<Status>('/projects/' + project.id + '/production', { action });
            set(result);
        } catch {
            set(undefined);
            report('Review cancelled or incomplete. Check Activity and verify access before retrying.');
        } finally {
            working(false);
        }
    }
    return (
        <Panel title="Production access">
            <div className="space-y-4 p-5">
                <p>Check the active release, dedicated Redis, queue workers, scheduler and HTTPS access.</p>
                <button type="button" className="quick" disabled={busy} onClick={() => void run('status')}>
                    {busy ? 'Checking production…' : 'Check launch readiness'}
                </button>
                {error && <p role="alert">{error}</p>}
                {state && (
                    <>
                        <p role="status">
                            <strong>
                                {state.access === 'private'
                                    ? 'Private preview'
                                    : state.publicPreview
                                      ? 'Public preview'
                                      : 'Public website'}
                            </strong>{' '}
                            · {state.revision.slice(0, 12) || 'No active revision'}
                        </p>
                        <a href={'https://' + project.domain} target="_blank" rel="noreferrer">
                            Open {project.domain}
                        </a>
                        {state.access === 'private' && (
                            <p>Sign in as preview with the password you saved during setup.</p>
                        )}
                        <details>
                            <summary>
                                Private configuration · {state.configured.length} of {state.required.length} present
                            </summary>
                            {state.required.map((k) => (
                                <p key={k}>
                                    {k} · {state.configured.includes(k) ? 'Configured' : 'Missing'}
                                </p>
                            ))}
                        </details>
                        {state.blockers.map((b) => (
                            <p key={b} role="alert">
                                {b}
                            </p>
                        ))}
                        <h3 className="font-medium">
                            Owner review {state.attested ? '· confirmed for this revision' : ''}
                        </h3>
                        <ul className="list-disc space-y-1 pl-5">
                            {state.ownerChecks.map((c) => (
                                <li key={c}>{c}</li>
                            ))}
                        </ul>
                        <p>{state.nextAction}</p>
                        <div className="flex flex-wrap gap-2">
                            {state.access === 'private' ? (
                                <>
                                    {state.previewVerified && state.capturedMail && (
                                        <div>
                                            <p>Anyone can open a public preview. Mail stays in Mailpit.</p>
                                            <button
                                                type="button"
                                                disabled={busy}
                                                onClick={() => void run('open_preview')}
                                            >
                                                Open preview without Harbor password
                                            </button>
                                        </div>
                                    )}
                                    <button type="button" disabled={busy} onClick={() => void run('configure')}>
                                        Update private settings
                                    </button>
                                    <button
                                        type="button"
                                        className="primary"
                                        disabled={busy || state.blockers.length > 0}
                                        onClick={() => void run('launch')}
                                    >
                                        Review public launch
                                    </button>
                                </>
                            ) : (
                                <button type="button" disabled={busy} onClick={() => void run('restrict')}>
                                    Restore private access
                                </button>
                            )}
                        </div>
                    </>
                )}
            </div>
        </Panel>
    );
}
