package main

import (
	"app/models"
	"app/services"
	"app/tests"
	"bytes"
	"encoding/binary"
	"testing"
)

func TestInitialTrustBeforeStartupScan(t *testing.T) {
	ctx := tests.New(t).Context()
	admin := services.From(ctx).Administrator
	defer admin.Lock()
	first := models.Server{Host: "first.test", RemoteUser: "fixture"}
	second := models.Server{Host: "second.test", RemoteUser: "fixture"}
	var pipe bytes.Buffer
	for i, server := range []models.Server{first, second} {
		pipe.Write(bytes.Repeat([]byte{255}, 8))
		pipe.Write(binary.BigEndian.AppendUint32(nil, 65))
		pipe.WriteByte(byte(i + 1))
		pipe.WriteString(services.SessionScope(server))
	}
	pipe.WriteString("next frame")
	if err := initialTrust(ctx, &pipe, 2); err != nil {
		t.Fatal(err)
	}
	if admin.Trust(first) != "trusted" || admin.Trust(second) != "paused" || pipe.String() != "next frame" {
		t.Fatal("startup must restore exactly the declared grants before scanning")
	}
	if err := initialTrust(ctx, &pipe, 1); err == nil {
		t.Fatal("accepted a truncated frame")
	}
}
