def reload_nginx(run):
    import subprocess
    import time
    from pathlib import Path

    def accepting_workers():
        master = subprocess.check_output(
            ["systemctl", "show", "-P", "MainPID", "nginx"], text=True, timeout=3
        ).strip()
        if not master.isdigit() or master == "0":
            raise RuntimeError("nginx master unavailable")
        children = Path("/proc", master, "task", master, "children").read_text().split()
        accepting = set()
        for pid in children:
            try:
                title = Path("/proc", pid, "cmdline").read_bytes().split(b"\0", 1)[0].strip()
            except (FileNotFoundError, ProcessLookupError):
                continue
            if title == b"nginx: worker process":
                accepting.add(pid)
        return accepting

    # ExecReload sends a signal. Old workers may still answer the next health request.
    previous = accepting_workers()
    if not previous:
        raise RuntimeError("Cannot verify nginx workers")
    run("systemctl", "reload", "nginx")
    deadline = time.monotonic() + 8
    while time.monotonic() < deadline:
        time.sleep(0.1)
        current = accepting_workers()
        if current and current.isdisjoint(previous):
            return
    raise RuntimeError("nginx worker transition not confirmed")
