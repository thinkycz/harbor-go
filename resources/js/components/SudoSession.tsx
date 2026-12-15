import { createContext, useContext, useEffect, useState, type ReactNode } from 'react';
import { Lock, LockOpen } from 'lucide-react';

const Trust = createContext('');
export function useTrustedServer() {
    return useContext(Trust) === 'trusted';
}

const Session = createContext('unavailable');

function nativeBridge() {
    return (
        window as Window & {
            webkit?: {
                messageHandlers?: {
                    sudoSession?: { postMessage: (request: 'lock' | { server: string; action?: string }) => void };
                };
            };
        }
    ).webkit?.messageHandlers?.sudoSession;
}

export function SudoProvider({ server, children }: { server?: number; children: ReactNode }) {
    const enabled = !!server && !!nativeBridge();
    const [trust, setTrust] = useState('');
    const [state, set] = useState('loading');
    useEffect(() => {
        if (!enabled) return;
        const controller = new AbortController();
        let timer = 0;
        async function check() {
            try {
                const r = await fetch('/servers/' + server + '/sudo-session', {
                    cache: 'no-store',
                    signal: controller.signal,
                });
                if (!r.ok) throw Error();
                const data = await r.json();
                if (!controller.signal.aborted) {
                    set(data.state);
                    setTrust(data.trust ?? '');
                }
            } catch {
                if (!controller.signal.aborted) {
                    set('offline');
                    setTrust('');
                }
            }
            if (!controller.signal.aborted) timer = window.setTimeout(check, 2000);
        }
        void check();
        return () => {
            controller.abort();
            clearTimeout(timer);
        };
    }, [enabled, server]);
    return (
        <Trust.Provider value={enabled ? trust : ''}>
            <Session.Provider value={enabled ? state : 'unavailable'}>{children}</Session.Provider>
        </Trust.Provider>
    );
}

export function HelperStatus({ background }: { background?: string }) {
    const state = useContext(Session);
    const status: Record<string, string> = {
        locked: 'Locked',
        unlocked: 'Unlocked',
        busy: 'In use',
        loading: 'Checking…',
        denied: 'Unlock failed',
        offline: 'Session unavailable',
    };
    const interactive = background === 'Interactive only' || background === 'Interactive sudo required';
    const available = background === 'Healthy';
    return (
        <div className="space-y-1 text-sm">
            {state !== 'unavailable' && (
                <p>
                    Current session ·{' '}
                    <strong
                        className={state === 'unlocked' ? 'text-teal-700' : state === 'denied' ? 'text-amber-800' : ''}
                    >
                        {status[state] ?? 'Unknown'}
                    </strong>
                </p>
            )}
            <p className={background === 'Inaccessible' ? 'text-amber-800' : 'text-slate-500'}>
                Background access ·{' '}
                {available
                    ? 'Available'
                    : interactive
                      ? 'Off'
                      : background === 'Inaccessible'
                        ? 'Check failed'
                        : 'Unknown'}
            </p>
            {interactive && state === 'locked' && <p className="text-xs">Unlock sudo for reviewed tasks.</p>}
            {interactive && state === 'unlocked' && <p className="text-xs">Ready for reviewed tasks on this server.</p>}
        </div>
    );
}

export function useSudoState() {
    return useContext(Session);
}
export default function SudoSession({ server, hasAccessAction }: { server: number; hasAccessAction?: boolean }) {
    const bridge = nativeBridge();
    const state = useContext(Session);
    const trust = useContext(Trust);
    if (!bridge) return null;
    const manage = (action: string) => bridge.postMessage({ server: String(server), action });
    if (trust)
        return (
            <div className="ml-auto flex flex-wrap items-center gap-2 text-xs">
                <strong className={trust === 'trusted' ? 'text-teal-700' : 'text-amber-700'}>
                    {trust === 'trusted' ? 'Trusted' : trust === 'paused' ? 'Paused' : 'Needs attention'}
                </strong>
                {trust === 'paused' && <button onClick={() => manage('resume')}>Resume</button>}
                <details className="relative">
                    <summary>Access</summary>
                    <div className="absolute right-0 z-30 grid w-64 gap-2 rounded-lg border bg-panel p-3 shadow-lg">
                        <p>
                            Harbor and connected agents can run root commands, delete data and share filtered output
                            automatically while this Mac is unlocked.
                        </p>
                        <button onClick={() => manage('repair')}>Replace password</button>
                        <button onClick={() => manage('revoke')}>Revoke trust</button>
                        <button onClick={() => manage('forget')}>Revoke and forget password</button>
                    </div>
                </details>
            </div>
        );
    const unlocked = state === 'unlocked';
    const busy = state === 'busy';
    return (
        <div className="ml-auto flex items-center gap-2 text-xs">
            <button
                type="button"
                disabled={busy || state === 'loading' || state === 'offline'}
                onClick={() => manage(state === 'denied' ? 'repair' : 'trust')}
            >
                Trust this server
            </button>
            {state === 'denied' && <small role="alert">Unlock failed. Check SSH and sudo access.</small>}
            {state === 'offline' && <small role="alert">Session unavailable</small>}
            {!(hasAccessAction && state === 'locked') && (
                <button
                    type="button"
                    className="py-1 text-xs"
                    disabled={state === 'loading' || state === 'offline' || busy}
                    title={
                        unlocked
                            ? 'Lock this administrator session'
                            : 'Enter sudo once in a Mac dialog. Optionally remember it in Keychain.'
                    }
                    onClick={() => bridge.postMessage(unlocked ? 'lock' : { server: String(server) })}
                >
                    {unlocked ? <LockOpen /> : <Lock />}
                    {busy ? 'Sudo in use' : unlocked ? 'Sudo unlocked · Lock' : 'Unlock sudo'}
                </button>
            )}
        </div>
    );
}

export async function unlock(server: number) {
    const bridge = nativeBridge();
    if (!bridge) throw Error('Open Harbor on your Mac');
    const state = async () => {
        const data = await (await fetch('/servers/' + server + '/sudo-session', { cache: 'no-store' })).json();
        if (data.trust === 'paused' || data.trust === 'attention')
            throw Error('Check administrator access in the server header.');
        return data.state;
    };
    if ((await state()) === 'unlocked') return;
    bridge.postMessage({ server: String(server) });
    for (let i = 0; i < 60; i++) {
        await new Promise((resolve) => setTimeout(resolve, 1000));
        const value = await state();
        if (value === 'unlocked') return;
        if (value === 'denied') break;
    }
    throw Error('Administrator access is locked');
}
