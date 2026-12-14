import assert from 'node:assert/strict';
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { createServer } from 'vite';

const server = await createServer({
    configFile: false,
    server: { middlewareMode: true, hmr: false, watch: null },
    optimizeDeps: { noDiscovery: true },
    oxc: { jsx: { runtime: 'automatic' } },
});
try {
    const { InventoryTable } = await server.ssrLoadModule('/resources/js/components/Resources.tsx');
    const { liveTasks } = await server.ssrLoadModule('/resources/js/components/LiveActivity.tsx');
    const { Badge } = await server.ssrLoadModule('/resources/js/components/Resources.tsx');
    const task = { events: [{ status: 'running' }] };
    const background = { ...task, background: true };
    const finished = ['warning', 'success', 'failed', 'unknown', 'cancelled', 'blocked'].map((status) => ({
        events: [{ status }],
        finished: '2026-12-14T12:00:00Z',
    }));
    assert.deepEqual(liveTasks([background, ...finished]), []);
    assert.equal(liveTasks([task, task, background]).length, 2);
    assert.deepEqual(liveTasks([task, ...finished]), [task]);
    for (const state of ['Needs confirmation', 'Disabled', 'Not installed', 'Stale', 'Waiting', 'Unlock', 'Unknown']) {
        assert.doesNotMatch(renderToStaticMarkup(createElement(Badge, { state })), /amber|red-/);
    }
    assert.match(renderToStaticMarkup(createElement(Badge, { state: 'Critical' })), /red-/);
    const site = (domains, state) => ({ domains, name: domains, state });
    const items = [
        site('_', 'Enabled'),
        ...Array.from({ length: 9 }, (_, i) => site('old-' + i + '.test', 'Disabled')),
        ...Array.from({ length: 11 }, (_, i) => site('active-' + i + '.test', 'Enabled')),
    ];
    const html = renderToStaticMarkup(createElement(InventoryTable, { obs: { kind: 'nginx', items } }));
    const [main, disabled, fallback] = html.split(/<details class="border-t border-slate-200">/);
    assert.match(main, /Website domains · 11/);
    assert.equal(main.match(/active-\d+\.test/g)?.length, 11);
    assert.doesNotMatch(main, /old-|Catch-all/);
    assert.match(disabled, /Disabled configurations · 9/);
    assert.equal(disabled.match(/old-\d+\.test/g)?.length, 9);
    assert.match(fallback, /Default routing · 1/);
    assert.match(fallback, /Catch-all/);
    console.log('PASS: active websites shown, disabled sites and catch-all separately collapsed');
} finally {
    await server.close();
}
