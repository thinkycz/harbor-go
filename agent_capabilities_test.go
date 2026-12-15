package main

import (
	"app/actions"
	"app/models"
	"app/services"
	"app/tests"
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
)

func TestOperationalRouteCoverage(t *testing.T) {
	doc, err := os.ReadFile("docs/agent-capabilities.md")
	if err != nil {
		t.Fatal(err)
	}
	matrix := map[string]bool{}
	for _, line := range strings.Split(string(doc), "\n") {
		fields := strings.Split(line, "|")
		if len(fields) != 5 {
			continue
		}
		switch strings.TrimSpace(fields[1]) {
		case "Verified", "Partial", "Blocked":
		default:
			continue
		}
		for _, tool := range strings.Split(strings.TrimSpace(fields[2]), ", ") {
			if _, registered := toolsList[tool]; !registered || matrix[tool] {
				t.Errorf("unknown or duplicate verification entry %s", tool)
			}
			matrix[tool] = true
		}
	}
	for tool := range toolsList {
		if !matrix[tool] {
			t.Errorf("record a verification result for %s", tool)
		}
		if !regexp.MustCompile(`\b` + regexp.QuoteMeta(tool) + `\b`).Match(doc) {
			t.Errorf("document %s in the agent capability map", tool)
		}
	}
	mapped := map[string]string{
		"production.Store":     "plan_launch",
		"commandreviews.Store": "plan_acknowledge_command", "backups.Check": "plan_recovery_verification", "setup.Store": "plan_software_install", "setup.Server": "plan_server_provision", "setup.Service": "plan_service_action",
		"activity.Cancel": "cancel_operation", "activity.Result": "get_operation_events",
		"provisions.Detect": "detect_project", "provisions.Postgres": "plan_provision",
		"adminplans.Execute": "execute_approved_operation", "adminplans.Store": "plan_admin_action",
		"scriptversions.Store": "plan_script_update", "deploymentpreviews.Store": "preview_deployment",
		"settings.Store": "plan_preferences_update", "servers.Store": "plan_add_server", "servers.Update": "plan_update_server", "connectiontests.Store": "test_connection",
		"monitoring.Compare": "compare_monitoring_config", "monitoring.Store": "plan_monitoring_update", "backups.Update": "plan_backup_retention", "restores.Store": "plan_restore_backup", "backups.Store": "plan_backup",
		"scans.Store": "refresh_inventory", "health.Store": "refresh_inventory", "schedulepolicies.Store": "plan_schedule_update", "deletions.Store": "plan_retire_project",
		"projects.Destroy": "plan_remove_mapping", "projectadoptions.StoreBatch": "plan_batch_adoption", "projectadoptions.Store": "plan_batch_adoption", "projectadoptions.Update": "plan_update_project",
		"deployments.Quick": "plan_deployment", "deployments.Store": "plan_deployment", "rollbacks.Store": "plan_rollback", "resourcechanges.Store": "plan_resource_change", "provisions.Store": "plan_provision",
	}
	personal := map[string]string{"settings.Connect": "The Mac owner connects the MCP client.", "readiness.Store": "Only the operator can attest to manual evidence."}
	src, e := os.ReadFile("routes/web.go")
	if e != nil {
		t.Fatal(e)
	}
	routes := regexp.MustCompile(`route\.(?:Post|Put|Delete|Patch)\("[^"]+",\s*([\w.]+)`).FindAllStringSubmatch(string(src), -1)
	if len(routes) < 35 {
		t.Fatal("route discovery incomplete")
	}
	for _, route := range routes {
		if _, ok := toolsList[mapped[route[1]]]; !ok && personal[route[1]] == "" {
			t.Errorf("%s needs an MCP tool or human-only explanation", route[1])
		}
	}
}

