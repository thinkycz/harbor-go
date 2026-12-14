import { Link, router } from '@inertiajs/react';
import { useState } from 'react';
import { Panel, type Project, time, Badge } from './Resources';
import { postLocal } from './Manage';
import type { Deployment } from './Deploy';
import { unlock } from './SudoSession';

type Target = Pick<Project, 'name' | 'owner' | 'domain' | 'serverId' | 'branch' | 'repo'>;
export default function GoRelease({
    project,
    existing = false,
    directory = '',
    deployments = [],
}: {
    project: Target;
    existing?: boolean;
    directory?: string;
    deployments?: Deployment[];
}) {
    const [path, setPath] = useState(directory);
    const [message, set] = useState('');
    async function create() {
        set('Checking…');
        try {
            await unlock(project.serverId);
            const spec = {
                ...project,
                kind: 'Laravel Go + PostgreSQL',
                root: '/var/www/' + project.owner + '/' + project.owner,
                tls: true,
                database: false,
                instances: 1,
                workers: 1,
                scheduler: true,
                static: false,
                sqlite: false,
            };
            const result = await postLocal<{ operationId: number }>(
                '/servers/' + project.serverId + '/postgres-sites',
                { path, spec },
            );
            router.visit('/operations/' + result.operationId);
        } catch {
            set('Check the local checkout, published branch, DNS, unique owner and administrator access.');
        }
    }
    return (
        <Panel title="Laravel Go · PostgreSQL">
            <div className="space-y-3 break-words p-5">
                <p>
                    Deploys the published <strong>{project.branch}</strong> commit from your Mac. Push changes before
                    deploying.
                </p>
                {existing ? (
                    deployments.length ? (
                        deployments.map((d) => (
                            <Link
                                className="flex items-center justify-between border-t border-slate-100 py-3"
                                key={d.id}
                                href={'/operations/' + d.operationId}
                            >
                                <Badge state={d.status} />
                                {d.revision.slice(0, 10)} · {time(d.createdAt)}
                            </Link>
                        ))
                    ) : (
                        <p>No releases recorded yet.</p>
                    )
                ) : (
                    <>
                        <label>
                            Local checkout
                            <input value={path} onChange={(e) => setPath(e.target.value)} />
                        </label>
                        <p>
                            Requires Ubuntu or Debian on ARM64 or AMD64, Go 1.27.5, PostgreSQL and DNS pointing to this
                            server. Creates an isolated account, runs initial migrations and configures HTTPS, a worker
                            and a scheduler.
                        </p>
                        <button type="button" disabled={!path || message === 'Checking…'} onClick={create}>
                            Review new website
                        </button>
                        <p role="status">{message}</p>
                    </>
                )}
            </div>
        </Panel>
    );
}
