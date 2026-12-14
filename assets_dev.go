//go:build !packaged

package main

import "os"

func assetDirectory() (string, func(), error) {
	dir, err := os.Getwd()
	return dir, func() {}, err
}
