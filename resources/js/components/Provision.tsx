import { InstallSoftware } from './Software';
import { unlock } from './SudoSession';
import GoRelease from './GoRelease';
import { useDefaults } from '../useDefaults';
import { Link, router } from '@inertiajs/react';
import { useState } from 'react';
import { Panel, type Machine } from './Resources';
import { postLocal } from './Manage';

function defaults(serverId: number) {
    return {
        serverId,
        name: '',
        owner: '',
        kind: 'Laravel PHP',
        root: '',
        domain: '',
        repo: '',
        branch: 'main',
        revision: '',
        php: '8.4',
        profile: '',
        publicPreview: false,
        health: '',
        workerScript: false,
        schedulerScript: false,
        invoiceBackup: false,
        output: '',
        sqlite: false,
        workers: 0,
        scheduler: false,
        static: false,
        database: false,
        instances: 1,
        tls: true,
        environment: '',
        mailpit: false,
        meilisearch: false,
        node: '',
        goVersion: '',
        packageManager: '',
        modernYarn: false,
    };
}
export interface Plan {
    operationId: number;
    id: number;
    spec: ReturnType<typeof defaults>;
    publicKey: string;
    status: string;
}
interface Requirement {
    name: string;
    state: string;
    reason?: string;
    version?: string;
    install?: string;
}
interface Result {
    completed?: string[];
    ok: boolean;
    message: string;
    publicKey?: string;
    id: number;
    operationId: number;
}
export default function Provision({ servers, plans }: { servers: Machine[]; plans: Plan[] }) {
    const prefs = useDefaults();
    const [directory, choose] = useState('');
    const [missingKeys, setMissingKeys] = useState<string[]>([]);
    const [hint, explain] = useState('');
    const [extensions, setExtensions] = useState<string[]>([]);
    const [requirements, compare] = useState<Requirement[]>([]);
    async function detect(refresh = false) {
        setPending(true);
        if (refresh) compare([]);
        explain('Checking the repository and runtime…');
        try {
            const d = await postLocal<{
                spec: typeof spec;
                requirements: string[];
                health: string;
                revision: string;
                missingKeys?: string[];
                compatibility?: Requirement[];
            }>('/servers/' + spec.serverId + '/detect', {
                path: directory,
                automatic: !refresh,
                environment: refresh ? spec.environment : '',
                php: refresh && spec.kind === 'Laravel PHP' ? spec.php : '',
                profile: refresh ? spec.profile : '',
            });
            compare(d.compatibility ?? []);
            setMissingKeys(d.missingKeys ?? []);
            setExtensions(
                (d.requirements ?? [])
                    .filter((v) => /^ext-(gd|redis|pgsql|soap|gmp|ldap|imagick)$/.test(v))
                    .map((v) => v.slice(4)),
            );
            const environment = d.spec.kind === 'Laravel PHP' ? d.spec.environment || selected.environment : '';
            if (refresh) {
                if (spec.revision !== d.revision || spec.repo !== d.spec.repo || spec.branch !== d.spec.branch) {
                    compare([]);
                    explain('The checkout changed. Detect project settings again before continuing.');
                    return;
                }
                set({
                    ...spec,
                    node: d.spec.node || '',
                    goVersion: d.spec.goVersion || '',
                    php: d.spec.php || spec.php,
                    profile: d.spec.profile || '',
                    health: d.spec.health || '',
                    workerScript: !!d.spec.workerScript,
                    schedulerScript: !!d.spec.schedulerScript,
                    invoiceBackup: !!d.spec.invoiceBackup,
                });
            } else
                set({
                    ...defaults(spec.serverId),
                    ...d.spec,
                    environment,
                    mailpit: d.spec.environment ? !!d.spec.mailpit : ['development', 'staging'].includes(environment),
                    php: d.spec.php || prefs.php,
                });
            explain(
                [
                    d.revision.slice(0, 8),
                    d.health,
                    ...(d.requirements ?? []),
                    d.missingKeys?.length ? 'Review empty settings ' + d.missingKeys.join(', ') : '',
                ].join(' · '),
            );
        } catch {
            explain(
                'Choose a Git checkout in your Developer folder with a supported origin and valid harbor.yaml settings.',
            );
        } finally {
            setPending(false);
        }
    }
    const [step, setStep] = useState(plans.length ? 0 : 1);
    const [spec, set] = useState({
        ...defaults(servers[0]?.id),
        php: prefs.php,
        environment: servers[0]?.environment || 'production',
        mailpit: ['development', 'staging'].includes(servers[0]?.environment),
        database: true,
    });
    const [pending, setPending] = useState(false);
    const [result, setResult] = useState<Result>();
    const [plan, setPlan] = useState<Plan>();
    const stages = ['Repository', 'Application', 'Environment', 'Infrastructure', 'Configuration', 'Deploy'];
    const selected = servers.find((s) => s.id === spec.serverId) ?? servers[0];
    const postgres = spec.kind === 'Laravel Go + PostgreSQL';
    const php = spec.kind === 'Laravel PHP';
    const laravel = php || spec.kind === 'Laravel Go';
    async function submit(phase: string) {
        setPending(true);
        try {
            if ('webkit' in window) await unlock(spec.serverId);
            const res = await postLocal<Result>('/servers/' + spec.serverId + '/provisions', {
                spec,
                path: directory,
                id: plan?.id ?? 0,
                phase,
                confirm: phase !== 'check',
            });
            setResult(res);
            if (phase === 'prepare' && res.id) {
                setPlan({
                    id: res.id,
                    operationId: res.operationId,
                    spec,
                    publicKey: res.publicKey ?? '',
                    status: res.ok ? 'finish' : 'prepare',
                });
                setStep(6);
            }
            if (res.ok && phase === 'finish') router.visit('/operations/' + res.operationId);
        } catch {
            setResult({
                ok: false,
                message: 'Verify the plan in Projects before retrying.',
                id: 0,
                operationId: 0,
            });
        } finally {
            setPending(false);
        }
    }
    function field(
        key: 'name' | 'domain' | 'repo' | 'branch' | 'root' | 'php' | 'owner',
        label: string,
        placeholder = '',
    ) {
        return (
            <label>
                {label}
                <input
                    required
                    placeholder={placeholder}
                    value={spec[key]}
                    onChange={(e) => {
                        const value = e.target.value;
                        set({
                            ...spec,
                            [key]: value,
                            ...(key === 'owner' ? { root: '/var/www/' + value + '/' + prefs.folder } : {}),
                        });
                    }}
                />
            </label>
        );
    }
    function toggle(
        key: 'publicPreview' | 'mailpit' | 'meilisearch' | 'sqlite' | 'tls' | 'database' | 'scheduler' | 'static',
        label: string,
    ) {
        return (
            <label className="flex items-center">
                <input
                    className="w-4"
                    type="checkbox"
                    checked={spec[key]}
                    onChange={(e) => set({ ...spec, [key]: e.target.checked })}
                />
                {label}
            </label>
        );
    }
    function number(key: 'instances' | 'workers', label: string, min: number, max: number) {
        return (
            <label>
                {label}
                <input
                    type="number"
                    min={min}
                    max={max}
                    required
                    value={spec[key]}
                    onChange={(e) => set({ ...spec, [key]: Number(e.target.value) })}
                />
            </label>
        );
    }
    if (!step)
        return (
            <div className="flex flex-wrap gap-2">
                <button
                    className="primary"
                    disabled={!servers.length}
                    onClick={() => {
                        set({
                            ...defaults(servers[0].id),
                            php: prefs.php,
                            environment: servers[0].environment,
                            database: true,
                            mailpit: ['development', 'staging'].includes(servers[0].environment),
                        });
                        setPlan(undefined);
                        setResult(undefined);
                        setStep(1);
                    }}
                >
                    Add project
                </button>
                {plans.map((item) => (
                    <button
                        key={item.id}
                        onClick={() => {
                            set(item.spec);
                            setPlan(item);
                            setResult(undefined);
                            setStep(6);
                        }}
                    >
                        Resume {item.spec.name}
                    </button>
                ))}
            </div>
        );
    return (
        <Panel title={plan ? 'Deploy key' : step + ' / 6 · ' + stages[step - 1]}>
            <ol className="grid grid-cols-3 gap-1 border-b p-4 text-xs sm:grid-cols-6" aria-label="Website setup">
                {stages.map((label, i) => (
                    <li
                        key={label}
                        aria-current={step === i + 1 ? 'step' : undefined}
                        className={
                            'border-t-2 pt-2 ' +
                            (step >= i + 1 ? 'border-blue-500 font-medium' : 'border-slate-200 text-slate-500')
                        }
                    >
                        {label}
                    </li>
                ))}
            </ol>
            <form
                className="space-y-4 p-5"
                onSubmit={(e) => {
                    e.preventDefault();
                    if (postgres && step === 6) return;
                    if (step === 3 && directory && spec.revision) void detect(true);
                    if (
                        step === 4 &&
                        directory &&
                        spec.revision &&
                        (!requirements.length ||
                            requirements.some(
                                (r) =>
                                    r.state === 'blocked' ||
                                    r.state === 'missing' ||
                                    r.name === 'Inventory' ||
                                    (!!spec.profile && r.state === 'unverified'),
                            ))
                    ) {
                        explain('Resolve outstanding requirements and check again before continuing.');
                        return;
                    }
                    if (step < 6) {
                        setStep(step + 1);
                        return;
                    }
                    void submit(plan ? plan.status : result?.ok ? 'prepare' : 'check');
                }}
            >
                <fieldset disabled={pending} className="grid gap-4 sm:grid-cols-2">
                    {step === 1 && (
                        <>
                            <div className="col-span-full space-y-2">
                                <label>
                                    Repository on this Mac (optional)
                                    <input
                                        placeholder="/Users/…/Developer/website"
                                        value={directory}
                                        onChange={(e) => {
                                            choose(e.target.value);
                                            set({ ...spec, revision: '' });
                                            compare([]);
                                            setMissingKeys([]);
                                            explain('');
                                        }}
                                    />
                                </label>
                                <p className="text-sm text-slate-500">
                                    Choose a Git project under Developer to prefill the runtime and build settings.
                                    Check the branch and publish your commit before deploying.
                                </p>
                                <details>
                                    <summary>Set up with Codex</summary>
                                    <p>
                                        Ask Codex to detect this repository in Harbor, plan the website on{' '}
                                        {servers.find((s) => s.id === spec.serverId)?.name}, and show you the domain,
                                        branch and required services before approval. Review changes in Harbor.
                                    </p>
                                </details>
                                <button type="button" disabled={!directory || pending} onClick={() => void detect()}>
                                    Detect project settings
                                </button>
                                <p role="status">{hint}</p>
                            </div>
                            <label>
                                Server
                                <select
                                    value={spec.serverId}
                                    onChange={(e) => {
                                        compare([]);
                                        explain('');
                                        set({ ...spec, revision: '', serverId: Number(e.target.value) });
                                    }}
                                >
                                    {servers.map((s) => (
                                        <option key={s.id} value={s.id}>
                                            {s.name}
                                        </option>
                                    ))}
                                </select>
                            </label>
                            {field('repo', 'Git SSH URL', 'git@github.com:org/repo.git')}
                            {field('branch', 'Branch')}
                        </>
                    )}
                    {step === 2 && (
                        <>
                            {field('name', 'Project name')}
                            <label>
                                Type
                                <select
                                    value={spec.kind}
                                    onChange={(e) =>
                                        set({
                                            ...spec,
                                            kind: e.target.value,
                                            profile: '',
                                            publicPreview: false,
                                            workerScript: false,
                                            schedulerScript: false,
                                            invoiceBackup: false,
                                            environment: e.target.value === 'Laravel PHP' ? 'production' : '',
                                            mailpit: false,
                                            meilisearch: false,
                                            output: '',
                                            sqlite: false,
                                            workers: 0,
                                            scheduler: false,
                                            static: false,
                                            database: false,
                                            instances: 1,
                                        })
                                    }
                                >
                                    {[
                                        'Laravel PHP',
                                        'Laravel Go',
                                        'Laravel Go + PostgreSQL',
                                        'Next.js',
                                        'Static site',
                                    ].map((t) => (
                                        <option key={t}>{t}</option>
                                    ))}
                                </select>
                            </label>
                            {field('owner', 'Dedicated Linux user', 'example_web')}
                            {!postgres && field('root', 'Release root')}
                        </>
                    )}
                    {step === 3 && !postgres && (
                        <>
                            {spec.kind === 'Static site' && (
                                <label>
                                    Public folder inside release
                                    <input
                                        value={spec.output}
                                        placeholder="Leave blank for root, or enter dist"
                                        onChange={(e) => set({ ...spec, output: e.target.value })}
                                    />
                                </label>
                            )}
                            {spec.kind === 'Laravel Go' &&
                                toggle(
                                    'sqlite',
                                    'Use shared SQLite and run migrations (requires the Go SQLite driver)',
                                )}
                            {php && (
                                <>
                                    {field('php', 'PHP version')}
                                    <label>
                                        Environment
                                        <select
                                            value={spec.environment || 'production'}
                                            onChange={(e) =>
                                                set({
                                                    ...spec,
                                                    environment: e.target.value,
                                                    profile: '',
                                                    publicPreview: false,
                                                    workerScript: false,
                                                    schedulerScript: false,
                                                    invoiceBackup: false,
                                                    mailpit: e.target.value !== 'production',
                                                    meilisearch: false,
                                                    database: true,
                                                })
                                            }
                                        >
                                            {['development', 'staging', 'production'].map((n) => (
                                                <option key={n}>{n}</option>
                                            ))}
                                        </select>
                                    </label>
                                    {spec.environment === 'production' && spec.revision && directory && (
                                        <label className="col-span-full">
                                            <span className="flex items-center gap-2">
                                                <input
                                                    type="checkbox"
                                                    className="w-4"
                                                    checked={!!spec.profile}
                                                    onChange={(e) => {
                                                        compare([]);
                                                        set({
                                                            ...spec,
                                                            profile: e.target.checked ? 'laravel-production-v1' : '',
                                                            publicPreview: e.target.checked,
                                                            mailpit: e.target.checked,
                                                            database: true,
                                                            tls: true,
                                                            scheduler: e.target.checked,
                                                            workers: e.target.checked ? 1 : 0,
                                                            workerScript: false,
                                                            schedulerScript: false,
                                                            invoiceBackup: false,
                                                        });
                                                    }}
                                                />
                                                Use managed Laravel production services
                                            </span>
                                            <small>
                                                Harbor sets up MySQL, dedicated Redis, a queue worker and a scheduler.
                                                You can change these settings later.
                                            </small>
                                        </label>
                                    )}
                                    {spec.profile &&
                                        toggle(
                                            'publicPreview',
                                            'Allow anyone to open the website without a Harbor password after checks pass',
                                        )}
                                    {spec.profile &&
                                        toggle('mailpit', 'Capture preview mail in Mailpit and generate credentials')}
                                    {['development', 'staging'].includes(spec.environment) && (
                                        <>
                                            {toggle('mailpit', 'Capture outgoing mail with Mailpit')}
                                            {toggle('meilisearch', 'Dedicated Meilisearch instance')}
                                            <p>
                                                Requires a dedicated database. Search indexes are separate from backups.
                                            </p>
                                        </>
                                    )}
                                    {!spec.profile &&
                                        (!spec.environment || spec.environment === 'production') &&
                                        toggle('database', 'Create MySQL database')}
                                </>
                            )}
                            {laravel && (
                                <>
                                    {number(
                                        'workers',
                                        spec.profile ? 'Redis workers' : 'Queue workers (0 disables)',
                                        spec.profile ? 1 : 0,
                                        16,
                                    )}
                                    {spec.profile ? (
                                        <p>Schedule every minute · 300 second worker timeout</p>
                                    ) : (
                                        toggle('scheduler', 'Enable scheduler')
                                    )}
                                </>
                            )}
                            {spec.kind === 'Next.js' && toggle('static', 'Static export')}
                            {(spec.kind === 'Laravel Go' || (spec.kind === 'Next.js' && !spec.static)) &&
                                number('instances', 'Instances · automatic ports', 1, 8)}
                        </>
                    )}
                    {step === 3 && postgres && (
                        <p className="col-span-full">
                            PostgreSQL uses a dedicated database, one worker, scheduling and HTTPS. Verify the local
                            checkout and DNS before deployment.
                        </p>
                    )}
                    {step === 4 && directory && spec.revision && (
                        <section className="col-span-full space-y-3">
                            <div className="flex flex-wrap items-center justify-between gap-2">
                                <strong>Website requirements · {selected.name}</strong>
                                <button type="button" className="quick" onClick={() => void detect(true)}>
                                    Check again
                                </button>
                            </div>
                            <p role="status" className="text-sm">
                                {hint}
                            </p>
                            {requirements.map((item) => (
                                <div
                                    key={item.name}
                                    className="flex flex-wrap items-center justify-between gap-3 border-t py-2"
                                >
                                    <div>
                                        <strong>{item.name}</strong> {item.version}
                                        {item.reason && <small className="block">{item.reason}</small>}
                                    </div>
                                    {item.install ? (
                                        <InstallSoftware
                                            server={selected}
                                            software={item.install}
                                            label={'Review ' + item.install.replace('start-', 'starting ')}
                                        />
                                    ) : (
                                        <span>{item.state}</span>
                                    )}
                                </div>
                            ))}
                        </section>
                    )}
                    {step === 4 && (
                        <>
                            <div className="col-span-full space-y-2">
                                <p>Review missing software before preparing the website.</p>
                                {selected &&
                                    !requirements.some((r) => r.state !== 'unverified') &&
                                    [
                                        php && 'php' + spec.php,
                                        ...(php ? extensions.map((ext) => 'php' + spec.php + '-' + ext) : []),
                                        spec.database && 'mysql',
                                        (postgres || spec.kind === 'Laravel Go') && 'go-1.27.5',
                                        postgres && 'postgresql',
                                        spec.node
                                            ? 'node-' + spec.node
                                            : (spec.packageManager || spec.kind === 'Next.js') && 'node',
                                        spec.modernYarn
                                            ? 'yarn-modern'
                                            : spec.packageManager !== 'npm' && spec.packageManager,
                                    ]
                                        .filter(Boolean)
                                        .map((n) => (
                                            <InstallSoftware
                                                key={String(n)}
                                                server={selected}
                                                software={String(n)}
                                                label={'Review ' + n}
                                            />
                                        ))}
                            </div>
                        </>
                    )}
                    {step === 5 && (
                        <>
                            {field('domain', 'Domain', 'example.com')}
                            {!postgres && !spec.profile && toggle('tls', 'Request a TLS certificate')}
                            <div className="col-span-full space-y-2">
                                <strong>Configuration</strong>
                                <p>
                                    {spec.tls
                                        ? 'Verify that DNS points to this server and ports 80 and 443 are reachable.'
                                        : 'This website will use plain HTTP.'}
                                </p>
                                {php && (
                                    <p>
                                        Harbor generates the application key and managed credentials. Debug mode stays
                                        off.
                                    </p>
                                )}
                                {spec.profile && (
                                    <p>
                                        {spec.publicPreview
                                            ? 'The website will open to everyone after the first release passes its checks. '
                                            : 'The website will require a Harbor password. '}
                                        {spec.mailpit
                                            ? 'Mail stays in the private inbox. Harbor saves generated credentials on this Mac. Configure external delivery before public launch.'
                                            : 'Enter SMTP settings privately on this Mac.'}{' '}
                                        {spec.invoiceBackup &&
                                            (spec.mailpit
                                                ? 'Off-site recovery still needs a verified mirror.'
                                                : 'Prepare your backup encryption key and mounted mirror.')}{' '}
                                        {spec.workerScript && 'Worker uses provision/supervisor/default.sh.'}{' '}
                                        {spec.schedulerScript && 'Scheduler uses provision/crontab/scheduler.sh.'}
                                    </p>
                                )}
                                {missingKeys.length > 0 && (
                                    <p>
                                        Review empty settings in the application configuration ·{' '}
                                        {missingKeys.join(', ')}
                                    </p>
                                )}
                                {spec.meilisearch && <p>Search data is separate from database backups.</p>}
                            </div>
                        </>
                    )}
                    {step === 6 && postgres && <GoRelease project={spec} directory={directory} />}
                    {step === 6 && !plan && !postgres && (
                        <div className="space-y-2 break-all sm:col-span-2">
                            <p>
                                Create <strong>{spec.name}</strong> on{' '}
                                {servers.find((s) => s.id === spec.serverId)?.name}
                            </p>
                            <ol className="list-inside list-decimal space-y-2">
                                <li>
                                    Create {spec.owner}, {spec.root} and a dedicated deploy key.
                                </li>
                                <li>
                                    Pause for Git registration, then verify {spec.repo} · {spec.branch}{' '}
                                    {spec.revision?.slice(0, 12)}.
                                </li>
                                <li>
                                    Prepare {spec.kind} {php ? spec.php : ''} {spec.static ? 'static export' : ''}{' '}
                                    {spec.database ? 'and MySQL' : php || spec.sqlite ? 'with shared SQLite' : ''}
                                    {spec.output ? ' from ' + spec.output : ''}.
                                    {laravel &&
                                        ' Create shared storage and a ' +
                                            (spec.environment || 'production') +
                                            ' .env file.'}
                                    {spec.mailpit && ' Capture mail in Mailpit.'}
                                    {spec.meilisearch && ' Install Meilisearch.'}
                                    {spec.kind === 'Laravel Go' &&
                                        !spec.sqlite &&
                                        ' First deployment skips migrations. Configure an external database separately.'}
                                </li>
                                <li>
                                    Configure nginx for {spec.domain} {spec.tls ? 'with Certbot' : 'over HTTP'}.
                                </li>
                                <li>
                                    Deploy the first release and verify health.
                                    {spec.workers > 0 && ' Start ' + spec.workers + ' queue worker(s).'}
                                    {spec.scheduler && ' Enable the scheduler.'}
                                    {(spec.kind === 'Laravel Go' || (spec.kind === 'Next.js' && !spec.static)) &&
                                        ' Start ' + spec.instances + ' web instance(s) on automatic loopback ports.'}
                                </li>
                            </ol>
                        </div>
                    )}
                    {step === 6 && plan?.publicKey && (
                        <div className="space-y-3 sm:col-span-2">
                            <p>
                                Add this public key to {spec.repo} as a read-only deploy key. Verify the Git host in the
                                new user's SSH configuration. Continuing will run the first deployment.
                            </p>
                            {keyURL(spec.repo) && (
                                <a href={keyURL(spec.repo)} target="_blank" rel="noreferrer">
                                    Register read-only deploy key ↗
                                </a>
                            )}
                            <textarea readOnly value={plan.publicKey} rows={3} />
                        </div>
                    )}
                </fieldset>
                {result?.completed?.length ? (
                    <ul className="list-inside list-disc">
                        {result.completed.map((label) => (
                            <li key={label}>{label}</li>
                        ))}
                    </ul>
                ) : null}
                {plan?.operationId && (
                    <Link className="text-teal-700" href={'/operations/' + plan.operationId}>
                        View setup history
                    </Link>
                )}
                {result && (
                    <p role="status" className={result.ok ? 'text-teal-700' : 'text-red-700'}>
                        {result.message}
                    </p>
                )}
                <div className="flex flex-wrap gap-2">
                    <button
                        type="button"
                        disabled={pending}
                        onClick={() => {
                            router.visit('/servers/' + spec.serverId + '/projects');
                        }}
                    >
                        Close
                    </button>
                    {step > 1 && !plan && (
                        <button
                            type="button"
                            disabled={pending}
                            onClick={() => {
                                setStep(step - 1);
                                setResult(undefined);
                            }}
                        >
                            Back
                        </button>
                    )}
                    <button hidden={postgres && step === 6} type="submit" className="primary" disabled={pending}>
                        {pending
                            ? 'Working…'
                            : step < 6
                              ? 'Continue'
                              : !plan
                                ? result?.ok
                                    ? 'Create project'
                                    : 'Check prerequisites'
                                : plan?.publicKey
                                  ? 'Verify and deploy'
                                  : 'Resume setup'}
                    </button>
                </div>
            </form>
        </Panel>
    );
}

function keyURL(repo: string) {
    const m = /^git@([a-z0-9.-]+):([a-zA-Z0-9_./-]+)$/.exec(repo);
    if (!m) return '';
    const base = 'https://' + m[1] + '/' + m[2].replace(/\.git$/, '');
    return m[1] === 'github.com'
        ? base + '/settings/keys'
        : m[1].startsWith('gitlab.')
          ? base + '/-/settings/repository#js-deploy-keys-settings'
          : '';
}
