"""Run only against disposable namespaces and dedicated MongoDB/Redis instances."""

import concurrent.futures, select, socket, threading

# run.py executes this fragment after sql-faults.py with the same fixture context.
proxy = MetadataProxy()
write("conf.toml", config.replace('Port="13306"', 'Port="23306"'))
host = start_host()
token = require(api("/login", {"username": "admin", "password": "Yearning_admin"}))["token"]
review_token = require(api("/login", {"username": reviewer, "password": "pv003-reviewer-fixture"}))["token"]
mongo_name = PROJECT + "-mongo"
redis_name = PROJECT + "-redis"
database = "pv003_extra_" + secrets.token_hex(5)
(ROOT / "mongo-password").unlink(missing_ok=True)
(ROOT / "redis.conf").unlink(missing_ok=True)
write("mongo-password", pgpassword).chmod(0o444)
write(
    "redis.conf",
    "bind 0.0.0.0\nprotected-mode yes\nrequirepass " + pgpassword + '\nsave ""\nappendonly no\n',
).chmod(0o444)
images = {
    kind: json.loads(run(["docker", "inspect", name]))[0]["Image"]
    for kind, name in [
        ("mongo", "yearning-source-validation-mongodb-1"),
        ("redis", "yearning-source-validation-redis-1"),
    ]
}


def mongo(js):
    prefix = "const admin=db.getSiblingDB('admin'); if(!admin.auth('pv003root',require('fs').readFileSync('/run/pv003/password','utf8').trim()))quit(2);\n"
    return run(
        [
            "docker",
            "exec",
            "-i",
            mongo_name,
            "mongosh",
            "--quiet",
            "--file",
            "/dev/stdin",
        ],
        prefix + js,
    )


def redis(*args):
    return run(
        [
            "docker",
            "exec",
            redis_name,
            "redis-cli",
            "--no-auth-warning",
            "-a",
            pgpassword,
            "--raw",
        ]
        + list(args)
    ).strip()


def dor(query):
    return run(
        [
            "docker",
            "exec",
            "-i",
            "yearning-doris-fe-1",
            "mysql",
            "--defaults-extra-file=/run/secrets/root.cnf",
            "-N",
            "-B",
        ],
        query,
    ).strip()


def until(predicate, seconds=30):
    deadline = time.monotonic() + seconds
    while time.monotonic() < deadline:
        if predicate():
            return
        time.sleep(0.05)
    raise RuntimeError("native operation readiness deadline exceeded")


class RedisWriteGate:
    def __init__(self):
        self.listener = socket.create_server(("127.0.0.1", 16381))
        self.listener.settimeout(0.2)
        self.closed = False
        self.armed = False
        self.thread = threading.Thread(target=self.accept, daemon=True)
        self.thread.start()

    def accept(self):
        while not self.closed:
            try:
                client, _ = self.listener.accept()
            except (OSError, TimeoutError):
                continue
            threading.Thread(target=self.forward, args=(client,), daemon=True).start()

    def forward(self, client):
        server = None
        try:
            server = socket.create_connection(("127.0.0.1", 16380), timeout=3)
            server.settimeout(None)
            queued = threading.Condition()
            queue_replies = 0

            def response_frame(stream):
                header = stream.readline()
                if not header:
                    raise EOFError()
                if header[:1] in [b"$", b"!", b"="]:
                    size = int(header[1:])
                    body = stream.read(size + 2) if size >= 0 else b""
                    if size >= 0 and len(body) != size + 2:
                        raise EOFError()
                    return header + body
                if header[:1] in [b"*", b"~", b">", b"%", b"|"]:
                    count = int(header[1:]) * (2 if header[:1] in [b"%", b"|"] else 1)
                    return header + b"".join(response_frame(stream) for _ in range(max(0, count)))
                return header

            def response():
                nonlocal queue_replies
                try:
                    stream = server.makefile("rb")
                    while True:
                        data = response_frame(stream)
                        if data == b"+QUEUED\r\n":
                            with queued:
                                queue_replies += 1
                                queued.notify_all()
                        client.sendall(data)
                except (OSError, EOFError, ValueError):
                    pass

            threading.Thread(target=response, daemon=True).start()
            stream = client.makefile("rb")
            transaction = False
            expected = 0
            while True:
                header = stream.readline()
                if not header:
                    return
                if not header.startswith(b"*"):
                    raise RuntimeError("unexpected Redis request frame")
                wire = bytearray(header)
                args = []
                for _ in range(int(header[1:].strip())):
                    bulk = stream.readline()
                    if not bulk.startswith(b"$"):
                        raise RuntimeError("unexpected Redis argument frame")
                    size = int(bulk[1:].strip())
                    value = stream.read(size + 2)
                    if len(value) != size + 2:
                        return
                    args.append(value[:-2])
                    wire.extend(bulk)
                    wire.extend(value)
                command = args[0].upper() if args else b""
                if command == b"MULTI":
                    transaction = True
                    expected = 0
                elif transaction and command != b"EXEC":
                    expected += 1
                if command == b"EXEC" and self.armed:
                    with queued:
                        if expected != 2 or not queued.wait_for(lambda: queue_replies >= expected, timeout=5):
                            raise RuntimeError("Redis transaction was not queued before pause")
                    self.armed = False
                    redis("CLIENT", "PAUSE", "30000", "WRITE")
                server.sendall(wire)
        except (OSError, ValueError):
            pass
        finally:
            client.close()
            if server:
                server.close()

    def close(self):
        self.closed = True
        self.listener.close()
        self.thread.join(timeout=2)


