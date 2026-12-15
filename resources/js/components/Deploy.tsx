import { useTrustedServer } from './SudoSession';
import ScriptVersions from './ScriptVersions';
import { postLocal } from './Manage';
import GoRelease from './GoRelease';
import { useState } from 'react';
import { Link, useForm } from '@inertiajs/react';
import { Badge, Panel, time, useRefresh, type Project } from './Resources';

export interface Deployment {
    id: number;
    operationId: number;
    revision: string;
    previous: string;
    status: string;
    createdAt: string;
}
const builds: Record<string, string> = {
    'Laravel Go': 'if [ -f package.json ]; then npm ci; npm run build; fi\ngo build -o app .',
    'Next.js': 'npm ci\nnpm run build',
    'Static site': 'if [ -f package.json ]; then npm ci; npm run build; fi',
};
export default function Deploy(props: { project: Project; deployments: Deployment[] }) {
    return props.project.settings.interactive === 'postgres' ? (
        <GoRelease project={props.project} existing deployments={props.deployments} />
    ) : (
        <StandardDeploy {...props} />
    );
}
function StandardDeploy({ project: p, deployments }: { project: Project; deployments: Deployment[] }) {
    const [selectedRevision, selectRevision] = useState('');
    const trusted = useTrustedServer();
    const [migrationReviewed, approveMigration] = useState(false);
    const [scriptLoad, setScriptLoad] = useState('');
    const [reviewed, setReviewed] = useState('');
    const [inventory, showReleases] = useState('');
    async function releases() {
        showReleases('Checking…');
        try {
            const response = await fetch('/projects/' + p.id + '/checks?source=releases', { cache: 'no-store' });
            if (!response.ok) throw Error();
            showReleases(await response.text());
        } catch {
            showReleases('Could not inspect release directories. Check SSH access.');
        }
    }
    const [sha, setSha] = useState('');
    const [loading, setLoading] = useState(false);
    const [problem, setProblem] = useState('');
    async function preview() {
        setLoading(true);
        setSha('');
        setProblem('');
        try {
            const { revision: value } = await postLocal<{ revision: string }>(
                '/projects/' + p.id + '/deployment-previews',
                { ...form.data, selectedRevision },
            );
            setSha(value);
            setReviewed(reviewKey);
        } catch {
            setProblem('Could not resolve the branch as the project owner. Check Git access and SSH host trust.');
        } finally {
            setLoading(false);
        }
    }
    const cfg = p.settings;
    const php = p.kind === 'Laravel PHP';
    const go = p.kind === 'Laravel Go';
    const cli = 'php' + (cfg.php ?? '');
    const activeTrigger = cfg.trigger === 'active' || cfg.trigger === 'unknown';
    const blocked = cfg.workflow?.startsWith('blocked-');
    const assetsLast = cfg.workflow === 'php-assets-last';
    const assets = 'npm ci || npm install\nnpm run build';
    const phpBuild = [
        cli + ' "$(command -v composer)" install --no-dev --no-interaction --prefer-dist --optimize-autoloader',
        assetsLast
            ? cfg.migrate
                ? ''
                : assets
            : cfg.workflow === 'php-assets-first'
              ? assets
              : 'if [ -f package.json ]; then npm ci; npm run build; fi',
        cli + ' artisan optimize',
        cli + ' artisan storage:link',
    ]
        .filter(Boolean)
        .join('\n');
    const busy = deployments.some((d) => ['queued', 'running', 'unknown'].includes(d.status));
    useRefresh(3000, busy);
    const previous = deployments.find((d) => d.status === 'success')?.previous;
    const form = useForm({
        token: crypto.randomUUID().replaceAll('-', ''),
        scheme: cfg.scheme ?? 'https',
        health: cfg.health ?? (go ? '/up' : '/'),
        instances: Number(cfg.instances ?? 1),
        static: cfg.static === 'yes',
        build:
            cfg.build ?? (blocked || cfg.workflow === 'static-release' ? '' : php ? phpBuild : (builds[p.kind] ?? '')),
        migrate: cfg.migrate ?? '',
        post: cfg.post ?? '',
        confirm: false,
    });
    const reviewKey = JSON.stringify([form.data, selectedRevision, p.updatedAt]);
    async function restoreScript(id: string) {
        if (!id || (!trusted && !confirm('Replace the editable commands with this version? This does not deploy.')))
            return;
        setScriptLoad('Loading…');
        try {
            const response = await fetch('/projects/' + p.id + '/deployments/' + id + '/script', { cache: 'no-store' });
            if (!response.ok) throw new Error();
            const { build, migrate, post } = await response.json();
            form.setData({ ...form.data, build, migrate, post });
            approveMigration(false);
            setSha('');
            setScriptLoad('Loaded for review. Resolve the branch again.');
        } catch {
            setScriptLoad('No deploy script available for that operation.');
        }
    }
    function submit(rollback = false) {
        if (!rollback && (!sha || reviewed !== reviewKey)) return;
        if (
            !trusted &&
            !confirm(
                rollback
                    ? 'Restore the previous application release? Database changes will remain.'
                    : 'Deploy ' + p.branch + ' to ' + p.domain + ' as ' + p.owner + '?',
            )
        )
            return;
        form.transform((data) => ({
            ...data,
            confirm: true,
            rollbackTarget: rollback ? previous : '',
            selectedRevision: rollback ? '' : selectedRevision,
            migrationReviewed: trusted || migrationReviewed,
            expectedRevision: rollback ? '' : sha,
            reviewedAt: p.updatedAt,
        }));
        form.post('/projects/' + p.id + (rollback ? '/rollbacks' : '/deployments'));
    }
    return (
        <Panel title="Deployments">
            <details className="border-b border-slate-100">
                <summary className="p-4 text-sm font-medium">Deployment settings and advanced releases</summary>
                <form
                    onSubmit={(e) => {
                        e.preventDefault();
                        submit();
                    }}
                    className="space-y-4 p-5"
                >
                    <div className="grid gap-3 md:grid-cols-3">
                        <label>
                            Health protocol
                            <select value={form.data.scheme} onChange={(e) => form.setData('scheme', e.target.value)}>
                                <option>https</option>
                                <option>http</option>
                            </select>
                        </label>
                        <label>
                            Health path
                            <input value={form.data.health} onChange={(e) => form.setData('health', e.target.value)} />
                        </label>
                        {p.kind === 'Next.js' && (
                            <label>
                                Runtime
                                <select
                                    disabled={Boolean(cfg.provision)}
                                    value={form.data.static ? 'static' : 'node'}
                                    onChange={(e) => form.setData('static', e.target.value === 'static')}
                                >
                                    <option value="node">Node.js</option>
                                    <option value="static">Static export</option>
                                </select>
                            </label>
                        )}
                        {(go || (p.kind === 'Next.js' && !form.data.static)) && (
                            <label>
                                Instances
                                <input
                                    type="number"
                                    min={1}
                                    max={8}
                                    value={form.data.instances}
                                    onChange={(e) => form.setData('instances', Number(e.target.value))}
                                />
                            </label>
                        )}
                    </div>
                    <details>
                        <summary className="cursor-pointer font-medium text-teal-700">
                            Review deployment commands
                        </summary>
                        <p className="my-3 text-xs">
                            Runs as {p.owner}. Commands are stored locally. Keep secrets in the server environment.
                        </p>
                        <ScriptVersions
                            key={p.id}
                            project={p.id}
                            steps={form.data}
                            restore={(steps) => {
                                form.setData({ ...form.data, ...steps });
                                approveMigration(false);
                                setSha('');
                            }}
                        />
                        <label>
                            Load previous commands
                            <select
                                value=""
                                disabled={scriptLoad === 'Loading…' || busy}
                                onChange={(e) => void restoreScript(e.target.value)}
                            >
                                <option value="">Choose a successful deployment</option>
                                {deployments
                                    .filter((d) => d.status === 'success')
                                    .map((d) => (
                                        <option key={d.id} value={d.id}>
                                            #{d.operationId} · {d.revision.slice(0, 10)} · {time(d.createdAt)}
                                        </option>
                                    ))}
                            </select>
                        </label>
                        <p role="status">{scriptLoad}</p>
                        {php && !cfg.provision && !blocked && !cfg.workflow?.startsWith('php-') && (
                            <div className="mb-3 space-y-2 text-xs">
                                <p>
                                    Harbor creates the release, switches the current link and restarts exclusively
                                    linked workers. This preset uses {cli} and retries a failed npm ci with npm install.
                                    Review dependency changes before deploying.
                                </p>
                                <button
                                    type="button"
                                    onClick={() => {
                                        if (
                                            !trusted &&
                                            !confirm('Replace the build commands and clear the migration field?')
                                        )
                                            return;
                                        form.setData({
                                            ...form.data,
                                            build: phpBuild.replace('npm ci;', 'npm ci || npm install;'),
                                            migrate: '',
                                        });
                                    }}
                                >
                                    Load PHP workflow with npm fallback
                                </button>
                            </div>
                        )}
                        {(['build', 'migrate', 'post'] as const).map((key) => (
                            <label key={key} className="mt-3 capitalize">
                                {key}
                                <textarea
                                    rows={key === 'build' ? 5 : 2}
                                    value={form.data[key]}
                                    onChange={(e) => {
                                        approveMigration(false);
                                        form.setData(key, e.target.value);
                                    }}
                                />
                            </label>
                        ))}
                    </details>
                    <p className="text-xs text-slate-600">
                        Pause external deployment triggers before deploying. Database migrations must support both
                        releases and will never roll back automatically.
                    </p>
                    <section className="space-y-2 rounded-lg bg-slate-50 p-4 text-sm">
                        <h3 className="font-semibold">Deployment preview</h3>
                        <p className="break-all">
                            {p.repo} · {p.branch} · {p.owner}
                        </p>
                        <label>
                            Release revision
                            <select
                                value={selectedRevision}
                                onChange={(e) => {
                                    selectRevision(e.target.value);
                                    approveMigration(false);
                                    setSha('');
                                }}
                            >
                                <option value="">Latest branch commit</option>
                                {deployments
                                    .filter(
                                        (d) =>
                                            d.status === 'success' &&
                                            /^(?:[a-f0-9]{40}|[a-f0-9]{64})$/.test(d.revision),
                                    )
                                    .map((d) => (
                                        <option key={d.id} value={d.revision}>
                                            #{d.operationId} · {d.revision.slice(0, 12)} · {time(d.createdAt)}
                                        </option>
                                    ))}
                            </select>
                        </label>
                        {selectedRevision && (
                            <p className="break-all">
                                Selected commit · {selectedRevision}. Harbor checks ancestry before building.
                            </p>
                        )}
                        <button type="button" disabled={loading || busy} onClick={() => void preview()}>
                            {loading ? 'Resolving…' : 'Resolve intended commit'}
                        </button>
                        <p className="break-all font-mono">
                            {sha && reviewed !== reviewKey
                                ? 'Settings changed. Resolve again.'
                                : sha
                                  ? 'Branch tip · ' + sha
                                  : problem || 'Resolve the branch before deploying.'}
                        </p>
                        <p>
                            Health check · {form.data.scheme}://{p.domain}
                            {form.data.health}
                        </p>
                        <p className="break-all">
                            Recovery target after activation · {cfg.current || 'No previous release'}
                        </p>
                        {previous && <p className="break-all">Roll back now would restore · {previous}</p>}
                        <p>
                            {go || (p.kind === 'Next.js' && !form.data.static)
                                ? form.data.instances + ' web instances and nginx reload'
                                : 'Atomic current link switch'}
                        </p>
                        <p>
                            Worker restarts ·{' '}
                            {Object.entries(p.links)
                                .filter(([k, v]) => v === 'exclusive' && /^(systemd|supervisor):/.test(k))
                                .map(([k]) => k)
                                .join(', ') || 'None'}
                        </p>
                        {(['build', 'migrate', 'post'] as const).map((k) => (
                            <div key={k}>
                                <strong className="capitalize">{k}</strong>
                                <pre className="whitespace-pre-wrap break-all">{form.data[k] || 'Skip'}</pre>
                            </div>
                        ))}
                    </section>
                    {!trusted && form.data.migrate.trim() && (
                        <label className="flex items-start gap-2">
                            <input
                                type="checkbox"
                                checked={migrationReviewed}
                                onChange={(e) => approveMigration(e.target.checked)}
                            />
                            I reviewed the migration step for compatibility with the current and candidate releases.
                            Rolling back code does not reverse database changes.
                        </label>
                    )}
                    {blocked && (
                        <p role="alert" className="font-semibold text-red-700">
                            {cfg.workflow === 'blocked-reset'
                                ? 'The previous deployment script resets the database. Do not push. Verify the database, backups and a safe replacement script.'
                                : 'This site updates in place. Prepare a release layout before deploying.'}
                        </p>
                    )}
                    {assetsLast && form.data.migrate.includes(assets) && (
                        <p className="text-amber-800">
                            This recipe builds assets after migrations. A failed asset build can leave schema changes
                            behind.
                        </p>
                    )}
                    {activeTrigger && (
                        <p role="alert" className="text-amber-800">
                            Review external deployments, pause active triggers and update the local mapping first.
                        </p>
                    )}
                    {form.hasErrors && (
                        <p role="alert" className="text-red-700">
                            {Object.values(form.errors).join(' ')}
                        </p>
                    )}
                    <div className="flex flex-wrap gap-3">
                        <button
                            className="primary"
                            disabled={
                                blocked ||
                                !sha ||
                                reviewed !== reviewKey ||
                                scriptLoad === 'Loading…' ||
                                (!!form.data.migrate.trim() && !trusted && !migrationReviewed) ||
                                loading ||
                                activeTrigger ||
                                busy ||
                                form.processing ||
                                p.kind === 'Unknown'
                            }
                        >
                            Deploy
                        </button>
                        {previous && (
                            <button
                                type="button"
                                disabled={blocked || activeTrigger || busy || form.processing}
                                onClick={() => submit(true)}
                            >
                                Roll back
                            </button>
                        )}
                    </div>
                </form>
            </details>
            <div className="space-y-2 border-t border-slate-100 p-5">
                <button type="button" disabled={busy || inventory === 'Checking…'} onClick={() => void releases()}>
                    Inspect retained releases
                </button>
                {inventory && (
                    <>
                        <pre className="max-h-52 overflow-auto text-xs">{inventory}</pre>
                        <p className="text-xs text-slate-500">
                            Directory presence alone does not verify a rollback target. Retained releases use disk
                            space.
                        </p>
                    </>
                )}
            </div>
            {deployments.map((d) => (
                <Link
                    className="flex flex-wrap items-center gap-3 border-t border-slate-100 px-5 py-3"
                    key={d.id}
                    href={'/operations/' + d.operationId}
                >
                    <Badge state={d.status} />
                    <span className="font-mono">{d.revision.slice(0, 10)}</span>
                    {time(d.createdAt)}
                    <span className="ml-auto text-teal-700">View operation #{d.operationId}</span>
                </Link>
            ))}
        </Panel>
    );
}
