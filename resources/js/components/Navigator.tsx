import { useEffect, useRef, useState } from 'react';
import { router, usePage } from '@inertiajs/react';
import { Search, Monitor, Moon, Sun, Star } from 'lucide-react';

type Item = { label: string; path: string };
const themes = ['system', 'light', 'dark'];
const common = [
    { label: 'Dashboard', path: '/' },
    { label: 'All servers', path: '/servers' },
    { label: 'Activity', path: '/operations' },
    { label: 'Settings', path: '/settings' },
];

export default function Navigator({ server, sections }: { server?: number; sections: Item[] }) {
    const { laboratory } = usePage<{ laboratory: boolean }>().props;
    const dialog = useRef<HTMLDialogElement>(null);
    const [theme, choose] = useState(() => Math.max(0, themes.indexOf(localStorage.getItem('theme') || '')));
    const Theme = [Monitor, Sun, Moon][theme];
    const [query, search] = useState('');
    const [targets, setTargets] = useState<Item[]>([]);
    const [notice, setNotice] = useState('');
    const [stars, pin] = useState(() => new Set((localStorage.getItem('pins') || '').split('|').filter(Boolean)));
    const [cursor, move] = useState(0);
    useEffect(() => {
        const prefs = (
            window as Window & {
                webkit?: {
                    messageHandlers?: {
                        preferences?: { postMessage: (data: { theme: string; pins: string }) => void };
                    };
                };
            }
        ).webkit?.messageHandlers?.preferences;
        prefs?.postMessage({ theme: themes[theme], pins: [...stars].join('|') });
    }, [theme, stars]);
    useEffect(() => {
        const system = matchMedia('(prefers-color-scheme: dark)');
        function apply() {
            document.documentElement.dataset.theme = theme === 0 ? (system.matches ? 'dark' : 'light') : themes[theme];
        }
        apply();
        localStorage.setItem('theme', themes[theme]);
        system.addEventListener('change', apply);
        return () => system.removeEventListener('change', apply);
    }, [theme]);
    useEffect(() => {
        const controller = new AbortController();
        function show() {
            search('');
            move(0);
            dialog.current?.showModal();
            setNotice('Loading workspace…');
            void fetch('/navigation?server=' + (server || 0), { signal: controller.signal, cache: 'no-store' })
                .then(async (r) => {
                    if (!r.ok) throw new Error();
                    setTargets(await r.json());
                    setNotice('');
                })
                .catch(() => setNotice('Unable to load servers. Reopen to retry.'));
        }
        function shortcut(e: KeyboardEvent) {
            if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
                e.preventDefault();
                show();
            }
        }
        const el = dialog.current;
        document.addEventListener('keydown', shortcut);
        el?.addEventListener('open-search', show);
        return () => {
            controller.abort();
            document.removeEventListener('keydown', shortcut);
            el?.removeEventListener('open-search', show);
        };
    }, [server]);
    const matches = [...(server ? sections : []), ...targets, ...common]
        .filter((i) => i.label.toLowerCase().includes(query.trim().toLowerCase()))
        .sort((a, b) => Number(stars.has(b.path)) - Number(stars.has(a.path)));
    function visit(i: Item) {
        dialog.current?.close();
        router.visit(i.path);
    }
    return (
        <div className="ml-auto flex items-center gap-1">
            {laboratory ? (
                <span className="rounded border border-cyan-300/40 px-2 py-1 text-[11px] font-semibold tracking-widest text-cyan-200">
                    LAB
                </span>
            ) : (
                <span
                    title="Connected workspace · actions affect real servers"
                    className="rounded border border-amber-300/50 px-2 py-1 text-[11px] font-semibold tracking-widest text-amber-200"
                >
                    LIVE
                </span>
            )}
            <button
                type="button"
                className="mast-tool"
                aria-label="Search workspace"
                onClick={() => dialog.current?.dispatchEvent(new Event('open-search'))}
            >
                <Search />
                <span className="hidden sm:inline">Search　⌘K</span>
            </button>
            <button
                type="button"
                className="mast-tool"
                title={'Theme · ' + themes[theme]}
                aria-label={'Theme · ' + themes[theme]}
                onClick={() => choose((theme + 1) % 3)}
            >
                <Theme />
            </button>
            <dialog
                ref={dialog}
                onKeyDown={(event) => {
                    if (event.key === 'Escape' && !event.nativeEvent.isComposing) {
                        event.preventDefault();
                        event.currentTarget.close();
                    }
                }}
                aria-label="Search workspace"
                className="m-auto w-[min(94vw,540px)] rounded-xl bg-panel p-3 text-slate-900 shadow-xl backdrop:bg-black/40"
            >
                <input
                    type="search"
                    placeholder={server ? 'Find a project, server or section' : 'Find a server or workspace page'}
                    aria-label="Search destinations"
                    value={query}
                    onChange={(e) => {
                        search(e.target.value);
                        move(0);
                    }}
                    onKeyDown={(e) => {
                        if (e.key === 'Enter' && matches[cursor]) {
                            e.preventDefault();
                            visit(matches[cursor]);
                        }
                        if (['ArrowDown', 'ArrowUp'].includes(e.key) && matches.length) {
                            e.preventDefault();
                            const n = (cursor + (e.key === 'ArrowDown' ? 1 : -1) + matches.length) % matches.length;
                            move(n);
                            document.getElementById('dest-' + n)?.scrollIntoView({ block: 'nearest' });
                        }
                    }}
                />
                <div className="mt-2 max-h-[50vh] overflow-auto">
                    {matches.map((i, n) => (
                        <div
                            id={'dest-' + n}
                            className={'flex items-center rounded-lg ' + (n === cursor ? 'bg-slate-100' : '')}
                            key={i.path}
                        >
                            <button className="palette-item flex-1 justify-start text-left" onClick={() => visit(i)}>
                                {i.label}
                            </button>
                            <button
                                className="palette-item"
                                aria-label={'Pin ' + i.label}
                                aria-pressed={stars.has(i.path)}
                                onClick={() => {
                                    const next = new Set(stars);
                                    if (!next.delete(i.path)) next.add(i.path);
                                    pin(next);
                                    localStorage.setItem('pins', [...next].join('|'));
                                    move(0);
                                }}
                            >
                                <Star fill={stars.has(i.path) ? 'currentColor' : 'none'} />
                            </button>
                        </div>
                    ))}
                </div>
                <span className="sr-only" role="status" aria-atomic="true">
                    {notice ||
                        (matches[cursor]
                            ? matches[cursor].label + ', ' + (cursor + 1) + ' of ' + matches.length
                            : 'No matches')}
                </span>
                <div className="flex items-center justify-between gap-2 p-2 text-xs text-slate-500">
                    <span>{notice || (!matches.length ? 'No matches' : '↑ ↓ Navigate　↵ Open')}</span>
                    <button
                        type="button"
                        className="palette-item"
                        aria-label="Close search"
                        onClick={() => dialog.current?.close()}
                    >
                        Close　Esc
                    </button>
                </div>
            </dialog>
        </div>
    );
}