func TestAgentCapabilityProtocol(t *testing.T) {
	c := tests.New(t)
	server, client := net.Pipe()
	defer client.Close()
	client.SetDeadline(time.Now().Add(5 * time.Second))
	go serveAgent(c.Context(), server, "fixture")
	fmt.Fprintln(client, "fixture")
	reader := bufio.NewReader(client)
	for _, method := range []string{"tools/list", "tools/call"} {
		fmt.Fprintf(client, "{\"id\":1,\"method\":%q,\"params\":{\"name\":\"list_capabilities\"}}\n", method)
		data, e := reader.ReadBytes('\n')
		if e != nil {
			t.Fatal(e)
		}
		var reply struct {
			Result struct {
				Tools             []object
				StructuredContent struct{ Capabilities []object }
			}
		}
		if json.Unmarshal(data, &reply) != nil {
			t.Fatal("invalid reply")
		}
		rows := reply.Result.Tools
		if method == "tools/call" {
			rows = reply.Result.StructuredContent.Capabilities
		}
		if len(rows) != len(toolsList) {
			t.Fatal(method, len(rows))
		}
		for _, tool := range rows {
			if tool["inputSchema"] == nil || tool["description"] == "" {
				t.Fatal(tool)
			}
		}
	}
}

func TestCommandTicketAndScope(t *testing.T) {
	c := tests.New(t)
	ctx := c.Context()
	s := models.Server{Name: "fixture", Host: "fixture.test", RemoteUser: "forge", CheckedAt: date.Now(ctx)}
	if err := model.Create(ctx, &s); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HARBOR_DESKTOP", "0")
	services.From(ctx).Remote = func(context.Context, models.Server, string, any) ([]byte, error) {
		t.Fatal("unexpected SSH")
		return nil, nil
	}
	args := toolArgs{Server: s.ID, Command: "pwd", Path: "/srv", Purpose: "Check working directory", Timeout: 5}
	for _, bad := range []string{"", "pwd\nother", "pwd\u202e"} {
		invalid := args
		invalid.Command = bad
		if _, e := callAgent(ctx, "plan_ssh_command", invalid); e == nil {
			t.Fatal(bad)
		}
	}
	plan, e := callAgent(ctx, "plan_ssh_command", args)
	if e != nil {
		t.Fatal(e)
	}
	ticket := plan["ticket"].(string)
	raw, _ := proposals.Load(ticket)
	q := raw.(proposal)
	if !strings.Contains(q.Summary, "pwd") || !strings.Contains(q.Summary, "/srv") {
		t.Fatal(q.Summary)
	}
	changed := args
	changed.Elevated = true
	if q.Scope == models.PlanDigest(s, models.Project{}, []any{q.Tool, changed}) {
		t.Fatal("identity not bound")
	}
	if _, e = executeAgent(ctx, ticket); e == nil {
		t.Fatal("ran without approval")
	}
	if _, e = executeAgent(ctx, ticket); e == nil || !strings.Contains(e.Error(), "used") {
		t.Fatal(e)
	}
	q.Expires = time.Now().Add(-time.Second)
	proposals.Store(ticket, q)
	if _, e = executeAgent(ctx, ticket); e == nil {
		t.Fatal("expired ticket accepted")
	}
}

