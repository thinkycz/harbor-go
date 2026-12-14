#!/bin/bash
set -euo pipefail
[[ ${HARBOR_MODE:-} == lab && "$LIMA_HOME" == /tmp/harbor-check.*/vms ]]
vm=harbor-lab-secondary
[[ $(limactl shell "$vm" -- hostname) == lima-harbor-lab-secondary ]]
limactl shell "$vm" -- sudo env DEBIAN_FRONTEND=noninteractive apt-get install -y mysql-server php-cli php-mysql php-fpm composer npm
limactl shell "$vm" -- bash -se <<'VM'
set -eu
sudo install -d -o "$(id -un)" -g "$(id -gn)" /srv/rebuild
cd /srv/rebuild
(
  root="$HOME/private-files.test"
  mkdir -p "$root"/{storage/app,releases/one/{vendor,public}}
  cd "$root"
  ln -s releases/one current
  ln -s "$root"/storage current/storage
  echo 'APP_KEY=temporary-site-fixture-key' > .env
  ln -s "$root"/.env current/.env
  for f in artisan vendor/autoload.php public/index.php; do echo fixture > "current/$f"; done
  echo fixture > storage/app/upload
)
mkdir -p releases
git init -q -b main source
cd source
mkdir -p public database/migrations bootstrap/cache
touch bootstrap/cache/.gitkeep
echo legacy > public/index.html
echo '<?php // First version' > database/migrations/2026_01_01_000000_start.php
echo '{"name":"fixture/rebuild","require":{}}' > composer.json
echo '{"name":"fixture","version":"1.0.0","scripts":{"build":"mkdir -p public/build && echo {} > public/build/manifest.json"}}' > package.json
npm install --package-lock-only --offline --no-audit --no-fund
cat >artisan <<'PHP'
<?php
if ($argv[1] === 'config:cache') {
    $mysql = ['driver'=>'mysql', 'host'=>'127.0.0.1', 'port'=>3306,
        'database'=>getenv('DB_DATABASE'), 'username'=>getenv('DB_USERNAME'), 'password'=>getenv('DB_PASSWORD')];
    $config = ['database'=>['default'=>'mysql','connections'=>['mysql'=>$mysql]]];
    file_put_contents("bootstrap/cache/config.php","<?php return ".var_export($config,true).";");
} elseif ($argv[1] === 'migrate:status') {
    $db=(require 'bootstrap/cache/config.php')['database']['connections']['mysql'];
    $conn=new PDO('mysql:host=127.0.0.1;dbname='.$db['database'],$db['username'],$db['password']);
    foreach ($conn->query('SELECT migration FROM migrations') as $row) echo $row['migration']." Ran\n";
} elseif (!in_array($argv[1],['package:discover','route:cache','view:cache'])) exit(1);
PHP
git add .
git -c user.email=lab@example.test -c user.name=Lab commit -qm initial
git clone -q . ../releases/legacy
mkdir ../releases/legacy/storage
ln -s releases/legacy ../current
echo rebuilt > public/index.html
echo '<?php // Replacement version' > database/migrations/2026_01_01_000000_start.php
git -c user.email=lab@example.test -c user.name=Lab commit -qam replacement
echo '127.0.0.1 rebuild.test' |sudo tee -a /etc/hosts >/dev/null
sudo tee /etc/nginx/sites-available/rebuild.test >/dev/null <<'NGINX'
server {
 listen 80;
 server_name rebuild.test;
 root /srv/rebuild/current/public;
}
NGINX
sudo ln -s /etc/nginx/sites-available/rebuild.test /etc/nginx/sites-enabled/rebuild.test
sudo systemctl reload nginx
sudo certbot --nginx --non-interactive --server https://127.0.0.1:14000/dir -d rebuild.test
curl -fsS https://rebuild.test/ | grep -Fx legacy
VM
{
    cat ops/database.py
    echo
    cat <<'PYTHON'
import hashlib, subprocess, shlex
root="/srv/rebuild"
owner=Path(root).owner()
key=identity(root,"legacy")
VAULT.mkdir(parents=True,mode=0o700,exist_ok=True)
sql("CREATE DATABASE legacy; USE legacy; CREATE TABLE sales (id int); INSERT INTO sales VALUES (17)")
record=dict(schema="legacy",root=root,owner=owner,runtime=[key,secrets.token_hex(32)],migration=[key+"_ddl",secrets.token_hex(32)])
receipt=VAULT/(key+".json")
stage(receipt,record)
record["state"]="verified"
persist(receipt,record)
subprocess.run(["sudo","-u",owner,"bash","-se"],input="umask 077\nexport DB_USERNAME="+shlex.quote(key)+" DB_DATABASE=legacy DB_PASSWORD="+shlex.quote(record["runtime"][1])+"\nphp artisan config:cache\n",text=True,cwd=root+"/current",check=True)
# Capture the two table definitions from a separate empty MySQL schema.
sql("CREATE DATABASE rehearsal; USE rehearsal; CREATE TABLE migrations (migration varchar(255) NOT NULL, batch int NOT NULL) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci; CREATE TABLE sales (id int NOT NULL) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci")
tables={name:sql("SHOW CREATE TABLE rehearsal."+name).split("\t",1)[1] for name in ("migrations","sales")}
f=Path(root+"/source/database/migrations/2026_01_01_000000_start.php")
def rev(folder):
    return subprocess.check_output(["sudo","-u",owner,"git","-C",root+"/"+folder,"rev-parse","HEAD"],text=True).strip()
print(json.dumps(dict(live=rev("current"),candidate=rev("source"),tables=tables,files={f.stem:hashlib.sha256(f.read_bytes()).hexdigest()})))
PYTHON
} | limactl shell "$vm" -- sudo python3 -IB - > "$HARBOR_DATA_DIR/rehearsal.json"
