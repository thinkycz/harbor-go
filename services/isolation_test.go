package services

import (
	"app/models"
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"
)

func TestAccountReceiptCannotSubstituteProjectOrCarrySecrets(t *testing.T) {
	p := models.Project{Root: "/home/site/example"}
	key := fmt.Sprintf("hb_%x", sha256.Sum256([]byte(p.Root+"\npilot_one")))[:19]
	raw := "HARBOR_DB_1 pilot_one " + key + " verified " + strings.Repeat("a", 64)
	review, err := databaseResult(p, "db-verify", raw)
	if err != nil || review.Runtime != key || review.Migration != key+"_ddl" {
		t.Fatal(review, err)
	}
	for _, bad := range []string{raw + " extra", strings.Replace(raw, "pilot_one", "other", 1), strings.Replace(raw, "verified", "staged", 1), "", strings.Replace(raw, "pilot_one", "x;bad", 1)} {
		if _, err := databaseResult(p, "db-verify", bad); err == nil {
			t.Fatal("accepted invalid report")
		}
	}
}

func TestGroupRetainsOnlyConfirmedReceipts(t *testing.T) {
	targets := []DatabaseTarget{{Project: models.Project{Root: "/home/site/one"}, Schema: "first"}, {Project: models.Project{Root: "/home/site/two"}, Schema: "second"}}
	var lines []string
	for _, target := range targets {
		key := fmt.Sprintf("hb_%x", sha256.Sum256([]byte(target.Project.Root+"\n"+target.Schema)))[:19]
		lines = append(lines, "HARBOR_DB_1 "+target.Schema+" "+key+" verified "+strings.Repeat("a", 64)+"\r")
	}
	complete, err := databaseReceipts(targets, "db-isolate", strings.Join(lines, ""), nil)
	if err != nil || len(complete) != 2 {
		t.Fatal(err)
	}
	for i, line := range lines {
		records, err := databaseReceipts(targets, "db-isolate", line, fmt.Errorf("interrupted"))
		if err == nil || len(records) != 1-i {
			t.Fatal("incorrect partial receipt handling")
		}
	}
}