// Exercise only the fixed pwd fixture on the isolated acceptance guest.
func checkDisposableCommand(t *testing.T, ctx context.Context, s models.Server, elevated, denyElevation, loseResult bool) {
	t.Helper()
	if os.Getenv("HARBOR_SETUP_LAB") != "1" || s.Host != "lima-harbor-bootstrap" {
		t.Fatal("requires disposable guest")
	}
	client, server := net.Pipe()
	defer client.Close()
	client.SetDeadline(time.Now().Add(45 * time.Second))
	go serveAgent(ctx, server, "fixture")
	fmt.Fprintln(client, "fixture")
	enc, dec := json.NewEncoder(client), json.NewDecoder(client)
	call := func(name string, args object) object {
		t.Helper()
		if e := enc.Encode(object{"id": 1, "method": "tools/call", "params": object{"name": name, "arguments": args}}); e != nil {
			t.Fatal(e)
		}
		var res struct {
			Result struct {
				StructuredContent object
				IsError           bool
			}
		}
		wantError := denyElevation && name == "execute_approved_operation"
		if e := dec.Decode(&res); e != nil || res.Result.IsError != wantError {
			t.Fatal(name, e, res.Result.StructuredContent)
		}
		return res.Result.StructuredContent
	}
	args := object{"serverId": s.ID, "command": "pwd", "path": "/tmp", "purpose": "Verify disposable directory", "timeoutSeconds": 5, "elevated": elevated}
	plan := call("plan_ssh_command", args)
	summary := plan["summary"].(string)
	if !strings.Contains(summary, "\npwd\n") || !strings.Contains(summary, "/tmp") {
		t.Fatal("wrong preview")
	}
	r, w, e := os.Pipe()
	if e != nil {
		t.Fatal(e)
	}
	original := os.Stdout
	os.Stdout = w
	defer func() { os.Stdout = original; w.Close(); r.Close() }()
	prompts := make(chan int, 1)
	go func() {
		scan := bufio.NewScanner(r)
		n := 0
		for scan.Scan() {
			raw, ok := strings.CutPrefix(scan.Text(), "HARBOR_DIALOG ")
			if !ok {
				continue
			}
			var req map[string]string
			if json.Unmarshal([]byte(raw), &req) != nil {
				return
			}
			n++
			valid := req["kind"] == "approve" && (req["body"] == summary || strings.HasSuffix(req["body"], `"/tmp\n"`))
			if !valid || denyElevation && n == 2 {
				services.Reply(req["key"], nil)
				break
			}
			services.Reply(req["key"], []byte("APPLY"))
		}
		prompts <- n
	}()
	remote := services.From(ctx).Remote
	launches := 0
	completed := false
	if loseResult {
		services.From(ctx).Remote = func(ctx context.Context, s models.Server, program string, input any) ([]byte, error) {
			launches++
			raw, err := remote(ctx, s, program, input)
			if err != nil || !strings.Contains(string(raw), "/tmp") {
				return raw, err
			}
			completed = true
			return nil, context.DeadlineExceeded
		}
		defer func() { services.From(ctx).Remote = remote }()
	}
	result := call("execute_approved_operation", object{"ticket": plan["ticket"]})
	w.Close()
	os.Stdout = original
	if loseResult {
		if n := <-prompts; n != 1 || result["status"] != "unknown" || !completed || launches != 1 {
			t.Fatal(n, result, launches)
		}
		opID := int64(result["operationId"].(float64))
		if _, err := executeAgent(ctx, plan["ticket"].(string)); err == nil {
			t.Fatal("replayed after lost response")
		}
		if err := actions.Startup(ctx); err != nil {
			t.Fatal(err)
		}
		stored := call("get_command_result", object{"operationId": opID})
		if stored["status"] != "unknown" || stored["output"] != nil || launches != 1 {
			t.Fatal(stored, launches)
		}
		review := call("plan_acknowledge_command", object{"operationId": opID, "serverId": s.ID})
		if review["status"] != "requires_approval" {
			t.Fatal(review)
		}
		t.Log("verified single execution after SSH acknowledgement loss and startup recovery")
		return
	}
	if denyElevation {
		if n := <-prompts; n != 2 || result["status"] != "blocked" {
			t.Fatal(n, result)
		}
		if exists, e := model.Query[models.Operation]().WhereEq("server_id", s.ID).WhereEq("kind", "Custom SSH").Exists(ctx); e != nil || exists {
			t.Fatal("unexpected execution after rejected elevation", e)
		}
		t.Log("verified denial of second approval prevents command execution")
		return
	}
	expected := 2
	if elevated {
		expected++
	}
	if n := <-prompts; n != expected || result["status"] != "success" || result["output"] != "/tmp\n" {
		t.Fatal(n, result)
	}
	stored := call("get_command_result", object{"operationId": result["operationId"]})
	if stored["status"] != "success" || stored["output"] != nil {
		t.Fatal(stored)
	}
	t.Log("verified MCP custom SSH, administrator =", elevated)
}

