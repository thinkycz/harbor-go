package actions

import (
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"time"

	"app/models"
	"app/services"
)

//go:embed remote/ownership.py
var ownership string

// Privileged scripts are fixed at build time. Send the payload through stdin.
func privileged(ctx context.Context, s models.Server, script string, input any, result any) error {
	return privilegedWithin(ctx, s, script, input, result, 90*time.Second)
}
func privilegedWithin(ctx context.Context, s models.Server, script string, input any, result any, timeout time.Duration) error {
	const run = `import subprocess,sys
data=json.dumps(args['payload'])
program='import json\nargs=json.loads('+repr(data)+')\n'+args['script']
sys.exit(subprocess.run(['sudo','-n','/usr/bin/python3','-IB','-'],input=program,text=True,cwd='/').returncode)`
	svc := services.From(ctx)
	var out []byte
	var err error
	if status := svc.Administrator.Status(s); status == "unlocked" || status == "busy" {
		payload, e := json.Marshal(input)
		if e != nil {
			return e
		}
		program := "import base64,json\nargs=json.loads(base64.b64decode('" + base64.StdEncoding.EncodeToString(payload) + "'))\n" + nginxHelper + "\n" + script
		deadline, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		out, err = svc.Administrator.Run(deadline, s, []byte(program), nil)
	} else {
		out, err = svc.Remote(ctx, s, run, map[string]any{"script": nginxHelper + "\n" + script, "payload": input})
	}
	if err != nil {
		return err
	}
	if len(out) > 2<<20 || json.Unmarshal(out, result) != nil {
		return errors.New("Invalid operation response")
	}
	return nil
}

//go:embed remote/mysql.py
var mysqlHelper string

//go:embed remote/nginx.py
var nginxHelper string
