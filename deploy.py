#!/usr/bin/env python3
"""Build, verify, and deploy IrengRouter on its production host."""

import argparse
import base64
from contextlib import closing
import ctypes
import datetime
import fcntl
import hashlib
import json
import os
from pathlib import Path
import pwd
import re
import shutil
import signal
import socket
import sqlite3
import subprocess
import sys
import tempfile
import time
import urllib.request


ROOT = Path(__file__).resolve().parent
SERVICE = "irengrouter-go.service"
HOST = "router.irengcloud.com"
INSTALL_PATH = Path("/usr/local/libexec/irengrouter-go")
STATE = Path.home() / ".local/state/irengrouter-deploy"


def run(*args, **options):
    return subprocess.run(args, check=True, **options)


def copy_database(source, destination):
    with closing(sqlite3.connect(source.as_uri() + "?mode=ro", uri=True, timeout=10)) as current:
        with closing(sqlite3.connect(destination, timeout=10)) as copy:
            current.backup(copy)


def service_configuration():
    output = run(
        "systemctl", "show", SERVICE, "-p", "MainPID", "-p", "WorkingDirectory",
        "-p", "User", capture_output=True, text=True,
    ).stdout
    unit = dict(line.split("=", 1) for line in output.splitlines())
    if not unit.get("MainPID", "").isdigit() or unit["MainPID"] == "0":
        raise RuntimeError(f"{SERVICE} is not running")
    if unit.get("User") != pwd.getpwuid(os.geteuid()).pw_name:
        raise RuntimeError(f"Run this script as the service user ({unit['User']})")
    proc = Path("/proc") / unit["MainPID"]
    if (proc / "exe").resolve() != INSTALL_PATH:
        raise RuntimeError(f"The service binary is not {INSTALL_PATH}")
    env = dict(
        os.fsdecode(entry).split("=", 1)
        for entry in (proc / "environ").read_bytes().split(b"\0") if b"=" in entry
    )
    if env.get("IR_LEGACY_PORT") not in (None, "", "0") or not env.get("APP_KEY"):
        raise RuntimeError("Deploy requires the native Go service with its existing APP_KEY")
    cwd = Path(unit["WorkingDirectory"])
    prefix, _, raw_db = env.get("IR_DATABASE_URL", "").partition(":")
    if prefix != "sqlite" or not raw_db:
        raise RuntimeError("Expected the active IR_DATABASE_URL to point to a SQLite file")
    db = (cwd / (raw_db[2:] if raw_db.startswith("//") else raw_db)).resolve(strict=True)
    assets = (cwd / env.get("IR_WEB_DIST", "web/dist")).resolve(strict=True)
    if not db.is_file() or not (assets / "index.html").is_file():
        raise RuntimeError("The active database or dashboard assets are missing")
    port = int(env.get("SERVER_PORT", "20132"))
    return env, cwd, db, assets, f"http://127.0.0.1:{port}"


def read(url, host=None):
    request = urllib.request.Request(url, headers={"Host": host} if host else {})
    with urllib.request.urlopen(request, timeout=5) as response:
        return response.read()


def dashboard_asset(directory):
    html = (directory / "index.html").read_bytes()
    asset = re.search(rb'<script[^>]+src="(/assets/[^"\s]+\.js)"', html)
    if asset is None:
        raise RuntimeError("The dashboard build has no JavaScript entry point")
    path = asset[1].decode()
    digest = hashlib.sha256((directory / path.lstrip("/")).read_bytes()).digest()
    return path, digest


def verify(base, assets, host=None):
    path, expected = assets
    for attempt in range(20):
        stamp = str(time.time_ns())
        try:
            if not json.loads(read(f"{base}/api/health?deploy={stamp}", host))["ok"]:
                raise ValueError("Gateway reported an unhealthy status")
            if path.encode() not in read(f"{base}/dashboard?deploy={stamp}", host):
                raise ValueError("The dashboard references a different build")
            if hashlib.sha256(read(f"{base}{path}?deploy={stamp}", host)).digest() != expected:
                raise ValueError("The dashboard JavaScript differs from the staged build")
            if "authenticated" not in json.loads(read(f"{base}/api/auth/status?deploy={stamp}", host)):
                raise ValueError("Dashboard authentication status is unavailable")
            return
        except (ValueError, KeyError, OSError) as error:
            if attempt == 19:
                raise RuntimeError(f"Smoke test failed at {base}: {error}") from error
            time.sleep(0.5)


def rehearsal(binary, work, database, assets, migrate):
    with socket.socket() as listener:
        listener.bind(("127.0.0.1", 0))
        port = listener.getsockname()[1]
    url = f"http://127.0.0.1:{port}"
    env = {
        "APP_ENV": "local", "APP_URL": url,
        "APP_KEY": "base64:" + base64.b64encode(os.urandom(32)).decode(),
        "SERVER_HOST": "127.0.0.1", "SERVER_PORT": str(port),
        "IR_DATABASE_URL": f"sqlite:{database}", "IR_WEB_DIST": str(assets),
    }
    if migrate:
        run(binary, "migrate", "--force", cwd=work, env=env)
    with (work / "rehearsal.log").open("ab") as log:
        server = subprocess.Popen([binary], cwd=work, env=env, stdout=log, stderr=log)
        try:
            verify(url, dashboard_asset(assets))
        finally:
            server.terminate()
            try:
                server.wait(timeout=5)
            except subprocess.TimeoutExpired:
                server.kill()
                server.wait()


