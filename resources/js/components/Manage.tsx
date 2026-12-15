import { useTrustedServer } from './SudoSession';
import { Link, router } from '@inertiajs/react';
import { useRef, useState } from 'react';
import { InventoryTable, type Observation, type Machine, type Project } from './Resources';

export async function postLocal<T>(path: string, data: unknown): Promise<T> {
    const token =
        document.cookie
            .split('; ')
            .find((x) => x.startsWith('XSRF-TOKEN='))
            ?.slice(11) ?? '';
    const response = await fetch(path, {
        method: 'POST',
        cache: 'no-store',
        headers: {
            'Content-Type': 'application/json',
            'X-Harbor-Background': '1',
            Accept: 'application/json',
            'X-XSRF-TOKEN': decodeURIComponent(token),
        },
        body: JSON.stringify(data),
    });
    if (!response.ok) throw new Error('Request failed');
    const res = await response.json();
    if (res?.backgroundTicket) {
        for (;;) {
            await new Promise((resolve) => setTimeout(resolve, 900));
            const current = await postLocal<{ pending: boolean; failed?: boolean; value: T }>('/activity/results', {
                ticket: res.backgroundTicket,
            });
            if (current.pending) continue;
            if (current.failed) throw Error('Check Activity before retrying.');
            return current.value;
        }
    }
    return res as T;
}

