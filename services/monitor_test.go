package services

import (
	"bytes"
	"encoding/base64"
	"strings"
	"testing"
)

func TestAuditOnlyAcceptsStructuredChecks(t *testing.T) {
	var tty bytes.Buffer
	out := auditOutput{terminal: &tty}
	for _, example := range []struct {
		data  string
		valid bool
	}{
		{`[{"name":"Root crontab","detail":"Empty"}]`, true},
		{`[{"name":"Unknown","detail":"active"}]`, false},
		{`[{"name":"Root crontab","detail":"not a status"}]`, false},
	} {
		out.data.Reset()
		raw := "prompt\r\n\x1e" + auditPrefix + base64.StdEncoding.EncodeToString([]byte(example.data)) + "\r\n"
		for _, b := range []byte(raw) {
			if _, err := out.Write([]byte{b}); err != nil {
				t.Fatal(err)
			}
		}
		_, err := out.checks()
		if (err == nil) != example.valid {
			t.Fatal(err)
		}
	}
	if strings.Contains(tty.String(), auditPrefix) {
		t.Fatal("machine data displayed")
	}
}
func TestLocalMonitorBundleCannotInstallArbitraryUnits(t *testing.T) {
	config := `{"mode":"local","routes":{"https://demo.test/":200},"services":["nginx.service"],"memoryWarning":90,"diskWarning":80,"diskCritical":95}`
	if _, err := monitorBundle([]byte(config)); err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{"-x.service", "nginx.service; id", "nginx.service/../foo.service"} {
		if _, err := monitorBundle([]byte(strings.ReplaceAll(config, "nginx.service", value))); err == nil {
			t.Fatal("unsafe unit")
		}
	}
}
