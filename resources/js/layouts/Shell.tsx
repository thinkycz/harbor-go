import LiveActivity from '../components/LiveActivity';
import SudoSession, { SudoProvider } from '../components/SudoSession';
import { Link, router, usePage } from '@inertiajs/react';
import {
    Activity,
    HardDrive,
    Server,
    Settings,
    ChevronRight,
    LayoutGrid,
    Gauge,
    Database,
    Network,
    Clock3,
    ShieldCheck,
    SlidersHorizontal,
    Rocket,
    FileText,
    SquareTerminal,
    ListChecks,
    Globe,
    Cpu,
    FolderKanban,
    KeyRound,
    Wrench,
    type LucideIcon,
} from 'lucide-react';
import type { ReactNode } from 'react';
import Navigator from '../components/Navigator';
import PageHead from '../components/PageHead';
import type { Machine, Project } from '../components/Resources';

export function useSection(fallback: string) {
    const { url } = usePage();
    return new URL(url, 'http://localhost').searchParams.get('tab') || fallback;
}
export default function Shell({
    title,
    action,
    children,
    subtitle,
    hasAccessAction,
}: {
    title: string;
    action?: ReactNode;
    children: ReactNode;
    subtitle?: ReactNode;
    hasAccessAction?: boolean;
}) {
    const { url, props } = usePage<{ server?: Machine; project?: Project }>();
    const server = props.server,
        project = props.project;
    const root = '/servers/' + server?.id;
    const base = project ? '/projects/' + project.id : root;
    const path = url.split('?')[0];
    const section = useSection('overview');
    const nav: [string, LucideIcon, string][] = project
        ? [
              ['Overview', LayoutGrid, 'overview'],
              ['Deployments', Rocket, 'deployments'],
              ['Workers & services', Cpu, 'services'],
              ['Scheduler', Clock3, 'scheduler'],
              ['Databases', Database, 'databases'],
              ['Domains & SSL', Globe, 'domains'],
              ['Configuration', SquareTerminal, 'environment'],
              ['Logs', FileText, 'logs'],
              ['Readiness', ListChecks, 'readiness'],
              ['Settings', SlidersHorizontal, 'settings'],
          ]
        : [
              ['Overview', Gauge, 'overview'],
              ['Websites', FolderKanban, 'projects'],
              ['Workers & services', Cpu, 'services'],
              ['Databases', Database, 'databases'],
              ['Scheduler', Clock3, 'scheduler'],
              ['Domains', Network, 'websites'],
              ['Certificates', ShieldCheck, 'certificates'],
              ['Monitoring', Activity, 'monitoring'],
              ['Operational health', ListChecks, 'handover'],
              ['Backups', HardDrive, 'backups'],

              ['Security', KeyRound, 'security'],
              ['Software', Cpu, 'software'],
              ['Maintenance', Wrench, 'maintenance'],
              ['Settings', SlidersHorizontal, 'settings'],
          ];
    if (project?.kind === 'Static site') {
        for (let i = nav.length - 1; i >= 0; i--)
            if (['services', 'scheduler', 'databases', 'environment'].includes(nav[i][2])) nav.splice(i, 1);
    }
    const sidebar = project ? nav.filter(([, , id]) => !['readiness', 'environment'].includes(id)) : nav;
    const active =
        path === base
            ? section
            : path === root + '/projects'
              ? 'projects'
              : path === root + '/backups'
                ? 'backups'
                : '';
    function destination(id: string) {
        return id === 'projects' || id === 'backups' ? root + '/' + id : id === 'overview' ? base : base + '?tab=' + id;
    }
    const global =
        path === '/' || path === '/dashboard'
            ? 'Dashboard'
            : path.startsWith('/operations')
              ? 'Activity'
              : path === '/settings'
                ? 'Settings'
                : 'Servers';
    return (
        <div className="min-h-screen">
            <PageHead title={[title, project?.name, server?.name].filter(Boolean).join(' · ')} />
            <header className="mast">
                <div className="frame flex h-16 items-center gap-5 md:gap-10">
                    <Link
                        href="/"
                        className="flex items-center gap-2 text-xl font-bold tracking-tight"
                        aria-label="Harbor home"
                    >
                        <svg viewBox="0 0 36 36" className="size-9" aria-hidden="true">
                            <path fill="#59d3ff" d="M17 3 3 24h14Z" />
                            <path fill="white" d="M20 7v17h12Z" />
                            <path fill="#59d3ff" d="M2 26c7 3 11-2 17 0s9 2 15-1l-4 6c-6 3-10-2-16 0s-9 0-12-5Z" />
                        </svg>
                        Harbor
                    </Link>
                    <nav aria-label="Workspace" className="global-nav">
                        {(
                            [
                                ['Dashboard', LayoutGrid, '/'],
                                ['Servers', Server, '/servers'],
                                ['Activity', Activity, '/operations'],
                                ['Settings', Settings, '/settings'],
                            ] as const
                        ).map(([name, Icon, to]) => (
                            <Link
                                aria-label={name}
                                title={name}
                                key={to}
                                href={to}
                                aria-current={global === name ? 'page' : undefined}
                            >
                                <Icon />
                                <span className="hidden sm:inline">{name}</span>
                            </Link>
                        ))}
                    </nav>
                    <Navigator
                        key={url}
                        server={server?.id}
                        sections={nav.map(([label, , id]) => ({ label, path: destination(id) }))}
                    />
                </div>
            </header>
            <SudoProvider key={server?.id} server={server?.id}>
                <div className="frame">
                    {server && (
                        <div className="crumbs">
                            <Link href="/servers">Servers</Link>
                            <ChevronRight />
                            <Link href={root}>{server.name}</Link>
                            {project && (
                                <>
                                    <ChevronRight />
                                    <Link href={root + '/projects'}>Websites</Link>
                                    <ChevronRight />
                                    <Link href={base}>{project.name}</Link>
                                </>
                            )}
                            <ChevronRight />
                            <span>{title}</span>
                            <SudoSession key={server.id} server={server.id} hasAccessAction={hasAccessAction} />
                        </div>
                    )}
                    <div className={project ? 'pb-10' : server ? 'workspace' : 'py-7 sm:py-10'}>
                        {server && (
                            <aside className={project ? 'hidden' : ''}>
                                <Link className="context" href={project ? root + '/projects' : '/servers'}>
                                    <span className="context-icon">{project ? <FolderKanban /> : <Server />}</span>
                                    <div className="min-w-0">
                                        <span className="block truncate font-semibold">
                                            {project?.name || server.name}
                                        </span>
                                        <span className="block truncate text-xs text-slate-500">
                                            {project?.kind || server.environment + ' · ' + server.host}
                                        </span>
                                    </div>
                                </Link>
                                <label className="lg:hidden">
                                    <span className="sr-only">{project ? 'Project section' : 'Server section'}</span>
                                    <select
                                        value={active}
                                        onChange={(event) => router.visit(destination(event.target.value))}
                                    >
                                        {!active && (
                                            <option value="" disabled>
                                                Go to server section
                                            </option>
                                        )}
                                        {nav.map(([name, , id]) => (
                                            <option key={id} value={id}>
                                                {project ? 'Project' : 'Server'} · {name}
                                            </option>
                                        ))}
                                    </select>
                                </label>
                                <nav aria-label={project ? 'Project' : 'Server'} className="side-nav hidden lg:flex">
                                    {nav.map(([name, Icon, id]) => (
                                        <Link
                                            key={id}
                                            href={destination(id)}
                                            aria-current={id === active ? 'page' : undefined}
                                        >
                                            <Icon />
                                            {name}
                                        </Link>
                                    ))}
                                </nav>
                            </aside>
                        )}
                        <main className="min-w-0 space-y-5 text-sm">
                            <div className="flex flex-wrap items-center justify-between gap-3">
                                <div className="min-w-0">
                                    <h1 className="text-[26px] font-semibold tracking-tight text-slate-950">{title}</h1>
                                    {subtitle && <p className="mt-1 text-slate-500">{subtitle}</p>}
                                </div>
                                {action}
                            </div>
                            {project && (
                                <nav
                                    aria-label="Website tabs"
                                    className="flex gap-1 overflow-x-auto border-b border-slate-200 pb-2"
                                >
                                    {sidebar.map(([label, , id]) => (
                                        <Link
                                            className="shrink-0 whitespace-nowrap text-sm"
                                            key={id}
                                            href={destination(id)}
                                            aria-current={active === id ? 'page' : undefined}
                                        >
                                            {label}
                                        </Link>
                                    ))}
                                </nav>
                            )}
                            {children}
                        </main>
                    </div>
                </div>
                <LiveActivity server={server} />
            </SudoProvider>
        </div>
    );
}