interface ResponseData {
    warning?: boolean;
    ok: boolean;
    message: string;
    revision?: string;
    text?: string;
    value?: string;
    operationId?: number;
}
interface Target {
    kind: string;
    name: string;
    action: string;
}
const actions: Record<string, string[]> = {
    nginx: ['view', 'test', 'reload', 'enable', 'disable'],
    certificates: ['renew', 'delete'],
    mysql: ['grant', 'revoke', 'delete'],
    postgresql: ['grant', 'revoke', 'delete'],
    cron: ['disable', 'enable', 'delete'],
    projectCron: ['disable', 'enable', 'delete'],
    rootCron: ['disable', 'enable', 'delete'],
    systemd: ['start', 'restart', 'stop'],
    supervisor: ['start', 'restart', 'stop', 'convert'],
};
export default function Manage({
    server,
    inventory,
    project,
    section,
}: {
    server: Machine;
    inventory: Observation[];
    project?: Project;
    section: string;
}) {
    const ref = useRef<HTMLDialogElement>(null);
    const [target, setTarget] = useState<Target>({ kind: '', name: '', action: '' });
    const [pending, setPending] = useState(false);
    const [result, setResult] = useState<ResponseData>();
    const [value, setValue] = useState('');
    const [revision, setRevision] = useState('');
    const [account, setAccount] = useState('');
    const trusted = useTrustedServer();
    const [confirmation, setConfirmation] = useState('');
    const [done, setDone] = useState(false);
    const { action, kind, name } = target;
    const database = ['mysql', 'postgresql'].includes(kind);
    const cron = ['cron', 'rootCron', 'projectCron'].includes(kind);
    const read = ['view', 'test'].includes(action);
    const typed = !trusted && ['delete', 'disable', 'stop', 'revoke', 'convert'].includes(action);
    const label = name || server.name;
    const process = ['systemd', 'supervisor'];
    function reset() {
        setValue('');
        setRevision('');
        setConfirmation('');
        setAccount('');
        setResult(undefined);
        setDone(false);
    }
    async function send(item: Target, initial: boolean) {
        const verb = initial
            ? item.action === 'convert'
                ? 'preview'
                : item.action === 'test'
                  ? 'test'
                  : 'view'
            : item.action;
        setPending(true);
        try {
            const response = await postLocal<ResponseData>('/servers/' + server.id + '/resource-changes', {
                ...item,
                projectId: project?.id ?? 0,
                action: verb,
                account: initial ? '' : account,
                value: initial ? '' : value,
                revision: initial ? '' : revision,
                confirm: initial ? '' : typed ? confirmation : item.name || server.name,
            });
            setResult(response);
            if (initial && response.ok) {
                setRevision(response.revision ?? '');
                setValue(response.text ?? '');
            }
            if (!initial && response.ok) {
                setDone(true);
                setValue('');
            }
        } catch {
            setResult({ ok: false, message: 'Connection interrupted. Verify the operation before retrying.' });
        } finally {
            setPending(false);
        }
    }
    function open(kind: string, name: string, action: string) {
        reset();
        const item = { kind, name, action };
        setTarget(item);
        ref.current?.showModal();
        if (['view', 'test', 'convert'].includes(action) || ['cron', 'rootCron', 'projectCron', 'nginx'].includes(kind))
            void send(item, true);
    }
    return (
        <>
            {!project && ['databases', 'certificates'].includes(section) && (
                <div className="flex flex-wrap gap-2">
                    {section === 'databases' &&
                        ['mysql', 'postgresql'].map((k) => (
                            <button key={k} onClick={() => open(k, '', 'create')}>
                                Create {k === 'mysql' ? 'MySQL' : 'PostgreSQL'} database
                            </button>
                        ))}
                    {section === 'certificates' && (
                        <button onClick={() => open('certificates', '', 'issue')}>Issue certificate</button>
                    )}
                </div>
            )}
            {inventory.map((obs) => {
                const verbs = process.includes(obs.kind) && !project ? undefined : actions[obs.kind];
                return (
                    <InventoryTable
                        key={obs.id}
                        obs={obs}
                        controls={
                            verbs && !obs.issue
                                ? (item) => {
                                      if (obs.kind === 'certificates' && !item.renewal?.startsWith('Certbot'))
                                          return 'Review renewal ownership';
                                      if (project && project.links[obs.kind + ':' + item.name] !== 'exclusive')
                                          return 'Review ownership';
                                      return (
                                          <select
                                              className="min-w-32 text-sm text-slate-700"
                                              aria-label={'Actions for ' + item.name}
                                              value=""
                                              onChange={(e) => open(obs.kind, item.name, e.target.value)}
                                          >
                                              <option value="" disabled>
                                                  Actions
                                              </option>
                                              {verbs.map((v) => (
                                                  <option key={v} value={v}>
                                                      {v === 'convert'
                                                          ? 'Migrate to systemd'
                                                          : v === 'save'
                                                            ? 'Edit'
                                                            : v}
                                                  </option>
                                              ))}
                                          </select>
                                      );
                                  }
                                : undefined
                        }
                    />
                );
            })}
            <dialog
                ref={ref}
                onCancel={(e) => {
                    if (pending) e.preventDefault();
                }}
                onClose={() => {
                    if (done) router.reload();
                    reset();
                }}
                className="m-auto max-h-[92dvh] w-[min(94vw,680px)] rounded-xl p-6 text-slate-900 backdrop:bg-black/40"
            >
                <div className="space-y-4">
                    <h2 className="text-lg font-semibold">
                        {action} · {kind}
                    </h2>
                    <p>
                        {server.name} {name && ' / ' + name}
                    </p>
                    {pending && <p role="status">Working…</p>}
                    {result && (
                        <p
                            role="status"
                            className={result.warning ? 'text-amber-800' : result.ok ? 'text-teal-700' : 'text-red-700'}
                        >
                            {result.message}{' '}
                            {result.operationId ? (
                                <Link href={'/operations/' + result.operationId}>Operation #{result.operationId}</Link>
                            ) : null}
                        </p>
                    )}
                    {result?.ok && database && result.value && (
                        <label>
                            Generated password · copy before closing
                            <input readOnly value={result.value} />
                        </label>
                    )}
                    {(read || kind === 'nginx' || action === 'convert' || (cron && action === 'delete')) &&
                        result?.text && (
                            <pre className="max-h-80 overflow-auto rounded console-surface p-4 text-xs">
                                {result.text}
                            </pre>
                        )}
                    {!done && !read && (
                        <>
                            {kind === 'postgresql' && action !== 'delete' && (
                                <p>
                                    {action === 'create'
                                        ? 'New databases grant access to the owner and remove default PUBLIC database privileges.'
                                        : 'This changes database privileges only. Check table permissions, ownership and inherited roles separately.'}
                                </p>
                            )}
                            {database && action === 'create' && (
                                <label>
                                    Database name
                                    <input
                                        value={name}
                                        onChange={(e) => setTarget({ ...target, name: e.target.value })}
                                    />
                                </label>
                            )}
                            {database && action !== 'delete' && (
                                <label>
                                    Database user
                                    <input value={account} onChange={(e) => setAccount(e.target.value)} />
                                </label>
                            )}
                            {action === 'issue' && (
                                <label>
                                    Domains separated by spaces
                                    <input value={value} onChange={(e) => setValue(e.target.value)} />
                                </label>
                            )}
                            {typed && (
                                <label>
                                    Type {label} to confirm
                                    <input value={confirmation} onChange={(e) => setConfirmation(e.target.value)} />
                                </label>
                            )}
                        </>
                    )}
                    <div className="flex justify-end gap-3">
                        <button disabled={pending} onClick={() => ref.current?.close()}>
                            Close
                        </button>
                        {!done && !read && (
                            <button
                                className="primary capitalize"
                                disabled={
                                    pending ||
                                    (typed && confirmation !== label) ||
                                    ((cron || kind === 'nginx' || action === 'convert') && !revision) ||
                                    (database && !name)
                                }
                                onClick={() => void send(target, false)}
                            >
                                Confirm {action}
                            </button>
                        )}
                    </div>
                </div>
            </dialog>
        </>
    );
}
