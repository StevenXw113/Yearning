"""Run opt-in native execution fault scenarios against disposable test fixtures."""

from pathlib import Path
import atexit, fcntl, gzip, json, os, secrets, socket, subprocess, time, urllib.request

SCRIPTS = Path(__file__).resolve().parent
ROOT = Path(os.environ["YEARNING_EXECUTION_ROOT"]).resolve()
DORIS_ROOT = Path(os.environ["YEARNING_DORIS_VALIDATION_ROOT"]).resolve()
ROOT.mkdir(mode=0o700, exist_ok=True)
ROOT.chmod(0o700)
PROJECT = "yearning-pv003-validation"

lock = (ROOT / "validation.lock").open("a")
fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)


def run(args, text=None, check=True):
    r = subprocess.run(args, input=text, text=True, capture_output=True, timeout=180)
    if check and r.returncode:
        error = r.stderr[-500:]
        for secret in [globals().get("password", ""), globals().get("pgpassword", "")]:
            if secret:
                error = error.replace(secret, "<redacted>")
        raise RuntimeError("fixture command failed: " + " ".join(args[:3]) + ": " + error)
    return r.stdout


def mysql(query):
    return run(
        [
            "docker",
            "exec",
            "-i",
            "yearning-source-validation-mysql-1",
            "mysql",
            "--defaults-extra-file=/run/secrets/mysql-client.cnf",
            "-N",
            "-B",
        ],
        query,
    )


def write(name, text):
    p = ROOT / name
    p.write_text(text)
    p.chmod(0o600)
    return p


def wait(predicate):
    for _ in range(90):
        try:
            if predicate():
                return
        except Exception:
            pass
        time.sleep(0.5)
    raise RuntimeError("fixture readiness deadline exceeded")


def health():
    with urllib.request.urlopen("http://127.0.0.1:18004/health", timeout=2) as r:
        return json.load(r).get("status") == "ok"


for name in ["pv003-host", "pv003-engine"]:
    p = ROOT / name
    p.write_bytes(gzip.decompress((ROOT / (name + ".gz")).read_bytes()))
    p.chmod(0o700)

# Refuse reused namespaces before any cleanup is registered.
for name, project in [
    ("yearning-source-validation-mysql-1", "yearning-source-validation"),
    ("yearning-source-validation-mongodb-1", "yearning-source-validation"),
    ("yearning-source-validation-redis-1", "yearning-source-validation"),
    ("yearning-postgres-validation-primary-1", "yearning-postgres-validation"),
    ("yearning-doris-fe-1", "yearning-doris"),
]:
    info = json.loads(run(["docker", "inspect", name]))[0]
    if (info["Config"].get("Labels") or {}).get("com.docker.compose.project") != project:
        raise RuntimeError("unexpected fixture project: " + name)
if int(mysql("SELECT COUNT(*) FROM information_schema.SCHEMATA WHERE schema_name IN ('yearning_pg_ft_pv003')").strip()):
    raise RuntimeError("validation metadata already exists; inspect it before retrying")
if int(mysql("SELECT COUNT(*) FROM mysql.user WHERE user='pv003_runner'").strip()):
    raise RuntimeError("validation account already exists; inspect it before retrying")
if int(
    mysql(
        "SELECT COUNT(*) FROM information_schema.tables WHERE table_schema='native_audit' AND table_name='pv003_process_mysql'"
    ).strip()
):
    raise RuntimeError("validation target already exists; inspect it before retrying")
for port in [18004, 23306, 23310, 23317, 15434, 16380, 16381, 27318]:
    with socket.socket() as probe:
        probe.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
        probe.bind(("127.0.0.1", port))
for service in ["postgres", "mongo", "redis"]:
    result = subprocess.run(["docker", "inspect", PROJECT + "-" + service], capture_output=True)
    if result.returncode == 0:
        raise RuntimeError("validation container already exists; inspect its project label before cleanup")

