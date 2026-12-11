import concurrent.futures, select, socket, threading

META = "yearning_pg_ft_pv003"


def api(path, body=None, token="", method="POST"):
    request = urllib.request.Request(
        "http://127.0.0.1:18004" + path,
        data=None if body is None else json.dumps(body).encode(),
        method=method,
        headers={
            "Content-Type": "application/json",
            "Authorization": "Bearer " + token,
        },
    )
    with urllib.request.urlopen(request, timeout=90) as response:
        return json.load(response)


def require(reply):
    if reply.get("code") != 1200:
        raise RuntimeError("fixture API rejected operation: " + str(reply.get("text", "")))
    return reply.get("payload")


def scalar(query):
    return mysql(query).strip()


def pg(query):
    return run(
        [
            "docker",
            "exec",
            "-i",
            PROJECT + "-postgres",
            "psql",
            "-U",
            "postgres",
            "-d",
            "postgres",
            "-At",
            "-v",
            "ON_ERROR_STOP=1",
        ],
        query,
    )


def start_host():
    process = subprocess.Popen(
        [str(ROOT / "pv003-host"), "run", "-c", str(ROOT / "conf.toml"), "-p", "18004"],
        env=env,
        stdout=open(ROOT / "process-host.log", "a"),
        stderr=subprocess.STDOUT,
    )
    wait(health)
    return process


def start_engine():
    process = subprocess.Popen(
        [
            str(ROOT / "pv003-engine"),
            "-addr",
            "127.0.0.1:23310",
            "-metrics-addr",
            "127.0.0.1:23317",
        ],
        stdout=open(ROOT / "process-engine.log", "a"),
        stderr=subprocess.STDOUT,
    )

    def ready():
        with urllib.request.urlopen("http://127.0.0.1:23310/healthz", timeout=2) as r:
            return r.status == 200

    wait(ready)
    return process


def state(work):
    raw = scalar(
        "SELECT JSON_OBJECT('status',o.status,'records',(SELECT COUNT(*) FROM "
        + META
        + ".core_sql_records WHERE work_id=o.work_id),'state',(SELECT execution_state FROM "
        + META
        + ".core_sql_records WHERE work_id=o.work_id LIMIT 1),'attempt',(SELECT attempt_state FROM "
        + META
        + ".core_sql_records WHERE work_id=o.work_id LIMIT 1),'history',(SELECT COUNT(*) FROM "
        + META
        + ".core_workflow_details WHERE work_id=o.work_id)) FROM "
        + META
        + ".core_sql_orders o WHERE work_id='"
        + work
        + "'"
    )
    return json.loads(raw)


class MetadataProxy:
    def __init__(self):
        self.allowed = True
        self.closed = False
        self.sockets = set()
        self.lock = threading.Lock()
        self.listener = socket.create_server(("127.0.0.1", 23306))
        self.listener.settimeout(0.2)
        self.thread = threading.Thread(target=self.accept, daemon=True)
        self.thread.start()

    def accept(self):
        while not self.closed:
            try:
                client, _ = self.listener.accept()
            except (TimeoutError, OSError):
                continue
            with self.lock:
                if not self.allowed:
                    client.close()
                    continue
                server = socket.create_connection(("127.0.0.1", 13306), timeout=2)
                self.sockets.update([client, server])
            threading.Thread(target=self.transfer, args=(client, server), daemon=True).start()

    def transfer(self, client, server):
        try:
            while self.allowed and not self.closed:
                ready, _, _ = select.select([client, server], [], [], 0.2)
                for source in ready:
                    data = source.recv(65536)
                    if not data:
                        return
                    (server if source is client else client).sendall(data)
        except OSError:
            pass
        finally:
            with self.lock:
                self.sockets.discard(client)
                self.sockets.discard(server)
            client.close()
            server.close()

    def available(self, value):
        with self.lock:
            self.allowed = value
            if not value:
                for connection in list(self.sockets):
                    connection.close()

    def close(self):
        self.closed = True
        self.available(False)
        self.listener.close()
        self.thread.join(timeout=2)


