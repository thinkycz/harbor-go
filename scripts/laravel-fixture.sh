#!/bin/bash
# Prepare synthetic data as the guest's unprivileged user, with no host mounts.
set -euo pipefail
[[ "${LIMA_HOME:-}" == /tmp/harbor-check.*/vms && "$HARBOR_MODE" == lab ]]
[[ "$(limactl shell harbor-bootstrap -- hostname)" == lima-harbor-bootstrap ]]
limactl shell harbor-bootstrap -- bash -se <<'VM'
set -eu
export PATH=/opt/harbor/node-22/bin:$PATH
cd "$(mktemp -d)"
composer create-project --no-scripts --no-plugins --no-interaction --no-install laravel/laravel fixture '^12'
cd fixture
composer require --no-interaction --no-plugins --no-scripts --no-update laravel/scout meilisearch/meilisearch-php predis/predis
composer update --no-dev --no-install --no-scripts --no-plugins --no-interaction
npm install --package-lock-only --ignore-scripts --no-audit --no-fund
sed -i '/^class User extends/{n;a\    use \\Laravel\\Scout\\Searchable;
}' app/Models/User.php
php -l app/Models/User.php
cat >>routes/console.php <<'PHP'

use Illuminate\Support\Facades\Schedule;
use Illuminate\Support\Facades\Cache;
use Illuminate\Support\Facades\Mail;

Schedule::call(function () {
    file_put_contents(storage_path('tick'), trim(file_get_contents(base_path('version.txt'))), LOCK_EX);
})->everyMinute();

Artisan::command('fixture:dispatch', function () {
    if (config('queue.default') === 'sync' || !app()->environment('development') || config('app.debug')) {
        throw new RuntimeException('Unexpected runtime configuration');
    }
    dispatch(function () {
        Mail::raw('Testing', fn ($m) => $m->to('test@example.invalid')->subject('Smoke'));
        file_put_contents(storage_path('processed'), trim(file_get_contents(base_path('version.txt')))."\n", FILE_APPEND | LOCK_EX);
    });
});

Artisan::command('fixture:cache {action}', function () {
    $store = Cache::store('redis');
    if ($this->argument('action') === 'write') {
        $store->put('probe', 'live', 2);
    }
    $this->line($store->get('probe', 'expired'));
});
PHP
echo "Route::get('/fixture', fn () => trim(file_get_contents(base_path('version.txt'))));" >>routes/web.php
sed -i "s/env('REDIS_CLIENT', 'phpredis')/'predis'/;s/env('REDIS_PREFIX',/env('REDIS_PREFIX', md5(realpath(storage_path()))./" config/database.php
php -l config/database.php
php -l routes/console.php
test ! -e .env
test ! -e /opt/larafixture
sudo cp -r . /opt/larafixture
VM