func TestAgentRedirectProtocol(t *testing.T) {
	c := tests.New(t)
	ctx := c.Context()
	now := date.Now(ctx)
	s := models.Server{Name: "fixture", Host: "fixture.test", RemoteUser: "forge", CheckedAt: now}
	if e := model.Create(ctx, &s); e != nil {
		t.Fatal(e)
	}
	const url = "https://demo.test/account"
	row := models.Observation{ServerID: s.ID, Kind: "monitoring", CheckedAt: &now, Items: db.NewJSON([]models.Resource{
		{"name": "Monitor", "state": "Degraded", "history": "[[1,10,20,1]]"},
		{"url": url, "review": "redirect", "observedStatus": "302", "expectedStatus": "200"},
		{"name": "Incident 1", "detail": "other.test HTTP 500, expected 200", "severity": "critical"},
	})}
	if e := model.Create(ctx, &row); e != nil {
		t.Fatal(e)
	}
	server, client := net.Pipe()
	defer client.Close()
	client.SetDeadline(time.Now().Add(5 * time.Second))
	go serveAgent(ctx, server, "fixture")
	fmt.Fprintln(client, "fixture")
	reader := bufio.NewReader(client)
	for _, name := range []string{"get_monitoring_config", "get_monitoring_history"} {
		fmt.Fprintf(client, `{"id":2,"method":"tools/call","params":{"name":%q,"arguments":{"serverId":%d}}}`+"\n", name, s.ID)
		data, e := reader.ReadBytes('\n')
		if e != nil {
			t.Fatal(e)
		}
		var reply struct {
			Result struct {
				StructuredContent struct{ Confirmations, Issues []object }
			}
		}
		if json.Unmarshal(data, &reply) != nil {
			t.Fatal("invalid reply")
		}
		response := reply.Result.StructuredContent
		if len(response.Confirmations) != 1 {
			t.Fatal(string(data))
		}
		check := response.Confirmations[0]
		if check["resource"] != url || check["observedStatus"] != float64(302) || check["expectedStatus"] != float64(200) || check["status"] != "needs_confirmation" {
			t.Fatal(check)
		}
		found := false
		for _, issue := range response.Issues {
			found = found || issue["severity"] == "critical"
		}
		if !found {
			t.Fatal(response.Issues)
		}
		if strings.Contains(string(data), "[[1,10,20,1]]") != (name == "get_monitoring_history") {
			t.Fatal("unexpected history scope")
		}
	}
}

func TestAgentRejectsImplicitOrChangedArguments(t *testing.T) {
	for name, input := range map[string]string{
		"plan_ssh_command":           `{"serverId":1,"command":"pwd","path":"/","purpose":"Check","timeoutSeconds":5}`,
		"plan_backup_retention":      `{"serverId":1,"count":null}`,
		"execute_approved_operation": `{"ticket":"demo","command":"changed"}`,
	} {
		if _, err := parseToolArguments(name, json.RawMessage(input)); err == nil {
			t.Fatal(name)
		}
	}
}

