#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."
[[ ${HARBOR_MODE:-} == lab && "$HARBOR_DATA_DIR" == "$(dirname "$LIMA_HOME")/profile" ]]
guest() { ssh -F "$LIMA_HOME/harbor-lab-recovery/ssh.config" lima-harbor-lab-recovery "$@"; }
[[ $(guest hostname) == lima-harbor-lab-recovery ]]
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
cat >"$tmp/main.go" <<'GO'
package main
import (
 "crypto/rand";"encoding/base64";"context";"log";"os";"os/exec";"strings";"time"
 laravel "go.laravel.com"
 "go.laravel.com/config"
 "go.laravel.com/routing"
 "go.laravel.com/web"
)
func main(){
 key:=make([]byte,32);rand.Read(key)
 os.Setenv("APP_KEY","base64:"+base64.StdEncoding.EncodeToString(key))
 os.Setenv("APP_URL","https://overlap.test")
 os.Setenv("SESSION_DRIVER","memory")
 cwd,e:=os.Getwd();if e!=nil{log.Fatal(e)}
 check:=func(r *web.Request)*web.Response{
 ctx,cancel:=context.WithTimeout(r,2*time.Second);defer cancel()
 if err:=exec.CommandContext(ctx,"/usr/bin/psql","-X","-d","postgres","-c","select 1").Run();err!=nil{return web.Abort(503)}
 return web.Text(cwd[len(cwd)-1:])
 }
 app,e:=laravel.New(laravel.Options{Routes:laravel.Routes{Web:func(route *routing.Router,_ *config.Config){route.Get("/up",check);route.Get("/",check)}}})
 if e!=nil{log.Fatal(e)}
 defer app.Close()
 log.Fatal(app.Serve(context.Background(),"127.0.0.1:"+strings.TrimPrefix(os.Args[len(os.Args)-1],"--port=")))
}
GO
GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -o "$tmp/app" "$tmp/main.go"
guest 'cat >/tmp/overlap_fixture' <"$tmp/app"
guest bash -se <<'VM'
set -eu
sudo -u postgres psql -tAc "SELECT 1 FROM pg_roles WHERE rolname='www-data'"|grep -qx 1 || sudo -u postgres createuser www-data
cd /tmp/larafixture
user=$(id -un)
[[ "$user" =~ ^[a-z][a-z0-9_]*$ ]]
sudo mysql -e "CREATE DATABASE IF NOT EXISTS harbor_fixture; CREATE USER IF NOT EXISTS '$user'@'localhost' IDENTIFIED WITH auth_socket; GRANT ALL ON harbor_fixture.* TO '$user'@'localhost';"
export DB_CONNECTION=mysql DB_HOST=localhost DB_USERNAME="$user" DB_DATABASE=harbor_fixture DB_PASSWORD='' SESSION_DRIVER=array CACHE_STORE=array
php artisan migrate --force
php artisan migrate:status
if DB_DATABASE=harbor_missing php artisan migrate:status >/dev/null 2>&1;then exit 1;fi
VM
export COPYFILE_DISABLE=1
tar cf - scripts/{release-fixture,test-overlap}.py services/go_release.py ops/{database,migrations,retention}.py actions/remote/{nginx,ownership,release}.py |
guest 'set -e;dir=$(mktemp -d);cd "$dir"; tar xf -;cat ops/retention.py services/go_release.py > scripts/go_release.py; sudo env HARBOR_OVERLAP_PG=1 python3 scripts/test-overlap.py; sudo python3 scripts/release-fixture.py static php go export next'
