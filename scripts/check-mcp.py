"""Call the complete packaged MCP catalog in the disposable desktop fixture."""
import json
import os
import sqlite3
import subprocess
import sys
import tempfile
from pathlib import Path

profile = Path(os.environ["HARBOR_DATA_DIR"])
if not __debug__ or os.environ.get("HARBOR_MODE") != "lab":
    raise SystemExit("Use the disposable desktop fixture with assertions enabled")
assert profile.parent.name.startswith("harbor-check.") and profile.name == "profile"
assert (profile / ".harbor-lab").read_text() == "lab-v1"
binary, server = sys.argv[1], int(sys.argv[2])
assert binary == "dist/Harbor Dev.app/Contents/Resources/harbor-dev"


def exchange(messages):
    data = b"".join(json.dumps(dict(m, id=i, jsonrpc="2.0")).encode()+b"\n" for i,m in enumerate(messages,1))
    raw = subprocess.check_output([binary,"mcp"],input=data, timeout=60)
    replies = [json.loads(line) for line in raw.splitlines()]
    assert [r["id"] for r in replies] == list(range(1,len(messages)+1))
    return [r["result"] for r in replies]


def call(name,args):
    return dict(method="tools/call",params=dict(name=name,arguments=args))


init = dict(method="initialize",params=dict(protocolVersion="2025-06-18"))
_, catalog, servers, projects, operations = exchange([init,dict(method="tools/list"),call("list_servers",{}),
    call("list_projects",dict(serverId=server)),call("list_operations",dict(serverId=server))])
assert any(s["id"]==server and s["name"]=="Password fixture" for s in servers["structuredContent"]["servers"])
sites = projects["structuredContent"]["projects"]
assert not sites, "The password fixture must have no mapped projects"
with sqlite3.connect(profile / "harbor.sqlite") as db:
    project = db.execute("""INSERT INTO projects(server_id,name,root,owner,kind,domain,repo,branch,links,settings,created_at,updated_at)
        VALUES(?,'Lab site','/srv/demo','harborprompt','Static site','app.test','git@example.test:lab/site.git','main','{}','{}',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)""",(server,)).lastrowid
    db.commit()
op = operations["structuredContent"]["operations"][0]["operationId"]
connection = dict(name="Lab",host="harbor-lab-password",username="harborprompt",port=22,environment="development")
configs = dict(plan_preferences_update=dict(username="",folder="html",php="8.4",port="",incidentNotifications=False),
    plan_monitoring_update=dict(mode="local",routes={"https://app.test/":302},services=[],workers=[],renewals=[],
                                schedulers={},diskWarning=85,diskCritical=95,memoryWarning=90,observationEnabled=False),
    plan_resource_change=dict(kind="nginx",action="test",name="app.test"),plan_batch_adoption=[],plan_update_project={})
values = dict(serverId=server,projectId=project,operationId=op,capability="plan_ssh_command",
    task="audit",state="review",count=7,build="",migrate="",post="",domain="app.test",snapshot="absent",
    service="mailpit",action="status",fix="test_renewal",software="php8.3",command="pwd",purpose="Inspect lab directory",
    timeoutSeconds=5,elevated=False,ticket="invented",liveRevision="a"*40,candidateRevision="b"*40)
tools = sorted(catalog["tools"],key=lambda t:t["name"])
assert len(tools)==len({t["name"] for t in tools})==81
(profile/"Developer").mkdir(exist_ok=True)
with tempfile.TemporaryDirectory(dir=profile/"Developer") as directory:
    root = Path(directory)
    (root/"index.html").write_text("Harbor fixture")
    subprocess.run(["git","init","-b","main","-q",directory],check=True)
    subprocess.run(["git","-C",directory,"remote","add","origin","git@example.test:lab/site.git"],check=True)
    subprocess.run(["git","-C",directory,"add","index.html"],check=True)
    subprocess.run(["git","-C",directory,"-c","user.name=Lab","-c","user.email=lab@example.test","commit","-qm","fixture"],check=True)
    messages=[init]
    for tool in tools:
        name=tool["name"]
        values.update(path="/tmp" if name=="plan_ssh_command" else directory,
                      configuration=json.dumps(configs.get(name,connection)))
        args = {k:values[k] for k in tool["inputSchema"]["required"]}
        if name=="get_operation_events":
            args["operationId"]=op
        messages.append(call(name,args))
    try:
        replies=exchange(messages)[1:]
    finally:
        with sqlite3.connect(profile / "harbor.sqlite") as db:
            db.execute("DELETE FROM projects WHERE id=? AND server_id=? AND name='Lab site'",(project,server))
required=set("get_attention_items get_recovery_coverage get_maintenance_recommendations diagnose_incident get_verification_progress plan_recovery_verification get_operational_health get_independence_report get_certificate_renewal_report get_recovery_report get_observation_status list_capabilities describe_capability list_servers list_projects list_operations list_active_operations get_operation_events detect_project match_project check_project_compatibility get_schedule_policy get_deployment_history get_deployment_script get_recovery_status inspect_project plan_script_update plan_update_server list_admin_actions get_server_health get_preferences get_operation get_logs get_monitoring_config get_monitoring_history get_diagnostics get_handover_report get_handover_blockers list_issues refresh_inventory plan_ssh_command plan_preferences_update plan_resource_change plan_admin_action plan_backup_retention run_monitoring_check".split())
assert len(tools)==len(replies)
for tool,result in zip(tools,replies):
    name=tool["name"]
    body=result["structuredContent"]
    assert isinstance(body,dict) and body and json.loads(result["content"][0]["text"])==body,name
    if result["isError"]:
        assert body["status"]=="blocked" and body["nextAction"] and body["code"] and body["tool"]==name and name not in required,name
    if name in ("execute_approved_operation","get_command_result","cancel_operation","plan_acknowledge_command"):
        assert result["isError"],name
    if name=="list_capabilities":
        assert {t["name"] for t in body["capabilities"]}=={t["name"] for t in tools}
    if name=="plan_ssh_command":
        assert body["ticket"] and "pwd" in body["summary"]
    if body.get("ticket"):
        assert body["status"]=="requires_approval" and body["summary"] and body["expires"],name
    outcome="blocked" if result["isError"] else "proposal" if body.get("ticket") else "response"
    print("MCP",name,outcome)
print("PASS: packaged MCP catalog",len(tools))
