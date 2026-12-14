//go:build packaged

package main

import (
	"embed"
	"os"
)

//go:embed all:public/build public/favicon.ico
var assets embed.FS

func assetDirectory() (string, func(), error) {
	dir, err := os.MkdirTemp("", "harbor-assets-")
	if err != nil {
		return "", nil, err
	}
	cleanup := func() { os.RemoveAll(dir) }
	if err := os.CopyFS(dir, assets); err != nil {
		cleanup()
		return "", nil, err
	}
	return dir, cleanup, nil
}
