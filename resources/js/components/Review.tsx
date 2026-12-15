import { useTrustedServer } from './SudoSession';
import { useForm } from '@inertiajs/react';
import { useState } from 'react';
import type { Item, Project, Observation } from './Resources';

const types = ['Laravel PHP', 'Laravel Go', 'Next.js', 'Static site', 'Unknown'];

export type Mapping = {
    serverId: number;
    updatedAt: string;
    root: string;
    current: string;
    checkedAt: string | null;
    name: string;
    domain: string;
    kind: string;
    repo: string;
    deployKey: string;
    branch: string;
    workflow: string;
    trigger: string;
    php: string;
    links: Item;
};
export default function Review({
    stage,
    draft,
    row,
    obs,
    inventory,
    project,
}: {
    project?: Project;
    stage?: (mapping: Mapping) => void;
    draft?: Mapping;
    row: Item;
    obs: Observation;
    inventory: Observation[];
}) {
    const trusted = useTrustedServer();
    const sources = inventory.filter(
        (x) =>
            x.serverId === obs.serverId &&
            !x.issue &&
            [
                'systemd',
                'nginx',
                'supervisor',
                'cron',
                'rootCron',
                'projectCron',
                'systemCron',
                'certificates',
                'mysql',
                'postgresql',
            ].includes(x.kind),
    );
    const choices = sources.flatMap((x) =>
        x.items.map((i) => ({
            key: x.kind + ':' + i.name,
            detail: [i.owner, i.directory || i.domains || i.task].filter(Boolean).join(' · '),
            suggested: !!(
                i.directory?.startsWith(row.root + '/') ||
                i.task?.startsWith(row.root + '/') ||
                row.sites.split(' ').includes(i.name) ||
                row.domains.split(' ').includes(i.name) ||
                (x.kind === 'certificates' &&
                    (i.domains?.split(' ').some((d) => row.domains.split(' ').includes(d)) ||
                        sources.some(
                            (o) =>
                                o.kind === 'nginx' &&
                                o.items.some(
                                    (site) =>
                                        row.sites.split(' ').includes(site.name) &&
                                        site.certificates?.split(' ').includes(i.name),
                                ),
                        )))
            ),
        })),
    );
    for (const key of Object.keys(project?.links ?? {})) {
        if (!choices.some((c) => c.key === key))
            choices.push({ key, detail: 'Unavailable in this scan. Rescan or unlink.', suggested: true });
    }
    const links: Item =
        project?.links ?? Object.fromEntries(choices.filter((x) => x.suggested).map((x) => [x.key, 'uncertain']));
    const [filter, setFilter] = useState('');
    const form = useForm({
        serverId: obs.serverId,
        updatedAt: project?.updatedAt ?? '',
        root: row.root,
        current: row.current,
        checkedAt: obs.checkedAt,
        name: project?.name ?? row.name,
        domain: project?.domain ?? row.domains.split(' ')[0].replace(/^_$/, ''),
        kind: project?.kind ?? row.type,
        deployKey: project?.settings.deployKey ?? '',
        repo: project?.repo ?? row.repo,
        branch: project?.branch ?? row.branch,
        workflow: project?.settings.workflow || 'standard',
        trigger: project?.settings.trigger || 'active',
        php: project?.settings.php ?? row.php ?? '',
        links,
        ...draft,
    });
    return (
        <form
            className="space-y-4 bg-slate-50 p-5"
            onSubmit={(e) => {
                e.preventDefault();
                if (project) {
                    if (
                        trusted ||
                        confirm(
                            'Save this mapping with the observed release? Changing runtime resets saved deployment commands.',
                        )
                    )
                        form.put('/project-adoptions/' + project.id);
                } else if (stage) stage({ ...form.data, trigger: 'active' });
                else form.post('/project-adoptions');
            }}
        >
            <div className="grid gap-3 break-all rounded-lg border border-slate-200 bg-panel p-4 sm:grid-cols-2">
                <div>
                    <h3 className="mb-2 font-semibold">Detected on server</h3>
                    <p>
                        {row.type} · {row.runtime || 'Check runtime'} · {row.owner}
                    </p>
                    <p>
                        {row.root} → {row.current}
                    </p>
                    <p>Revision · {row.revision || 'Unknown'}</p>
                    {row.php && <p>nginx PHP-FPM socket · {row.php}</p>}
                    <p>Storage · {row.storage}</p>
                    <p>Environment · {row.environment}</p>
                </div>
                <div>
                    <h3 className="mb-2 font-semibold">Harbor deployment requirements</h3>
                    <p className={row.releases === 'Yes' ? '' : 'text-amber-800'}>
                        Current link into releases · {row.releases === 'Yes' ? 'Verify target' : 'Missing'}
                    </p>
                    {form.data.kind.startsWith('Laravel') && (
                        <p>
                            Shared environment{form.data.kind === 'Laravel PHP' ? ' and storage' : ''} under {row.root}{' '}
                            or its shared directory
                        </p>
                    )}
                    {['Laravel Go', 'Next.js'].includes(form.data.kind) && (
                        <p>Managed nginx upstream for server processes</p>
                    )}
                    <p>Exclusive nginx site and verified worker ownership</p>
                </div>
            </div>
            <p>
                Saving changes only the local mapping. SSH cannot verify external deployment triggers. Deployments and
                rollbacks stay blocked until you record that triggers are paused or absent.
            </p>
            {project && (
                <p className="break-all">
                    Saved release · {project.settings.current || 'None'}
                    <br />
                    Detected · {row.type} · {row.repo || 'No repository'} · {row.branch || 'No branch'}
                </p>
            )}
            <div className="grid gap-3 md:grid-cols-2">
                {(['name', 'domain', 'repo', 'branch'] as const).map((key) => (
                    <label key={key} className="capitalize">
                        {key}
                        <input value={form.data[key]} onChange={(e) => form.setData(key, e.target.value)} />
                    </label>
                ))}
                {(form.data.repo || form.data.deployKey) && (
                    <label className="md:col-span-2">
                        Git deploy key on the server
                        <input
                            value={form.data.deployKey}
                            placeholder="harbor-project"
                            pattern="harbor-[A-Za-z0-9_-]{1,64}"
                            onChange={(e) => form.setData('deployKey', e.target.value)}
                        />
                        <small>
                            Enter only a filename from the owner's ~/.ssh directory. Leave blank for default SSH access.
                        </small>
                    </label>
                )}
                <label>
                    Project type
                    <select value={form.data.kind} onChange={(e) => form.setData('kind', e.target.value)}>
                        {types.map((t) => (
                            <option key={t}>{t}</option>
                        ))}
                    </select>
                </label>
                <label>
                    External deployments · CI or hosting panel
                    <select
                        disabled={!!stage}
                        value={form.data.trigger}
                        onChange={(e) => form.setData('trigger', e.target.value)}
                    >
                        <option value="unknown">Needs review</option>
                        <option value="active">Active · block manual deployment</option>
                        <option value="paused">Paused by operator</option>
                        <option value="none">No external trigger</option>
                    </select>
                </label>
                <label>
                    Deployment workflow
                    <select value={form.data.workflow} onChange={(e) => form.setData('workflow', e.target.value)}>
                        <option value="standard">Standard runtime template</option>
                        <option value="static-release">Static · activate without a build</option>
                        <option value="php-assets-first">PHP · assets before optimization</option>
                        <option value="php-assets-last">PHP · assets after migration</option>
                        <option value="blocked-reset">Blocked · destructive database reset</option>
                        <option value="blocked-layout">Blocked · in-place checkout</option>
                    </select>
                </label>
                {form.data.kind === 'Laravel PHP' && (
                    <label>
                        PHP CLI version · blank uses server default
                        <input
                            placeholder="8.4"
                            pattern="8[.][0-9]"
                            value={form.data.php}
                            onChange={(e) => form.setData('php', e.target.value)}
                        />
                        {project?.settings.build && <small>Review saved commands separately before deploying.</small>}
                    </label>
                )}
                <label>
                    Find linked resources
                    <input
                        placeholder="Search by name or path"
                        value={filter}
                        onChange={(e) => setFilter(e.target.value)}
                    />
                </label>
            </div>
            <div className="max-h-60 overflow-y-auto">
                {choices
                    .filter((x) =>
                        filter ? (x.key + x.detail).includes(filter) : x.suggested || form.data.links[x.key],
                    )
                    .map((x) => (
                        <label className="mb-2 flex flex-wrap items-center justify-between" key={x.key}>
                            {x.key} {x.detail}
                            <select
                                className="max-w-40"
                                value={form.data.links[x.key] ?? ''}
                                onChange={(e) => {
                                    const updated = { ...form.data.links };
                                    if (e.target.value) updated[x.key] = e.target.value;
                                    else delete updated[x.key];
                                    form.setData('links', updated);
                                }}
                            >
                                <option value="">Unlinked</option>
                                <option value="uncertain">Uncertain</option>
                                <option value="shared">Shared</option>
                                <option value="exclusive">Exclusive</option>
                            </select>
                        </label>
                    ))}
            </div>
            {form.hasErrors && (
                <p role="alert" className="text-red-700">
                    {Object.values(form.errors).join(' ')}
                </p>
            )}
            <button className="primary" disabled={form.processing || !!obs.issue}>
                {project ? 'Save mapping' : stage ? 'Add to reviewed list' : 'Adopt project'}
            </button>
        </form>
    );
}
