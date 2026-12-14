#!/usr/bin/env bash
# Run in the prepared candidate with shared storage and environment linked.
# Arguments are the expected scoped MySQL account/schema and the application profile.
set -euo pipefail
expected=${1:?expected database and account}
profile=${2:?production or telescope}
[[ "$expected" =~ ^[a-zA-Z0-9_]+$ ]] || exit 2
case "$profile" in
  production) flags=(--no-dev) ;;
  telescope) flags=() ;;
  *) exit 2 ;;
esac
test -L .env && test -f .env || exit 2
test -L storage && test -d storage || exit 2
php8.4 "$(command -v composer)" install --no-scripts --no-interaction --prefer-dist --optimize-autoloader "${flags[@]}"
php8.4 artisan package:discover
php8.4 artisan config:cache
php8.4 -r '
require "vendor/autoload.php";
$app = require "bootstrap/app.php";
$app->make(Illuminate\Contracts\Console\Kernel::class)->bootstrap();
$conn = $app->make("db")->connection();
if ($conn->getDriverName() !== "mysql") exit(3);
$row = $conn->getPdo()->query("SELECT DATABASE(),CURRENT_USER()")->fetch(PDO::FETCH_NUM);
if ($row[0] !== $argv[1] || explode("@", $row[1])[0] !== $argv[1]) exit(3);
' "$expected"
if [[ -f package-lock.json ]]; then
  npm ci --no-audit --no-fund
  npm run build
elif [[ -f yarn.lock ]]; then
  yarn install --frozen-lockfile --non-interactive
  yarn build
else
  exit 2
fi
php8.4 artisan storage:link
state=$(php8.4 artisan migrate:status --no-ansi)
if grep -q Pending <<<"$state"; then exit 3; fi
php8.4 artisan migrate --force
if [[ "$profile" == telescope ]]; then
  state=$(php8.4 artisan migrate:status --path=vendor/laravel/telescope/database/migrations --no-ansi)
  if grep -q Pending <<<"$state"; then exit 3; fi
  php8.4 artisan migrate --path=vendor/laravel/telescope/database/migrations --force
fi
php8.4 artisan optimize
