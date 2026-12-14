import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import { mkdtempSync, rmSync } from 'node:fs';
import { once } from 'node:events';
import { createServer } from 'node:net';
import { DatabaseSync } from 'node:sqlite';
import { setTimeout as delay } from 'node:timers/promises';
import { randomBytes } from 'node:crypto';
import { webkit } from 'playwright-core';

const socket = createServer().listen(0, '127.0.0.1');
await once(socket, 'listening');
const port = String(socket.address().port);
socket.close();
const origin = 'http://127.0.0.1:' + port;
const profile = mkdtempSync('/private/tmp/harbor-ui.');
const token = randomBytes(32);
const service = spawn('dist/harbor-dev', [], {
    env: {
        ...process.env,
        HOME: profile,
        HARBOR_DATA_DIR: profile,
        HARBOR_MODE: 'lab',
        HARBOR_DESKTOP: '1',
        HARBOR_PORT: port,
    },
    stdio: ['pipe', 'ignore', 'inherit'],
});
service.stdin.write(token);
let browser, db;
try {
    browser = await webkit.launch();
    for (let i = 0; i < 80; i++) {
        if (
            await fetch(origin + '/desktop-ready')
                .then((r) => r.ok)
                .catch(() => false)
        )
            break;
        await delay(100);
    }
    const context = await browser.newContext({ viewport: { width: 390, height: 844 } });
    await context.addCookies([{ name: 'harbor_desktop', value: token.toString('hex'), url: origin, httpOnly: true }]);
    const page = await context.newPage();
    page.setDefaultTimeout(5000);
    const errors = [];
    page.on('pageerror', (e) => errors.push(e.message));
    await page.goto(origin + '/servers');
    await page.locator('h1').first().waitFor();
    await page.keyboard.press('Meta+k');
    await page.locator('dialog[open]').waitFor();
    await page.keyboard.press('Escape');
    await page.locator('dialog[open]').waitFor({ state: 'hidden' });
    db = new DatabaseSync(profile + '/harbor.sqlite');
    db.exec(`INSERT INTO servers VALUES(1,'Test lab','fixture.invalid',22,'fixture','development','','Ubuntu','fixture',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP);
 INSERT INTO projects VALUES(1,1,'Sample','/srv/test','fixture','Static site','app.test','','main','{}','{}',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP);
 INSERT INTO operations VALUES(1,1,'Deploy','Sample','failed','Build failed','[{"name":"Build","status":"failed","detail":"Dependency unavailable"}]',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP);`);
    const url = 'https://app.test/account';
    const config = {
        mode: 'local',
        routes: { [url]: 200, 'https://app.test/': 200 },
        services: [],
        workers: [],
        renewals: [],
        schedulers: {},
        diskWarning: 85,
        diskCritical: 95,
        memoryWarning: 90,
        observationEnabled: false,
    };
    db.prepare('INSERT INTO monitor_drafts VALUES(1,1,?,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)').run(
        JSON.stringify(config),
    );
    const monitor = {
        name: 'Monitor',
        state: 'Needs confirmation',
        mode: 'local',
        checked: String(Math.floor(Date.now() / 1000)),
        history: '[]',
        incidents: '[]',
        routes: '2',
        alerts: '0',
    };
    const check = {
        url,
        host: 'app.test',
        name: 'app.test/account',
        observedStatus: '302',
        expectedStatus: '200',
        review: 'redirect',
    };
    db.prepare(
        "INSERT INTO observations(server_id,kind,checked_at,items,issue,created_at,updated_at) VALUES(1,'monitoring',CURRENT_TIMESTAMP,?,'',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)",
    ).run(JSON.stringify([monitor, check]));
    const pages = [
        '/dashboard',
        '/servers',
        '/settings',
        '/operations',
        '/operations/1',
        '/servers/1/projects',
        '/servers/1/backups',
        ...'overview software monitoring handover services security maintenance databases scheduler websites certificates settings'
            .split(' ')
            .map((t) => '/servers/1?tab=' + t),
        ...'overview deployments services scheduler databases domains environment logs readiness settings'
            .split(' ')
            .map((t) => '/projects/1?tab=' + t),
    ];
    for (const width of [390, 1280]) {
        await page.setViewportSize({ width, height: 844 });
        for (const mode of ['light', 'dark']) {
            await page.emulateMedia({ colorScheme: mode });
            for (const path of pages) {
                const response = await page.goto(origin + path);
                assert.equal(response.status(), 200, path);
                await page.locator('h1').first().waitFor();
                await page.waitForFunction((mode) => document.documentElement.dataset.theme === mode, mode);
                await page.evaluate(() => document.fonts.ready.then(() => true));
                if (await page.evaluate(() => document.documentElement.scrollWidth > innerWidth))
                    errors.push('Overflow ' + mode + ' ' + path);
                assert.equal(await page.locator('[aria-label="Live activity"]').count(), 0);
                if (path.endsWith('tab=monitoring'))
                    await page.getByText('Confirm redirect', { exact: true }).first().waitFor();
                if (path === '/servers/1/backups') {
                    await page.getByText('No local snapshots found').waitFor();
                    assert.equal(await page.locator('[role="alert"]').count(), 0);
                }
                if (path === '/operations/1')
                    await page.getByText('Dependency unavailable', { exact: true }).first().waitFor();
            }
        }
    }
    await page.goto(origin + '/servers/1?tab=monitoring');
    await page.getByRole('button', { name: 'Confirm redirect' }).click();
    await page.getByRole('button', { name: 'Save local version' }).click();
    await page.getByRole('button', { name: 'Apply to server' }).waitFor();
    const saved = JSON.parse(
        db.prepare('SELECT configuration FROM monitor_drafts ORDER BY id DESC LIMIT 1').get().configuration,
    );
    assert.deepEqual(saved.routes, { ...config.routes, [url]: 302 });
    assert.equal(db.prepare('SELECT count(*) n FROM operations').get().n, 1);
    await page.reload();
    await page.getByText(/Expected response set in this draft/).waitFor();
    monitor.state = 'Healthy';
    check.expectedStatus = '302';
    check.review = '';
    db.prepare("UPDATE observations SET items=? WHERE kind='monitoring'").run(JSON.stringify([monitor, check]));
    await page.reload();
    await page
        .getByText(/Expected redirect/)
        .first()
        .waitFor();
    assert.equal(await page.getByRole('button', { name: 'Confirm redirect' }).count(), 0);
    db.prepare("UPDATE observations SET items=? WHERE kind='monitoring'").run(
        JSON.stringify([
            { ...monitor, state: 'Degraded' },
            check,
            { name: 'Incident 1', detail: 'other.test HTTP 500, expected 200', severity: 'critical' },
        ]),
    );
    await page.goto(origin + '/dashboard');
    await page.getByText('Critical', { exact: true }).first().waitFor();
    await page
        .getByText(/HTTP 500/)
        .first()
        .waitFor();
    db.exec(
        "INSERT INTO observations(server_id,kind,checked_at,items,issue,created_at,updated_at) VALUES(1,'mysql',NULL,'[]','Requires sudo',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)",
    );
    await page.goto(origin + '/servers/1');
    await page.getByText('Some checks need administrator access').waitFor();
    await page.goto(origin + '/servers/9999');
    await page.getByRole('link', { name: 'Return to dashboard' }).waitFor();
    assert.deepEqual(errors, []);
    console.log(
        'PASS',
        pages.length,
        'screens at 390px and 1280px in both themes, keyboard search and scoped redirect review',
    );
} finally {
    db?.close();
    await browser?.close();
    service.stdin.end();
    if (service.exitCode === null) {
        service.kill();
        await once(service, 'exit');
    }
    rmSync(profile, { recursive: true });
}