redis_gate = RedisWriteGate()

try:
    run(
        [
            "docker",
            "run",
            "-d",
            "--name",
            mongo_name,
            "--label",
            "com.docker.compose.project=" + PROJECT,
            "--memory",
            "512m",
            "--tmpfs",
            "/data/db:rw,size=256m",
            "-e",
            "MONGO_INITDB_ROOT_USERNAME=pv003root",
            "-e",
            "MONGO_INITDB_ROOT_PASSWORD_FILE=/run/pv003/password",
            "-p",
            "127.0.0.1:27318:27017",
            "-v",
            str(ROOT / "mongo-password") + ":/run/pv003/password:ro",
            images["mongo"],
            "mongod",
            "--wiredTigerCacheSizeGB",
            "0.25",
        ]
    )
    wait(lambda: "READY" in mongo("if(admin.runCommand({ping:1}).ok===1)print('READY');"))
    run(
        [
            "docker",
            "run",
            "-d",
            "--name",
            redis_name,
            "--label",
            "com.docker.compose.project=" + PROJECT,
            "--memory",
            "64m",
            "--tmpfs",
            "/data:rw,size=16m",
            "-p",
            "127.0.0.1:16380:6379",
            "-v",
            str(ROOT / "redis.conf") + ":/run/pv003/redis.conf:ro",
            images["redis"],
            "redis-server",
            "/run/pv003/redis.conf",
        ]
    )
    wait(lambda: redis("PING") == "PONG")
    mongo("db.getSiblingDB('" + database + "').target.insertOne({_id:1,v:0});")
    redis("SET", "pv003:target", "0")
    dor(
        "CREATE DATABASE "
        + database
        + "; CREATE TABLE "
        + database
        + '.target(id INT,v INT) DUPLICATE KEY(id) DISTRIBUTED BY HASH(id) BUCKETS 1 PROPERTIES("replication_num"="1"); INSERT INTO '
        + database
        + ".target VALUES(1,0); CREATE TABLE "
        + database
        + '.input(id INT,v VARCHAR(4)) DUPLICATE KEY(id) DISTRIBUTED BY HASH(id) BUCKETS 1 PROPERTIES("replication_num"="1"); INSERT INTO '
        + database
        + ".input VALUES "
        + ",".join("(" + str(i) + ",'x')" for i in range(100))
    )
    doris_credentials = json.loads((DORIS_ROOT / "private/credentials.json").read_text())
    for kind in ["doris", "redis", "mongodb"]:
        source = {
            "source": "pv003-extra-" + kind,
            "db_type": {"mongodb": 2, "redis": 3, "doris": 4}[kind],
            "environment_tag": "test",
            "is_query": 2,
            "flow_id": flow,
            "principal": reviewer,
            "idc": "pv003",
            "username": "pv003root" if kind == "mongodb" else "default",
            "password": pgpassword,
        }
        if kind == "mongodb":
            source["connection"] = {
                "kind": "mongodb",
                "mongodb": {"address": "127.0.0.1", "port": 27318, "auth_db": "admin"},
            }
        if kind == "redis":
            source["connection"] = {
                "kind": "redis",
                "redis": {"address": "127.0.0.1", "port": 16381, "mode": "standalone"},
            }
        if kind == "doris":
            source.update(
                ip="127.0.0.1",
                port=19030,
                username="admin",
                password=doris_credentials["admin"],
            )
        require(api("/api/v2/manage/db", {"tp": "create", "db": source}, token))
        source_id = scalar(
            "SELECT source_id FROM " + META + ".core_data_sources WHERE source='pv003-extra-" + kind + "'"
        )
        for scenario in ["engine_mid_statement_exit", "host_hard_exit_metadata_outage"]:
            if kind == "mongodb":
                text = json.dumps(
                    {
                        "update": "target",
                        "updates": [
                            {
                                "q": {"_id": 1},
                                "u": {"$inc": {"v": 1}},
                                "multi": False,
                                "upsert": False,
                            }
                        ],
                    }
                )
            if kind == "redis":
                text = "INCR pv003:target"
            if kind == "doris":
                text = (
                    "INSERT INTO "
                    + database
                    + ".target(id,v) SELECT 1,SUM(LENGTH(MD5(REPEAT(CONCAT(a.v,b.v,c.v),1000)))) FROM "
                    + database
                    + ".input a CROSS JOIN "
                    + database
                    + ".input b CROSS JOIN "
                    + database
                    + ".input c"
                )
            batch = require(
                api(
                    "/api/v2/common/batch",
                    {
                        "type": 1,
                        "tx_mode": 1,
                        "backup": 0,
                        "delay": "manual",
                        "text": "pv003-extra",
                        "items": [
                            {
                                "source_id": source_id,
                                "data_base": "db0" if kind == "redis" else database,
                                "sql": text,
                                "table": "target",
                                "file": "fault.txt",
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
                        "source_id": source_id,
                        "flag": 1,
                        "tp": "agree",
                        "text": "isolated extra fault",
                    },
                    review_token,
                )
            )
            if (
                scalar("SELECT requires_dba_approval FROM " + META + ".core_sql_orders WHERE work_id='" + work + "'")
                == "1"
            ):
                require(
                    api(
                        "/api/v2/audit/order/dba",
                        {
                            "work_id": work,
                            "action": "approve",
                            "reason": "isolated one-row fault test",
                        },
                        review_token,
                    )
                )
            before = state(work)
            if before["status"] != 5 or before["records"] != 0:
                raise RuntimeError("extra order not ready")
            if kind == "mongodb":
                mongo("print(JSON.stringify(admin.fsyncLock()));")
            if kind == "redis":
                redis_gate.armed = True
            released = False

            def release_extra():
                global released
                if released:
                    return
                if kind == "mongodb":
                    mongo("print(JSON.stringify(admin.fsyncUnlock()));")
                if kind == "redis":
                    redis("CLIENT", "UNPAUSE")
                released = True

            def native_active():
                if kind == "mongodb":
                    js = (
                        "const ops=admin.currentOp({$all:true}).inprog.filter(x=>x.ns==='"
                        + database
                        + ".target' && x.active && (x.op==='update'||x.command?.update==='target'));print(JSON.stringify(ops.map(x=>({opid:x.opid,op:x.op,ns:x.ns,active:x.active,waitingForLock:x.waitingForLock}))));"
                    )
                    return json.loads(mongo(js).strip())
                if kind == "redis":
                    clients = [
                        dict(item.split("=", 1) for item in row.split()) for row in redis("CLIENT", "LIST").splitlines()
                    ]
                    return [
                        {key: row.get(key) for key in ["id", "cmd", "flags", "multi"]}
                        for row in clients
                        if row.get("cmd") == "exec" and "b" in row.get("flags", "") and row.get("multi") == "2"
                    ]
                return [
                    {"id": row.split("\t")[1], "command": "INSERT SELECT", "database": database}
                    for row in dor("SHOW FULL PROCESSLIST").splitlines()
                    if any(c.lstrip().upper().startswith("INSERT ") and database in c for c in row.split("\t"))
                ]

            def target():
                if kind == "mongodb":
                    return int(mongo("print(db.getSiblingDB('" + database + "').target.findOne({_id:1}).v);").strip())
                if kind == "redis":
                    return int(redis("GET", "pv003:target"))
                count, total = map(
                    int, dor("SELECT COUNT(*),COALESCE(SUM(v),0) FROM " + database + ".target WHERE id=1").split("\t")
                )
                if total != (count - 1) * 32000000:
                    raise RuntimeError("Doris target rows and values disagree")
                return count - 1

            with concurrent.futures.ThreadPoolExecutor() as pool:
                future = pool.submit(
                    api,
                    "/api/v2/audit/order/state",
                    {"work_id": work, "tp": "execute"},
                    token,
                )
                try:
                    deadline = time.monotonic() + 20
                    while not (observation := native_active()):
                        if future.done():
                            raise RuntimeError(
                                "extra execution ended before native observation: "
                                + json.dumps(future.result(), ensure_ascii=True)
                            )
                        if time.monotonic() > deadline:
                            raise RuntimeError("native operation was not observable for " + kind)
                        time.sleep(0.01)
                    print("NATIVE " + kind + "/" + scenario + " " + json.dumps(observation), flush=True)
                    during = state(work)
                    if (
                        during["status"] != 3
                        or during["records"] != 1
                        or during["state"] != "unknown"
                        or during["attempt"] != "unknown"
                    ):
                        raise RuntimeError("extra dispatch guard missing")
                    if future.done():
                        raise RuntimeError("native operation finished before fault injection")
                    if scenario == "engine_mid_statement_exit":
                        engine.kill()
                        engine.wait(timeout=10)
                        release_extra()
                        response = future.result(timeout=20)
                        if response.get("code") == 1200:
                            raise RuntimeError("extra killed engine returned success")
                        engine = start_engine()
                        until(lambda: state(work)["status"] == 4)
                    else:
                        proxy.available(False)
                        host.kill()
                        host.wait(timeout=10)
                        release_extra()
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
                            stdout=open(ROOT / "extra-unavailable.log", "w"),
                            stderr=subprocess.STDOUT,
                        )
                        try:
                            if attempt.wait(timeout=10) == 0:
                                raise RuntimeError("extra metadata outage startup falsely succeeded")
                        finally:
                            if attempt.poll() is None:
                                attempt.kill()
                                attempt.wait(timeout=10)
                        time.sleep(2)
                        proxy.available(True)
                        host = start_host()
                    until(lambda: not native_active(), seconds=45)
                    observed = state(work)
                    if (
                        observed["records"] != 1
                        or observed["state"] != "unknown"
                        or observed["attempt"] != "unknown"
                        or observed["history"] != before["history"]
                        or observed["status"] == 1
                    ):
                        raise RuntimeError("extra uncertain operation gained success evidence")
                    value = target()
                    if value not in [0, 1]:
                        raise RuntimeError("extra unexpected target result " + kind + " " + str(value))
                    for action in ["execute", "retry", "skip"]:
                        if (
                            api(
                                "/api/v2/audit/order/state",
                                {"work_id": work, "tp": action},
                                token,
                            ).get("code")
                            == 1200
                        ):
                            raise RuntimeError("extra unknown operation authorized " + action)
                    if target() != value:
                        raise RuntimeError("extra denied retry mutated target")
                    print(
                        "PASS extra native fault "
                        + kind
                        + "/"
                        + scenario
                        + " target="
                        + str(value)
                        + " state=unknown no replay or success audit"
                        + (" observation=server-received-EXEC-paused-before-atomic-apply" if kind == "redis" else ""),
                        flush=True,
                    )
                finally:
                    release_extra()
            if kind == "mongodb":
                mongo("db.getSiblingDB('" + database + "').target.updateOne({_id:1},{$set:{v:0}});")
            if kind == "redis":
                redis("SET", "pv003:target", "0")
            if kind == "doris":
                dor("TRUNCATE TABLE " + database + ".target; INSERT INTO " + database + ".target VALUES(1,0)")
finally:
    try:
        dor("DROP DATABASE IF EXISTS " + database + " FORCE")
    finally:
        for name in [mongo_name, redis_name]:
            run(["docker", "rm", "-f", name], check=False)
        redis_gate.close()
        if host and host.poll() is None:
            host.kill()
            host.wait(timeout=10)
        proxy.close()
