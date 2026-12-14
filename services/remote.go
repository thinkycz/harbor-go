package services

import (
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"os"
	"time"

	"app/models"
)

//go:embed discovery.sh
var discovery string

type Remote func(context.Context, models.Server, string, any) ([]byte, error)

// Scripts and their input travel over stdin, never through shell interpolation.
func runPython(ctx context.Context, server models.Server, script string, input any) ([]byte, error) {
	payload, err := json.Marshal(input)
	if err != nil {
		return nil, err
	}
	source := "import base64,json\nargs=json.loads(base64.b64decode('" + base64.StdEncoding.EncodeToString(payload) + "'))\n" + script
	c := Connection{Host: server.Host, Username: server.RemoteUser, Port: server.Port, KeyPath: server.KeyPath}
	command := "/usr/bin/python3 -IB -"
	if flags, ok := input.(map[string]bool); ok {
		if _, scan := flags["healthOnly"]; scan {
			command = discovery
		}
	}
	if command != discovery && !ManagementOS(server.OS) && !Laboratory() {
		return nil, errors.New("Discovery only. Managed operations require Ubuntu or Debian.")
	}
	return runSSH(ctx, c, os.Getenv("HARBOR_SSH_CONFIG"), command, source, 90*time.Second)
}
