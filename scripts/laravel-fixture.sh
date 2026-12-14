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
composer require --no-interaction --no-plugins --no-scripts --no-update laravel/scout meilisearch/meilisearch-php
composer update --no-dev --no-install --no-scripts --no-plugins --no-interaction
npm install --package-lock-only --ignore-scripts --no-audit --no-fund
sed -i '/^class User extends/{n;a\    use \\Laravel\\Scout\\Searchable;
}' app/Models/User.php
php -l app/Models/User.php
test ! -e .env
test ! -e /opt/larafixture
sudo cp -r . /opt/larafixture
VM
