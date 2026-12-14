#!/bin/bash
set -euo pipefail
[[ ${HARBOR_MODE:-} == lab && "$HARBOR_DATA_DIR" == "$(dirname "$LIMA_HOME")/profile" ]]
guest() { limactl shell harbor-lab-recovery -- "$@"; }
[[ $(guest hostname) == lima-harbor-lab-recovery ]]
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
cat >"$tmp/main.go" <<'GO'
package main
import (laravel "go.laravel.com";"context";"os";"log")
func main(){
 app,e:=laravel.New(laravel.Options{Routes:laravel.Routes{Health:"/up"}});if e!=nil{log.Fatal(e)}
 defer app.Close()
 log.Fatal(app.Serve(context.Background(),"127.0.0.1:"+os.Getenv("SERVER_PORT")))
}
GO
GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -o "$tmp/app" "$tmp/main.go"
guest sh -c 'cat >/tmp/go_fixture && chmod 755 /tmp/go_fixture' <"$tmp/app"
guest bash -se <<'VM'
set -eu
cd /tmp
sudo env DEBIAN_FRONTEND=noninteractive apt-get -o DPkg::Lock::Timeout=180 install -y php-fpm php-mbstring php-xml php-sqlite3 php-mysql composer unzip nodejs npm mysql-server postgresql
if [[ ! -d larafixture ]];then
 composer create-project --no-scripts --no-plugins --no-interaction --no-dev laravel/laravel larafixture '^12'
fi
mkdir -p nextfixture/app
cd nextfixture
npm install --no-audit --no-fund next@16 react@19 react-dom@19
echo 'export default function Layout({children}){return <html><body>{children}</body></html>}' >app/layout.js
echo 'export default function Page(){return <main>Harbor fixture</main>}' >app/page.js
export NEXT_TELEMETRY_DISABLED=1
echo 'module.exports={output:"export"}' >next.config.js
npx next build --webpack
echo 'module.exports={}' >next.config.js
npx next build --webpack
cp -r .next /tmp/serverbuild
VM