def exchange_directories(a, b):
    # Linux renameat2 exchanges both paths atomically, so open clients always have an asset directory.
    rename = ctypes.CDLL(None, use_errno=True).renameat2
    rename.argtypes = [ctypes.c_int, ctypes.c_char_p, ctypes.c_int, ctypes.c_char_p, ctypes.c_uint]
    rename.restype = ctypes.c_int
    if rename(-100, os.fsencode(a), -100, os.fsencode(b), 2) != 0:
        errno = ctypes.get_errno()
        raise OSError(errno, os.strerror(errno))


def install_binary(source):
    temporary = INSTALL_PATH.with_name(f".{INSTALL_PATH.name}.{os.getpid()}")
    run("sudo", "-n", "install", "-m", "755", source, temporary)
    run("sudo", "-n", "mv", "-T", temporary, INSTALL_PATH)


def deploy(binary, new_assets, configuration):
    env, cwd, database, assets, backend_url = configuration
    expected = dashboard_asset(new_assets)
    stamp = datetime.datetime.now(datetime.UTC).strftime("%Y%m%dT%H%M%SZ")
    backup = Path(tempfile.mkdtemp(prefix=f"release-{stamp}-", dir=STATE))
    shutil.copy2(INSTALL_PATH, backup / "irengrouter-go")
    shutil.copytree(assets, backup / "web-dist")
    local = Path(tempfile.mkdtemp(prefix=".deploy-", dir=assets.parent))
    try:
        staged_assets = local / "dist"
        shutil.copytree(new_assets, staged_assets)
        for path in (assets / "assets").iterdir():
            destination = staged_assets / "assets" / path.name
            if path.is_file() and not destination.exists():
                shutil.copy2(path, destination)
        stopped = swapped = installed = migration_started = start_attempted = False
        print(f"Backup rilis lama: {backup}", flush=True)
        try:
            run("sudo", "-n", "systemctl", "stop", SERVICE)
            stopped = True
            copy_database(database, backup / "irengrouter.sqlite")
            migration_started = True
            run(binary, "migrate", "--force", cwd=cwd, env=env)
            install_binary(binary)
            installed = True
            exchange_directories(assets, staged_assets)
            swapped = True
            start_attempted = True
            run("sudo", "-n", "systemctl", "start", SERVICE)
            verify(backend_url, expected, HOST)
            verify(f"https://{HOST}", expected)
            print("Deploy selesai. Health, dashboard, dan JavaScript publik terverifikasi.", flush=True)
        except BaseException:
            if stopped:
                print(f"Deploy gagal. Memulihkan rilis dari {backup}", file=sys.stderr, flush=True)
                run("sudo", "-n", "systemctl", "stop", SERVICE)
                if swapped:
                    exchange_directories(assets, staged_assets)
                if installed:
                    install_binary(backup / "irengrouter-go")
                if migration_started and not start_attempted:
                    copy_database(backup / "irengrouter.sqlite", database)
                run("sudo", "-n", "systemctl", "start", SERVICE)
                verify(backend_url, dashboard_asset(backup / "web-dist"), HOST)
                print("Rilis sebelumnya kembali aktif.", file=sys.stderr, flush=True)
            raise
    finally:
        shutil.rmtree(local)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--check", action="store_true", help="build dan rehearsal tanpa mengubah produksi")
    args = parser.parse_args()
    os.umask(0o077)
    STATE.mkdir(mode=0o700, parents=True, exist_ok=True)
    bun = shutil.which("bun") or str(Path.home() / ".bun/bin/bun")
    with (STATE / "lock").open("a") as lock:
        try:
            fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except BlockingIOError:
            raise RuntimeError("Deploy lain sedang berjalan") from None
        configuration = service_configuration()
        if not args.check:
            run("sudo", "-n", "true")
        with tempfile.TemporaryDirectory(prefix="build-", dir=STATE) as temp:
            work = Path(temp)
            binary, frontend = work / "irengrouter-go", work / "web"
            build_env = dict(os.environ, PATH=f"{Path(bun).parent}{os.pathsep}{os.environ['PATH']}")
            run("go", "test", "./...", cwd=ROOT)
            run("go", "build", "-trimpath", "-o", binary, ".", cwd=ROOT)
            shutil.copytree(ROOT / "web", frontend, ignore=shutil.ignore_patterns("node_modules", "dist", ".git", ".env*"))
            run(bun, "install", "--frozen-lockfile", cwd=frontend, env=build_env)
            run(bun, "run", "build", cwd=frontend, env=build_env)
            database = work / "snapshot.sqlite"
            copy_database(configuration[2], database)
            rehearsal(binary, work, database, frontend / "dist", migrate=True)
            rehearsal(INSTALL_PATH, work, database, configuration[3], migrate=False)
            print("Build, migrasi snapshot, dan smoke test kandidat serta rollback lulus.", flush=True)
            if not args.check:
                if service_configuration()[:4] != configuration[:4]:
                    raise RuntimeError("Konfigurasi produksi berubah selama proses build")
                deploy(binary, frontend / "dist", configuration)


def interrupt(_signum, _frame):
    raise KeyboardInterrupt


if __name__ == "__main__":
    signal.signal(signal.SIGTERM, interrupt)
    try:
        main()
    except (OSError, RuntimeError, subprocess.CalledProcessError, sqlite3.Error, KeyboardInterrupt) as error:
        sys.exit(f"Deploy gagal: {error}")