password = secrets.token_hex(20)
pgpassword = secrets.token_hex(20)
mysql(
    "CREATE USER 'pv003_runner'@'%' IDENTIFIED BY '"
    + password
    + "'; GRANT ALL ON yearning_pg_ft_pv003.* TO 'pv003_runner'@'%'; CREATE DATABASE yearning_pg_ft_pv003;"
)
mysql("GRANT ALL ON native_audit.* TO 'pv003_runner'@'%';")
atexit.register(lambda: mysql("DROP DATABASE IF EXISTS yearning_pg_ft_pv003; DROP USER IF EXISTS 'pv003_runner'@'%';"))
config = (
    '[Mysql]\nHost="127.0.0.1"\nPort="13306"\nUser="pv003_runner"\nPassword='
    + json.dumps(password)
    + '\nDb="yearning_pg_ft_pv003"\n[General]\nSecretKey='
    + json.dumps(secrets.token_hex(32))
    + '\nLang="zh_CN"\nRpcAddr="http://127.0.0.1:23310"\nSelfHealHours=0\nExecTimeoutMinutes=1\n'
)
write("conf.toml", config)
env = dict(os.environ, IS_DOCKER="1")
tls = ROOT / "tls"
tls.mkdir(exist_ok=True)
tls.chmod(0o755)
image = json.loads(run(["docker", "inspect", "yearning-postgres-validation-primary-1"]))[0]["Image"]
(tls / "server.key").unlink(missing_ok=True)
run(
    [
        "openssl",
        "req",
        "-x509",
        "-newkey",
        "rsa:2048",
        "-nodes",
        "-days",
        "1",
        "-keyout",
        str(tls / "server.key"),
        "-out",
        str(tls / "server.crt"),
        "-subj",
        "/CN=localhost",
        "-addext",
        "subjectAltName=IP:127.0.0.1,DNS:localhost",
    ]
)
(tls / "server.key").chmod(0o600)
(tls / "server.crt").chmod(0o644)
run(
    [
        "docker",
        "run",
        "--rm",
        "--user",
        "0",
        "--entrypoint",
        "chown",
        "-v",
        str(tls) + ":/tls",
        image,
        "999:999",
        "/tls/server.key",
    ]
)
(tls / "password").unlink(missing_ok=True)
(tls / "password").write_text(pgpassword)
(tls / "password").chmod(0o444)
host = engine = None
try:
    run(
        [
            "docker",
            "run",
            "-d",
            "--name",
            PROJECT + "-postgres",
            "--label",
            "com.docker.compose.project=" + PROJECT,
            "--memory",
            "256m",
            "--tmpfs",
            "/var/lib/postgresql:rw,size=256m",
            "-e",
            "POSTGRES_PASSWORD_FILE=/run/pv003/password",
            "-p",
            "127.0.0.1:15434:5432",
            "-v",
            str(tls) + ":/run/pv003:ro",
            image,
            "postgres",
            "-c",
            "ssl=on",
            "-c",
            "ssl_cert_file=/run/pv003/server.crt",
            "-c",
            "ssl_key_file=/run/pv003/server.key",
            "-c",
            "max_connections=40",
            "-c",
            "shared_buffers=32MB",
        ]
    )
    wait(
        lambda: "1"
        in run(
            [
                "docker",
                "exec",
                PROJECT + "-postgres",
                "psql",
                "-U",
                "postgres",
                "-Atc",
                "SELECT 1",
            ],
            check=False,
        )
    )
    enginepath = ROOT / "pv003-engine"
    engine = subprocess.Popen(
        [
            str(enginepath),
            "-addr",
            "127.0.0.1:23310",
            "-metrics-addr",
            "127.0.0.1:23317",
        ],
        stdout=open(ROOT / "engine.log", "w"),
        stderr=subprocess.STDOUT,
    )
    os.environ["IS_DOCKER"] = "1"
    run([str(ROOT / "pv003-host"), "install", "-c", str(ROOT / "conf.toml")], check=True)
    host = subprocess.Popen(
        [str(ROOT / "pv003-host"), "run", "-c", str(ROOT / "conf.toml"), "-p", "18004"],
        env=env,
        stdout=open(ROOT / "host.log", "w"),
        stderr=subprocess.STDOUT,
    )
    wait(health)
    exec(
        compile((SCRIPTS / "sql-faults.py").read_text(), "sql-faults.py", "exec"),
        globals(),
    )
    exec(
        compile((SCRIPTS / "command-faults.py").read_text(), "command-faults.py", "exec"),
        globals(),
    )
finally:
    for process in [host, engine]:
        if process and process.poll() is None:
            process.kill()
            process.wait(timeout=10)
    run(["docker", "rm", "-f", PROJECT + "-postgres"], check=False)
    mysql("DROP DATABASE IF EXISTS yearning_pg_ft_pv003; DROP USER IF EXISTS 'pv003_runner'@'%';")
print("PASS native execution faults: 5 engines, 10 scenarios", flush=True)