host.kill()
host.wait(timeout=10)
proxy = MetadataProxy()
write("conf.toml", config.replace('Port="13306"', 'Port="23306"'))
host = start_host()
token = require(api("/login", {"username": "admin", "password": "Yearning_admin"}))["token"]
reviewer = "pv003_process_dba"
require(
    api(
        "/api/v2/manage/user?tp=add",
        {
            "username": reviewer,
            "password": "pv003-reviewer-fixture",
            "real_name": reviewer,
        },
        token,
    )
)
mysql(
    "INSERT INTO "
    + META
    + ".core_role_groups(name,group_id,permissions) VALUES('pv003-process','pv003-process',JSON_OBJECT('ddl_source',JSON_ARRAY(),'dml_source',JSON_ARRAY(),'query_source',JSON_ARRAY(),'dba_approval',true)); UPDATE "
    + META
    + ".core_graineds SET `group`=JSON_ARRAY('pv003-process') WHERE username='"
    + reviewer
    + "'"
)
review_token = require(api("/login", {"username": reviewer, "password": "pv003-reviewer-fixture"}))["token"]
steps = [
    {"desc": "submit", "type": 0, "auditor": ["admin"]},
    {"desc": "review", "type": 1, "auditor": [reviewer]},
]
mysql(
    "INSERT INTO "
    + META
    + ".core_workflow_tpls(source,steps) VALUES('pv003-process',CAST('"
    + json.dumps(steps)
    + "' AS JSON))"
)
flow = int(
    scalar("SELECT id FROM " + META + ".core_workflow_tpls WHERE source='pv003-process' ORDER BY id DESC LIMIT 1")
)
sources = {}
try:
    for kind in ["mysql", "postgres"]:
        source = {
            "source": "pv003-process-" + kind,
            "db_type": 0 if kind == "mysql" else 1,
            "environment_tag": "test",
            "is_query": 2,
            "flow_id": flow,
            "principal": reviewer,
            "username": "pv003_runner" if kind == "mysql" else "postgres",
            "password": password if kind == "mysql" else pgpassword,
            "idc": "pv003",
        }
        if kind == "mysql":
            source.update(ip="127.0.0.1", port=13306)
        else:
            source.update(
                ca_file=(tls / "server.crt").read_text(),
                connection={
                    "kind": "postgres",
                    "postgres": {
                        "address": "127.0.0.1",
                        "port": 15434,
                        "database": "postgres",
                        "ssl_mode": "verify-full",
                    },
                },
            )
        require(api("/api/v2/manage/db", {"tp": "create", "db": source}, token))
        sources[kind] = scalar(
            "SELECT source_id FROM " + META + ".core_data_sources WHERE source='pv003-process-" + kind + "'"
        )
        command = (lambda q: mysql("USE native_audit;" + q)) if kind == "mysql" else pg
        table = "pv003_process_" + kind
        command("CREATE TABLE " + table + "(id INT PRIMARY KEY,v INT NOT NULL); INSERT INTO " + table + " VALUES(1,0)")
        try:
            for scenario in [
                "engine_mid_statement_exit",
                "host_hard_exit_metadata_outage",
            ]:
                text = "UPDATE " + table + " SET v=v+1 WHERE id=1"
                batch = require(
                    api(
                        "/api/v2/common/batch",
                        {
                            "type": 1,
                            "tx_mode": 1,
                            "backup": 0,
                            "delay": "manual",
                            "text": "pv003-process",
                            "items": [
                                {
                                    "source_id": sources[kind],
                                    "data_base": ("native_audit" if kind == "mysql" else "public"),
                                    "sql": text,
                                    "table": table,
                                    "file": "process.sql",
                                }
                            ],
                        },
                        token,
                    )
                )
                work = scalar("SELECT work_id FROM " + META + ".core_sql_orders WHERE batch_id='" + batch + "'")
                require(
                    api(
                        "/api/v2/audit/order/state",
                        {
                            "work_id": work,
                            "source_id": sources[kind],
                            "flag": 1,
                            "tp": "agree",
                            "text": "isolated fault approval",
                        },
                        review_token,
                    )
                )
                before = state(work)
                if before["status"] != 5 or before["records"] != 0:
                    raise RuntimeError("fixture order not approved and waiting")
                if kind == "mysql":
                    args = [
                        "docker",
                        "exec",
                        "-i",
                        "yearning-source-validation-mysql-1",
                        "mysql",
                        "--defaults-extra-file=/run/secrets/mysql-client.cnf",
                        "--unbuffered",
                        "-N",
                        "-B",
                        "native_audit",
                    ]
                    locksql = (
                        "SELECT CONNECTION_ID(); START TRANSACTION; UPDATE "
                        + table
                        + " SET v=v WHERE id=1; SELECT 'LOCKED'; SELECT SLEEP(120); ROLLBACK;\n"
                    )
                else:
                    args = [
                        "docker",
                        "exec",
                        "-i",
                        PROJECT + "-postgres",
                        "psql",
                        "-U",
                        "postgres",
                        "-d",
                        "postgres",
                        "-qAt",
                        "-v",
                        "ON_ERROR_STOP=1",
                    ]
                    locksql = (
                        "SELECT pg_backend_pid(); BEGIN; UPDATE "
                        + table
                        + " SET v=v WHERE id=1; SELECT 'LOCKED'; SELECT pg_sleep(120); ROLLBACK;\n"
                    )
                locker = subprocess.Popen(
                    args,
                    stdin=subprocess.PIPE,
                    stdout=subprocess.PIPE,
                    stderr=subprocess.PIPE,
                    text=True,
                )
                locker.stdin.write(locksql)
                locker.stdin.flush()
                connection_id = int(locker.stdout.readline().strip())
                if locker.stdout.readline().strip() != "LOCKED":
                    raise RuntimeError("fixture row lock not acquired")
                released = False

                def release():
                    global released
                    if released:
                        return
                    if kind == "mysql":
                        mysql("KILL CONNECTION " + str(connection_id))
                    else:
                        pg("SELECT pg_terminate_backend(" + str(connection_id) + ")")
                    locker.wait(timeout=10)
                    released = True

                with concurrent.futures.ThreadPoolExecutor() as pool:
                    future = pool.submit(
                        api,
                        "/api/v2/audit/order/state",
                        {"work_id": work, "tp": "execute"},
                        token,
                    )
                    try:

                        def blocked():
                            if kind == "mysql":
                                return (
                                    int(
                                        scalar(
                                            "SELECT COUNT(*) FROM information_schema.PROCESSLIST WHERE INFO='"
                                            + text
                                            + "' AND COMMAND='Query'"
                                        )
                                    )
                                    > 0
                                )
                            return (
                                int(
                                    pg(
                                        "SELECT COUNT(*) FROM pg_stat_activity WHERE query LIKE 'UPDATE %' AND query LIKE '%"
                                        + table
                                        + "%' AND state='active' AND wait_event_type='Lock'"
                                    ).strip()
                                )
                                > 0
                            )

                        deadline = time.monotonic() + 20
                        while not blocked():
                            if future.done():
                                raise RuntimeError(
                                    "execution ended before target lock: "
                                    + json.dumps(future.result(), ensure_ascii=True)
                                )
                            if time.monotonic() > deadline:
                                raise RuntimeError("native UPDATE did not reach the target row lock")
                            time.sleep(0.05)
                        during = state(work)
                        if (
                            during["status"] != 3
                            or during["records"] != 1
                            or during["state"] != "unknown"
                            or during["attempt"] != "unknown"
                        ):
                            raise RuntimeError("dispatch lacks committed unknown guard")
                        if scenario == "engine_mid_statement_exit":
                            engine.kill()
                            engine.wait(timeout=10)
                            release()
                            response = future.result(timeout=20)
                            if response.get("code") == 1200:
                                raise RuntimeError("killed engine reported success")
                            engine = start_engine()
                            wait(lambda: state(work)["status"] == 4)
                        else:
                            proxy.available(False)
                            host.kill()
                            host.wait(timeout=10)
                            release()
                            try:
                                future.result(timeout=20)
                            except Exception:
                                pass
                            attempt = subprocess.Popen(
                                [
                                    str(ROOT / "pv003-host"),
                                    "run",
                                    "-c",
                                    str(ROOT / "conf.toml"),
                                    "-p",
                                    "18004",
                                ],
                                env=env,
                                stdout=open(ROOT / "process-unavailable.log", "w"),
                                stderr=subprocess.STDOUT,
                            )
                            try:
                                exit_code = attempt.wait(timeout=10)
                                if exit_code == 0:
                                    raise RuntimeError("host startup succeeded while metadata unavailable")
                            finally:
                                if attempt.poll() is None:
                                    attempt.kill()
                                    attempt.wait(timeout=10)
                            time.sleep(2)
                            proxy.available(True)
                            host = start_host()
                        observed = state(work)
                        if (
                            observed["records"] != 1
                            or observed["state"] != "unknown"
                            or observed["attempt"] != "unknown"
                            or observed["history"] != before["history"]
                            or observed["status"] == 1
                        ):
                            raise RuntimeError("uncertain attempt gained success evidence")
                        value = int(command("SELECT v FROM " + table + " WHERE id=1").strip())
                        if value not in [0, 1]:
                            raise RuntimeError("unexpected native write count")
                        if scenario == "engine_mid_statement_exit" and value != 0:
                            raise RuntimeError("blocked transactional update survived killed engine")
                        for action in ["execute", "retry", "skip"]:
                            reply = api(
                                "/api/v2/audit/order/state",
                                {"work_id": work, "tp": action},
                                token,
                            )
                            if reply.get("code") == 1200:
                                raise RuntimeError("uncertain attempt authorized " + action)
                        if int(command("SELECT v FROM " + table + " WHERE id=1").strip()) != value:
                            raise RuntimeError("rejected retry changed the target")
                        print(
                            "PASS process fault "
                            + kind
                            + "/"
                            + scenario
                            + " target="
                            + str(value)
                            + " state=unknown no replay or success audit",
                            flush=True,
                        )
                    finally:
                        release()
                command("UPDATE " + table + " SET v=0 WHERE id=1")
        finally:
            command("DROP TABLE IF EXISTS " + table)
finally:
    if host and host.poll() is None:
        host.kill()
        host.wait(timeout=10)
    proxy.close()
