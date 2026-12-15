import Review, { type Mapping } from '../components/Review';
import Provision, { type Plan } from '../components/Provision';
import { Link, useForm } from '@inertiajs/react';
import { useState } from 'react';
import { ChevronRight, GitBranch, Globe, Plus, Search, Download, Code2 } from 'lucide-react';
import Shell, { useSection } from '../layouts/Shell';
import { Badge, Panel, time, type Machine, type Observation, type Project } from '../components/Resources';

export default function Projects({
    latest,
    plans,
    server,
    projects,
    inventory,
}: {
    server: Machine;
    latest: { projectId: number; operationId: number; status: string; createdAt: string }[];
    plans: Plan[];
    projects: Project[];
    inventory: Observation[];
}) {
    const [selected, setSelected] = useState(new URLSearchParams(window.location.search).get('review') ?? '');
    const batch = useForm({ projects: [] as Mapping[], confirm: false });
    function remove(item: Mapping) {
        batch.setData(
            'projects',
            batch.data.projects.filter((x) => x !== item),
        );
    }
    const selectedTab = useSection('list');
    const tab = ['import', 'create'].includes(selectedTab) ? selectedTab : 'list';
    const [healthFilter, healthState] = useState('');
    const [sort, order] = useState('name');
    const [query, search] = useState('');
    const [filter, setFilter] = useState('');
    const base = '/servers/' + server.id + '/projects';
    const routes = inventory.find((x) => x.kind === 'publicHTTP');
    function state(p: Project) {
        return routes?.issue ? 'Stale' : routes?.items.find((i) => i.name === p.domain)?.state || 'Unchecked';
    }
    function recent(p: Project) {
        return latest.find((d) => d.projectId === p.id)?.createdAt || '';
    }
    const visible = projects
        .filter(
            (p) =>
                (!healthFilter || state(p) === healthFilter) &&
                (!filter || filter === p.kind) &&
                [p.name, p.domain, p.branch, p.repo].join(' ').toLowerCase().includes(query.toLowerCase()),
        )
        .sort((a, b) => (sort === 'latest' ? recent(b).localeCompare(recent(a)) : a.name.localeCompare(b.name)));
    const discovered = inventory
        .filter((o) => o.kind === 'projects')
        .flatMap((obs) =>
            obs.items
                .filter(
                    (row) => !row.history && !projects.some((p) => p.serverId === obs.serverId && p.root === row.root),
                )
                .map((row) => ({ obs, row })),
        );
    return (
        <Shell
            title={tab === 'create' ? 'Add Website' : tab === 'import' ? 'Import websites' : 'Websites'}
            subtitle={
                tab === 'list'
                    ? server.name + ' · ' + projects.length + ' managed · ' + discovered.length + ' discovered'
                    : server.name
            }
            action={
                tab === 'list' ? (
                    <div className="flex flex-wrap gap-2">
                        <Link
                            className="inline-flex items-center gap-2 rounded-lg border border-slate-200 bg-panel px-3 py-2 font-medium hover:bg-slate-50"
                            href={base + '?tab=import'}
                        >
                            <Download size={16} /> Import{discovered.length ? ' (' + discovered.length + ')' : ''}
                        </Link>
                        <Link href={base + '?tab=create'} className="cta">
                            <Plus />
                            Add Website
                        </Link>
                    </div>
                ) : (
                    <Link href={base} className="quick">
                        ← All websites
                    </Link>
                )
            }
        >
            {tab === 'create' ? (
                <Provision key={server.id} servers={[server]} plans={plans} />
            ) : tab !== 'import' ? (
                <>
                    {discovered.length > 0 && (
                        <Panel title="Found on this server">
                            <p className="px-5 pt-4 text-slate-500">Review each setup once before making changes.</p>
                            {discovered
                                .filter(({ row }) =>
                                    [row.name, row.root, row.type]
                                        .join(' ')
                                        .toLowerCase()
                                        .includes(query.toLowerCase()),
                                )
                                .map(({ obs, row }) => (
                                    <Link
                                        className="flex items-center justify-between gap-4 border-b border-slate-100 p-5 hover:bg-slate-50"
                                        href={base + '?tab=import&review=' + encodeURIComponent(obs.id + row.root)}
                                        key={obs.id + row.root}
                                        onClick={() => setSelected(obs.id + row.root)}
                                    >
                                        <div>
                                            <strong>{row.name}</strong> · {row.type}
                                            <p className="break-all text-xs text-slate-500">{row.root}</p>
                                        </div>
                                        <span className="shrink-0 font-medium text-teal-700">Review setup →</span>
                                    </Link>
                                ))}
                        </Panel>
                    )}
                    {inventory
                        .filter((o) => o.kind === 'projects')
                        .flatMap((o) => o.items)
                        .filter((i) => i.history)
                        .map((i) => (
                            <details className="surface p-4 text-slate-500" key={i.root}>
                                <summary>Previous setup · {i.name}</summary>
                                <p>
                                    {i.history} · {i.root}. Keep these files until you have verified recovery.
                                </p>
                            </details>
                        ))}
                    {plans.length > 0 && (
                        <Link className="quick" href={base + '?tab=create'}>
                            {plans.length} unfinished provisioning plans →
                        </Link>
                    )}
                    <div className="surface">
                        <div className="flex flex-wrap items-center gap-3 p-4">
                            <div className="relative min-w-40 flex-1">
                                <Search className="absolute top-2.5 left-3 size-4 text-slate-400" />
                                <input
                                    className="pl-9"
                                    type="search"
                                    value={query}
                                    onChange={(e) => search(e.target.value)}
                                    aria-label="Search projects"
                                    placeholder="Search projects, domains or branches"
                                />
                            </div>
                            <select
                                className="w-auto"
                                aria-label="Filter by runtime"
                                value={filter}
                                onChange={(e) => setFilter(e.target.value)}
                            >
                                <option value="">All runtimes</option>
                                {[...new Set(projects.map((p) => p.kind))].map((k) => (
                                    <option key={k}>{k}</option>
                                ))}
                            </select>
                            <select
                                className="w-auto"
                                aria-label="Project health"
                                value={healthFilter}
                                onChange={(e) => healthState(e.target.value)}
                            >
                                <option value="">All health states</option>
                                {[...new Set(projects.map(state))].map((h) => (
                                    <option key={h}>{h}</option>
                                ))}
                            </select>
                            <select
                                className="w-auto"
                                aria-label="Order projects"
                                value={sort}
                                onChange={(e) => order(e.target.value)}
                            >
                                <option value="name">Name A–Z</option>
                                <option value="latest">Last deployed</option>
                            </select>
                        </div>
                        <div className="project-grid hidden bg-slate-50 py-3 text-xs font-medium text-slate-500 md:grid">
                            <span>Project</span>
                            <span>Branch</span>
                            <span>Health</span>
                            <span>Last deployment</span>
                            <span />
                        </div>
                        {visible.map((p) => {
                            const d = latest.find((d) => d.projectId === p.id);
                            const health = routes?.items.find((i) => i.name === p.domain);
                            const blocked = p.settings.workflow?.startsWith('blocked-');
                            const Icon = p.kind === 'Static site' ? Globe : Code2;
                            return (
                                <Link
                                    key={p.id}
                                    href={'/projects/' + p.id}
                                    className="project-grid group grid items-center border-t border-slate-100 py-4 hover:bg-blue-50/60"
                                >
                                    <div className="flex min-w-0 items-center gap-3">
                                        <span
                                            className={
                                                'grid size-9 shrink-0 place-items-center rounded-lg ' +
                                                (p.kind === 'Laravel PHP'
                                                    ? 'bg-rose-50 text-rose-600'
                                                    : 'bg-blue-50 text-blue-600')
                                            }
                                        >
                                            <Icon size={18} />
                                        </span>
                                        <div className="min-w-0">
                                            <strong
                                                className="block truncate font-semibold text-slate-900 group-hover:text-blue-700"
                                                title={p.name}
                                            >
                                                {p.name}
                                            </strong>
                                            <p className="mt-1 truncate text-xs text-slate-500">
                                                {p.kind} {p.settings.php} {p.domain !== p.name ? ' · ' + p.domain : ''}
                                            </p>
                                        </div>
                                    </div>
                                    <span className="hidden min-w-0 items-center gap-1.5 text-xs md:flex">
                                        <GitBranch size={15} />
                                        <span className="truncate">{p.branch || 'Unknown'}</span>
                                    </span>
                                    <span title={health?.review}>
                                        <Badge state={routes?.issue ? 'Stale' : health?.state || 'Unchecked'} />
                                    </span>
                                    <div className="col-span-2 flex items-center gap-2 text-xs md:col-span-1">
                                        {d ? (
                                            <>
                                                <Badge state={d.status} />
                                                <span className="text-slate-500">{time(d.createdAt)}</span>
                                            </>
                                        ) : (
                                            <span className="text-slate-500">
                                                {blocked
                                                    ? 'Deployment blocked'
                                                    : p.settings.trigger === 'active'
                                                      ? 'Managed externally'
                                                      : 'No deployments'}
                                            </span>
                                        )}
                                    </div>
                                    <ChevronRight className="hidden size-4 text-slate-400 group-hover:text-blue-600 md:block" />
                                </Link>
                            );
                        })}
                        {!visible.length && (
                            <div className="p-8 text-center text-slate-500">
                                {projects.length ? (
                                    'No projects match your filters.'
                                ) : (
                                    <>
                                        No projects on this server yet.{' '}
                                        <Link className="quick" href={base + '?tab=import'}>
                                            Review discovered sites
                                        </Link>
                                    </>
                                )}
                            </div>
                        )}
                    </div>
                </>
            ) : (
                <>
                    {batch.data.projects.length > 0 && (
                        <Panel title={'Reviewed mappings · ' + batch.data.projects.length}>
                            <div className="space-y-3 p-5">
                                <p>
                                    Review the list before saving. External triggers stay marked active. No server
                                    changes will be made.
                                </p>
                                {batch.data.projects.map((x) => (
                                    <div key={x.serverId + x.root} className="flex items-center justify-between gap-2">
                                        <span>
                                            {server.name} · {x.domain} · {x.kind} · {x.branch} ·{' '}
                                            {Object.keys(x.links).length} links
                                        </span>
                                        <button onClick={() => remove(x)}>Remove</button>
                                    </div>
                                ))}
                                {batch.hasErrors && <p role="alert">{Object.values(batch.errors).join(' ')}</p>}
                                <button
                                    className="primary"
                                    disabled={batch.processing}
                                    onClick={async () => {
                                        const trusted = await fetch('/servers/' + server.id + '/sudo-session', {
                                            cache: 'no-store',
                                        })
                                            .then(
                                                async (response) =>
                                                    response.ok && (await response.json()).trust === 'trusted',
                                            )
                                            .catch(() => false);
                                        if (
                                            trusted ||
                                            confirm(
                                                'Save all ' +
                                                    batch.data.projects.length +
                                                    ' reviewed mappings locally with external triggers marked active?',
                                            )
                                        ) {
                                            batch.transform((data) => ({ ...data, confirm: true }));
                                            batch.post('/project-adoptions/batch', {
                                                onSuccess: () => {
                                                    batch.reset();
                                                    setSelected('');
                                                },
                                            });
                                        }
                                    }}
                                >
                                    Confirm local adoption
                                </button>
                            </div>
                        </Panel>
                    )}
                    <Panel title={'Discovered · ' + discovered.length}>
                        {!discovered.length && (
                            <p className="p-5">
                                No unassigned sites.{' '}
                                <Link className="text-teal-700" href={'/servers/' + server.id}>
                                    Scan a server
                                </Link>
                            </p>
                        )}
                        {discovered.map(({ obs, row }) => {
                            const key = obs.id + row.root;
                            const draft = batch.data.projects.find(
                                (x) => x.serverId === obs.serverId && x.root === row.root,
                            );
                            return (
                                <div key={key} className="border-b border-slate-100">
                                    <div className="flex flex-wrap items-center justify-between gap-3 p-5">
                                        <div>
                                            <strong>{row.name}</strong> · {row.type} · {server.name}
                                            <p className="mt-1 break-all text-xs text-slate-500">
                                                {row.root} · {time(obs.checkedAt)} · {obs.issue || row.review}
                                            </p>
                                        </div>
                                        <button onClick={() => setSelected(selected === key ? '' : key)}>
                                            {selected === key ? 'Close' : draft ? 'Edit reviewed mapping' : 'Review'}
                                        </button>
                                    </div>
                                    {selected === key && (
                                        <Review
                                            key={key}
                                            draft={draft}
                                            stage={(mapping) => {
                                                batch.setData('projects', [
                                                    ...batch.data.projects.filter((x) => x !== draft),
                                                    mapping,
                                                ]);
                                                setSelected('');
                                            }}
                                            row={row}
                                            obs={obs}
                                            inventory={inventory}
                                        />
                                    )}
                                </div>
                            );
                        })}
                    </Panel>
                </>
            )}
        </Shell>
    );
}
