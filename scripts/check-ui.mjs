import assert from 'node:assert/strict';
import { spawn, execFileSync } from 'node:child_process';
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
const binary = 'dist/harbor-dev';
function mcp(name, args = { serverId: 1 }) {
    const raw = execFileSync(binary, ['mcp'], {
        input:
            JSON.stringify({ jsonrpc: '2.0', id: 1, method: 'tools/call', params: { name, arguments: args } }) + '\n',
        timeout: 5000,
        env: { ...process.env, HOME: profile, HARBOR_DATA_DIR: profile, HARBOR_MODE: 'lab' },
    });
    const { result } = JSON.parse(raw);
    assert.equal(result.isError, false, name);
    return result.structuredContent;
}
const service = spawn(binary, [], {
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
    const search = page.getByRole('searchbox', { name: 'Search destinations' });
    await search.fill('activ');
    await page.getByRole('dialog').getByRole('status').filter({ hasText: 'Activity, 1 of 1' }).waitFor();
    await page.keyboard.press('Escape');
    await page.locator('dialog[open]').waitFor({ state: 'hidden' });
    await page.keyboard.press('Meta+k');
    await page.getByRole('button', { name: 'Close search' }).click();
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
    const project = { projectId: 1 };
    const observed = db.prepare(
        "INSERT INTO observations(server_id,kind,checked_at,items,issue,created_at,updated_at) VALUES(1,?,CURRENT_TIMESTAMP,?,'',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)",
    );
    observed.run('health', JSON.stringify([{ cpu: '24', disk: '56', ram: '61' }]));
    observed.run('runtimes', JSON.stringify([{ name: 'PHP', version: '8.4', state: 'Installed' }]));
    observed.run('diagnostics', JSON.stringify([{ name: 'Management helper', state: 'Interactive only' }]));
    observed.run(
        'projects',
        JSON.stringify([{ name: 'Other', root: '/srv/other', domains: 'other.test', current: '/srv/other/current' }]),
    );
    const health = mcp('get_server_health');
    assert.equal(health.usage.cpu, '24');
    assert.equal(health.monitor, monitor.state);
    assert.deepEqual(mcp('list_issues').issues, health.issues);
    assert.ok(health.issues.some((i) => i.check === url && i.severity === 'needs_confirmation'));
    assert.equal(mcp('get_monitoring_history').confirmations[0].observedStatus, 302);
    assert.equal(mcp('get_diagnostics').observations[0].items[0].state, 'Interactive only');
    assert.equal(mcp('get_server_capabilities').runtimes[0].version, '8.4');
    assert.equal(mcp('inspect_project', project).project.domain, 'app.test');
    assert.equal(mcp('discover_websites').projects[0].root, '/srv/other');
    assert.equal(mcp('plan_adoption', { serverId: 1, domain: 'other.test' }).status, 'review_required');
    assert.equal(mcp('get_preferences', {}).preferences.keyPath, '');
    assert.ok(mcp('list_admin_actions', {}).resources.nginx.includes('test'));
    assert.deepEqual(mcp('list_backups').backups, []);
    assert.equal(mcp('get_recovery_status', project).verifiedLocalSnapshots, 0);
    assert.deepEqual(mcp('get_deployment_history', project).deployments, []);
    assert.equal(mcp('list_operations').operations[0].status, 'failed');
    assert.equal(mcp('get_logs', { operationId: 1 }).steps[0].name, 'Build');
    assert.deepEqual(mcp('list_active_operations').tasks, []);
    assert.equal(mcp('get_operational_health').report.forgeRetired, false);
    execFileSync(binary, ['server:record-forge-retirement', '--server=1', '--confirm=Test lab'], {
        env: { ...process.env, HOME: profile, HARBOR_DATA_DIR: profile, HARBOR_MODE: 'lab' },
    });
    const report = mcp('get_handover_report').report;
    assert.equal(report.history.ownerConfirmed, true);
    assert.deepEqual(mcp('get_operational_health').report, report);
    assert.deepEqual(mcp('get_independence_report').report.groups, report.groups);
    assert.deepEqual(mcp('get_observation_status').observation, report.observation);
    assert.deepEqual(mcp('get_verification_progress').progress, report.insights.progress);
    assert.deepEqual(mcp('get_recovery_coverage').recovery, report.recovery);
    assert.deepEqual(mcp('diagnose_incident').incidents, report.insights.incidents);
    assert.deepEqual(mcp('get_attention_items').items, report.insights.attention);
    assert.deepEqual(mcp('get_maintenance_recommendations').recommendations, report.insights.maintenance);
    assert.deepEqual(mcp('get_certificate_renewal_report').renewals, report.renewals);
    assert.deepEqual(mcp('get_recovery_report').recovery, report.recovery);
    assert.equal(report.recovery[0].domain, 'app.test');
    assert.equal(report.recovery[0].components.length, 8);
    assert.equal(report.recovery[0].components.find((c) => c.key === 'siteRestore').passed, false);
    assert.equal(report.observation.requiredHours, 168);
    assert.equal(report.observation.offlineVerified, false);
    const blockers = mcp('get_handover_blockers').report;
    assert.ok(report.blockers > 0);
    assert.deepEqual(
        blockers.groups.flatMap((g) => g.checks ?? []),
        report.groups.flatMap((g) => g.checks ?? []).filter((c) => !c.passed),
    );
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
                if (path.endsWith('tab=handover')) {
                    await page.getByText('Forge retired and subscription cancelled').waitFor();
                    assert.equal(await page.getByText(/NO-GO|Retirement requires separate approval/).count(), 0);
                    await page.getByRole('button', { name: 'Refresh report' }).click();
                    await page.getByText('One hour with Harbor closed').waitFor();
                    const summary = page.locator('summary').filter({ hasText: 'app.test' }).first();
                    await summary.focus();
                    await page.keyboard.press('Enter');
                    await page.getByText('No local backup found.').waitFor();
                    assert.equal(await page.getByRole('button', { name: 'Verify all websites' }).isDisabled(), true);
                }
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
    await page.goto(origin + '/servers/1?tab=handover');
    await page.getByText('Record a review', { exact: true }).first().click();
    await page.getByPlaceholder('Review record or operation number').first().fill('Lab console verification');
    await page.getByRole('button', { name: 'Confirm verified evidence' }).click();
    await page.getByText('Withdraw confirmation', { exact: true }).first().click();
    assert.equal(mcp('get_operational_health').report.groups[0].checks.find((c) => c.key === 'console').passed, true);
    await page.getByRole('button', { name: 'Withdraw review' }).click();
    await page.getByText('Record a review', { exact: true }).first().waitFor();
    await page.waitForFunction(() => !document.body.innerText.includes('Withdraw confirmation'));
    assert.equal(mcp('get_operational_health').report.groups[0].checks.find((c) => c.key === 'console').passed, false);
    const started = new Date().toISOString();
    const activity = (id, title) => ({
        id,
        title,
        started,
        serverId: 1,
        actor: 'Harbor',
        operationId: 0,
        events: [{ stage: 'Installing dependencies', status: 'running', at: started }],
    });
    const first = activity('one', 'First deployment');
    const second = activity('two', 'Second deployment');
    const scan = { ...activity('scan', 'Automatic refresh'), background: true };
    const panel = page.getByRole('complementary', { name: 'Live activity' });
    await page.route('**/activity/live', (route) => route.fulfill({ json: [scan, first, second] }));
    await page.goto(origin + '/dashboard');
    const toggle = panel.getByRole('button', { name: 'Live activity · 2' });
    await toggle.waitFor();
    assert.equal(await panel.getByText(scan.title).count(), 0);
    await toggle.focus();
    await page.keyboard.press('Space');
    await panel.getByText(first.title).waitFor({ state: 'hidden' });
    await page.keyboard.press('Enter');
    await panel.getByText(first.title).waitFor();
    first.finished = new Date().toISOString();
    await panel.getByText('Live activity · 1').waitFor();
    assert.equal(await panel.getByText(first.title).count(), 0);
    second.finished = new Date().toISOString();
    await panel.waitFor({ state: 'detached' });
    await page.unroute('**/activity/live');
    await page.goto(origin + '/servers/1?tab=monitoring');
    await page.getByText('Optional external outage checks').click();
    assert.ok(await page.getByRole('button', { name: /Download selected routes/ }).isDisabled());
    await page.getByRole('button', { name: 'Confirm redirect' }).click();
    await page.getByRole('button', { name: 'Save local version' }).click();
    await page.getByRole('button', { name: 'Compare with live settings' }).waitFor();
    assert.equal(await page.getByRole('button', { name: 'Apply to server' }).count(), 0);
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
    assert.deepEqual(mcp('get_monitoring_config').confirmations, []);
    assert.equal(mcp('get_server_health').monitor, 'Healthy');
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
    const issues = mcp('list_issues').issues;
    assert.ok(issues.some((issue) => issue.severity === 'critical' && issue.detail.includes('HTTP 500')));
    assert.ok(issues.some((issue) => issue.severity === 'waiting' && issue.check === 'administrator'));
    db.exec("UPDATE observations SET checked_at=datetime('now','-2 hours') WHERE kind='health'");
    assert.equal(mcp('get_server_health').usage, undefined);
    assert.ok(mcp('list_issues').issues.some((issue) => issue.severity === 'unknown'));
    await page.goto(origin + '/servers/9999');
    await page.getByRole('link', { name: 'Return to dashboard' }).waitFor();
    db.exec(
        `INSERT INTO projects VALUES(2,1,'PHP','/srv/php','php','Laravel PHP','php.test','','main','{"managed:harbor-php-mailpit.service":"exclusive"}','{"mailpit":"yes","provision":"0123456789abcdef0123456789abcdef"}',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)`,
    );
    db.exec(`INSERT INTO projects VALUES(3,1,'Review site','/srv/verify','fixture','Laravel PHP','verify.test','','main','{}','{"trigger":"paused","current":"/srv/verify/releases/now"}',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP);
    INSERT INTO project_reviews VALUES(1,1,3,'database','old','review','sample_site','runtime','migration','old',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)`);
    const verifyPage = await context.newPage();
    await verifyPage.addInitScript(() => {
        Object.defineProperty(window, 'webkit', {
            value: {
                messageHandlers: {
                    sudoSession: {
                        postMessage() {
                            throw Error('Already unlocked');
                        },
                    },
                },
            },
        });
    });
    await verifyPage.route('**/sudo-session', (r) => r.fulfill({ json: { state: 'unlocked' } }));
    const calls = [];
    await verifyPage.route('**/admin-plans', (r) => {
        calls.push(r.request().postDataJSON());
        return r.fulfill({ json: { ticket: 'fixture' } });
    });
    await verifyPage.route('**/admin-executions', (r) => {
        calls.push(r.request().postDataJSON());
        return r.fulfill({ json: { ok: true, output: 'Permission check passed' } });
    });
    await verifyPage.goto(origin + '/projects/3?tab=databases');
    await verifyPage.getByRole('button', { name: 'Verify permissions' }).click({ timeout: 5000 });
    await verifyPage.getByText('Permission check passed').waitFor({ timeout: 5000 });
    assert.deepEqual(calls, [{ task: 'db-verify', projectId: 3 }, { ticket: 'fixture' }]);
    await verifyPage.close();
    db.exec('DELETE FROM project_reviews WHERE project_id=3; DELETE FROM projects WHERE id=3');
    const mapping = {
        serverId: 1,
        root: '/srv/other',
        current: '/srv/other/current',
        name: 'Other',
        kind: 'Static site',
        branch: 'main',
        domain: 'other.test',
        workflow: 'static-release',
        checkedAt: mcp('discover_websites').checkedAt,
    };
    const change = {
        ...mapping,
        name: 'Sample',
        root: '/srv/test',
        previousRoot: '/srv/test',
        current: '/srv/test',
        domain: 'app.test',
        trigger: 'none',
        updatedAt: mcp('list_projects').projects.find((p) => p.id === 1).updatedAt,
    };
    for (const [name, args, fragment] of [
        ['plan_schedule_update', { projectId: 2, state: 'review' }, 'review'],
        ['plan_service_action', { projectId: 2, service: 'mailpit', action: 'restart' }, 'mailpit'],
        ['plan_batch_adoption', { serverId: 1, configuration: JSON.stringify([mapping]) }, 'other.test'],
        ['plan_update_project', { projectId: 1, configuration: JSON.stringify([change]) }, 'app.test'],
    ]) {
        const plan = mcp(name, args);
        assert.equal(plan.status, 'requires_approval');
        assert.ok(plan.summary.includes(fragment) && plan.ticket && Date.parse(plan.expires) > Date.now(), name);
    }
    assert.equal(mcp('list_projects').projects.length, 2);
    // Exercise the same private control frames as the native launcher using only the lab profile.
    await page.addInitScript(() => {
        window.webkit = {
            messageHandlers: {
                sudoSession: {
                    postMessage: (value) => {
                        window.lastAccessAction = value;
                    },
                },
            },
        };
    });
    await page.goto(origin + '/servers/1');
    const access = page.getByRole('button', { name: 'Trust this server' });
    await access.click();
    assert.deepEqual(await page.evaluate(() => window.lastAccessAction), { server: '1', action: 'trust' });
    const info = await page.evaluate(async () => (await fetch('/servers/1/sudo-session')).json());
    assert.equal(info.trust, '');
    const nativeGrant = (state) => {
        const frame = Buffer.alloc(77);
        frame.fill(255, 0, 8);
        frame.writeUInt32BE(65, 8);
        frame[12] = state;
        frame.write(info.scope, 13);
        service.stdin.write(frame);
    };
    nativeGrant(1);
    await page.getByText('Trusted', { exact: true }).waitFor();
    const trustedPlan = mcp('plan_schedule_update', { projectId: 2, state: 'review' });
    assert.equal(trustedPlan.requiresMacApproval, false);
    assert.equal(mcp('execute_approved_operation', { ticket: trustedPlan.ticket }).status, 'success');
    service.stdin.write(Buffer.alloc(12));
    await page.getByText('Paused', { exact: true }).waitFor();
    nativeGrant(1);
    await page.getByText('Trusted', { exact: true }).waitFor();
    await page.locator('.crumbs summary').click();
    await page.getByRole('button', { name: 'Revoke trust' }).click();
    assert.equal(await page.evaluate(() => window.lastAccessAction.action), 'revoke');
    nativeGrant(0);
    await access.waitFor();
    assert.equal(mcp('plan_schedule_update', { projectId: 2, state: 'review' }).status, 'requires_approval');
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