func TestProductionProvisionProtocol(t *testing.T) {
	args, err := parseToolArguments("plan_provision", json.RawMessage(`{"serverId":1,"path":"/tmp/site","domain":"example.test","php":"8.3","profile":"laravel-production-v1"}`))
	if err != nil || args.PHP != "8.3" || args.Profile != actions.ProductionProfile {
		t.Fatal(args, err)
	}
	for _, name := range []string{"plan_launch", "plan_open_preview", "plan_restrict_access", "plan_project_configuration", "get_project_configuration_status", "get_launch_readiness"} {
		if _, err := parseToolArguments(name, json.RawMessage(`{"projectId":1,"password":"never"}`)); err == nil {
			t.Fatal(name)
		}
		if _, err := parseToolArguments(name, json.RawMessage(`{"projectId":1}`)); err != nil {
			t.Fatal(name, err)
		}
	}
	out := compatibilityResponse(args, actions.Detection{Spec: models.Plan{PHP: "8.3"}, Compatibility: []actions.Requirement{
		{Name: "php8.3", State: "missing", Install: "start-php8.3-fpm"},
		{Name: "ext-gd", State: "missing", Install: "php8.3-gd"},
	}})
	steps := out["blockers"].([]object)
	if steps[0]["tool"] != "plan_runtime_action" || steps[1]["tool"] != "plan_software_install" || out["resume"].(object)["arguments"].(object)["profile"] != actions.ProductionProfile {
		t.Fatal(out)
	}
}

func TestDesktopAndAgentProductionSelection(t *testing.T) {
	c := tests.New(t)
	ctx := c.Context()
	home := t.TempDir()
	t.Setenv("HOME", home)
	root := home + "/Developer/billing"
	for path, body := range map[string]string{
		".git/config": "[remote \"origin\"]\n url = https://github.com/example/billing.git\n", ".git/HEAD": "ref: refs/heads/main", ".git/refs/heads/main": strings.Repeat("a", 40),
		"artisan": "php", "composer.json": `{"require":{"laravel/framework":"*","php":"^8.3"}}`, "composer.lock": `{"packages":[{"require":{"ext-soap":"*"}}]}`,
		"package.json": "{}", "package-lock.json": "{}", "bootstrap/app.php": "health: '/up'", ".env.example": "MAIL_PASSWORD=not-for-clients",
	} {
		path = root + "/" + path
		if err := os.MkdirAll(path[:strings.LastIndex(path, "/")], 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	now := date.Now(ctx)
	s := models.Server{Name: "fixture", CheckedAt: now, OS: "Ubuntu 26.04.1 LTS"}
	if err := model.Create(ctx, &s); err != nil {
		t.Fatal(err)
	}
	row := models.Observation{ServerID: s.ID, Kind: "runtimes", CheckedAt: &now, Items: db.NewJSON([]models.Resource{
		{"name": "php8.5", "state": "Installed", "version": "8.5.12", "service": "inactive", "fpm": "no"},
		{"name": "php8.4", "state": "Installed", "version": "8.4.28", "service": "active", "fpm": "yes"},
		{"name": "php8.3", "state": "Missing", "available": "8.3.37"},
		{"name": "composer", "state": "Installed", "version": "2.8.0"}, {"name": "node", "state": "Installed", "version": "24.22.1"},
		{"name": "npm", "state": "Installed"}, {"name": "mysql", "state": "Installed", "version": "8.4.11", "service": "active"},
		{"name": "redis-server", "state": "Installed"}, {"name": "nginx", "state": "Installed"}, {"name": "certbot", "state": "Installed"},
	})}
	if err := model.Create(ctx, &row); err != nil {
		t.Fatal(err)
	}
	c.PostJSON("/servers/1/detect", object{"path": root, "profile": actions.ProductionProfile, "php": "8.3", "environment": "production"}).AssertOK().AssertSee("php8.3-soap").AssertSee("php8.3-gd").AssertDontSee("not-for-clients")
	params := toolArgs{Server: s.ID, Path: root, Profile: actions.ProductionProfile, PHP: "8.3", Environment: "production", Domain: "invoice.test"}
	for _, tool := range []string{"check_project_compatibility", "plan_provision"} {
		out, err := callAgent(ctx, tool, params)
		if err != nil || out["status"] != "requires_configuration" || out["ticket"] != nil {
			t.Fatal(out, err)
		}
		spec := out["detection"].(actions.Detection).Spec
		if spec.Health != "/up" || spec.PHP != "8.3" || !spec.Database || spec.Workers != 1 || !spec.Scheduler {
			t.Fatal(spec)
		}
	}
}
