package ops

import "embed"

//go:embed database.py database_owner.py ubuntu_security.py ubuntu_patches.py admin.py forge_retirement.py continuity.py install.py control.py harbor-monitor.service harbor-monitor.timer
var Assets embed.FS

//go:embed proof.py
var RenewalProof string

//go:embed retention.py
var Retention string

//go:embed migrations.py
var Migrations string

//go:embed renew.py
var RenewalHook string

//go:embed enroll.py
var Enrollment string
