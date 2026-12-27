"""Manage one labelled, disposable verification stack using the Docker CLI."""

import argparse
import datetime
import hashlib
import json
import pathlib
import socket
import subprocess
import sys
import time
import urllib.request
import uuid


LABEL = "aegis.verify.id"
SERVICES = ("postgres", "redis", "etcd", "kafka", "fixture", "engine_a", "engine_b", "admin", "ingest", "mcp")
IMAGES = {
    "postgres": "pgvector/pgvector:0.8.1-pg16", "redis": "redis:7.4.6-alpine",
    "etcd": "gcr.io/etcd-development/etcd:v3.5.32", "kafka": "apache/kafka:3.7.2",
    "fixture": "python:3.13-alpine", "engine_a": "alpine:3.24", "engine_b": "alpine:3.24",
    "admin": "eclipse-temurin:17-jre-alpine", "ingest": "alpine:3.24", "mcp": "alpine:3.24",
}
TARGETS = {"postgres": 5432, "redis": 6379, "etcd": 2379, "kafka": 9092,
           "fixture": 8080, "engine_a": 9091, "engine_b": 9091, "admin": 8080, "ingest": 9093, "mcp": 18080}


def now():
    return datetime.datetime.now(datetime.timezone.utc).isoformat()


def run(*arguments, timeout=120):
    try:
        result = subprocess.run(list(arguments), stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                                timeout=timeout, encoding="utf-8", errors="replace")
    except subprocess.TimeoutExpired as error:
        raise RuntimeError("Command timed out after {}s: {}".format(timeout, arguments)) from error
    if result.returncode:
        raise RuntimeError("Command exited {}: {}\n{}\n{}".format(result.returncode, arguments, result.stdout, result.stderr))
    return result.stdout.strip()


def write_json(path, value):
    path = pathlib.Path(path)
    temporary = path.with_name(path.name + ".tmp")
    temporary.write_text(json.dumps(value, indent=2, ensure_ascii=False) + "\n", encoding="utf-8")
    temporary.replace(path)


def prepare_images(directory, images=None):
    """Resolve cached images and pull missing tags before creating resources."""
    directory = pathlib.Path(directory)
    directory.mkdir(parents=True, exist_ok=True)
    evidence = directory / "images-preparation.json"
    references = list(dict.fromkeys(IMAGES.values() if images is None else images))
    report = {"started_at": now(), "complete": False, "timeout_seconds": 600,
              "requested": references, "commands": [], "images": []}
    deadline = time.monotonic() + report["timeout_seconds"]
    write_json(evidence, report)

    def execute(*arguments, timeout):
        command = {"arguments": list(arguments), "started_at": now(), "passed": False}
        report["commands"].append(command)
        try:
            remaining = deadline - time.monotonic()
            if remaining <= 0:
                raise RuntimeError("Image preparation exceeded its 600s deadline")
            command["timeout_seconds"] = min(timeout, remaining)
            output = run(*arguments, timeout=command["timeout_seconds"])
            command.update({"passed": True, "output": output})
            return output
        except Exception as error:
            command["error"] = str(error)
            raise
        finally:
            command["finished_at"] = now()
            write_json(evidence, report)

    try:
        for reference in references:
            cached = execute("docker", "image", "ls", "--quiet", "--filter", "reference=" + reference, timeout=30)
            if not cached:
                execute("docker", "image", "pull", reference, timeout=120)
            details = json.loads(execute("docker", "image", "inspect", reference, timeout=30))
            if not isinstance(details, list) or len(details) != 1 or not isinstance(details[0], dict) or not details[0].get("Id"):
                raise ValueError("Image inspection returned no unambiguous identity: " + reference)
            details = details[0]
            report["images"].append({"reference": reference, "cached": bool(cached), "image_id": details["Id"],
                "repo_digests": details.get("RepoDigests") or [], "repo_tags": details.get("RepoTags") or []})
            write_json(evidence, report)
        report["complete"] = True
        return report
    except Exception as error:
        report["error"] = str(error)
        raise
    finally:
        report["finished_at"] = now()
        write_json(evidence, report)


def binary_manifest(binaries, commit):
    manifest_path = pathlib.Path(binaries) / "manifest.json"
    if not manifest_path.is_file():
        raise ValueError("Verified binary manifest is missing: " + str(manifest_path))
    manifest = json.loads(manifest_path.read_text(encoding="utf-8-sig"))
    if manifest.get("commit") != commit or not manifest.get("checks") or not all(check.get("passed") for check in manifest["checks"]):
        raise ValueError("Binary manifest must contain passing checks for the recorded commit")
    recorded = {item["name"]: item["sha256"].lower() for item in manifest.get("binaries", [])}
    for name in ("engine", "ingest", "mcp-demo", "admin.jar"):
        digest = hashlib.sha256((pathlib.Path(binaries) / name).read_bytes()).hexdigest()
        if recorded.get(name) != digest:
            raise ValueError("Verified binary hash differs from the build manifest: " + name)
    return manifest


def absolute_path(value):
    path = pathlib.Path(value)
    if not path.is_absolute():
        raise ValueError("An absolute path is required: " + value)
    return path.resolve()


def validate_state(state):
    identifier = str(uuid.UUID(state["id"]))
    if identifier != state["id"]:
        raise ValueError("State has a noncanonical verification ID")
    prefix = "aegis-e2e-" + identifier[:12]
    expected = {service: prefix + "-" + service.replace("_", "-") for service in SERVICES}
    if state["containers"] != expected or state["network"] != prefix + "-net":
        raise ValueError("State resource names do not match its verification ID")
    return state


def load_state(path):
    if not path.is_file():
        raise ValueError("Verification state does not exist: " + str(path))
    return validate_state(json.loads(path.read_text(encoding="utf-8-sig")))


def inspect_owned(name, identifier, kind="container", missing_ok=False):
    result = subprocess.run(["docker", kind, "inspect", name], stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                            timeout=30, encoding="utf-8", errors="replace")
    if result.returncode:
        if missing_ok and ("No such" in result.stderr or "not found" in result.stderr):
            return None
        raise RuntimeError("Cannot inspect {} {}: {}".format(kind, name, result.stderr))
    details = json.loads(result.stdout)[0]
    labels = details.get("Config", {}).get("Labels", {}) if kind == "container" else details.get("Labels", {})
    if not labels or labels.get(LABEL) != identifier:
        raise ValueError("Refusing {} with mismatched ownership label: {}".format(kind, name))
    return details


def bind(source, target):
    return {"type": "bind", "source": str(pathlib.Path(source).resolve()), "target": target, "read_only": True}


def port(target):
    return {"target": target, "published": "0", "host_ip": "127.0.0.1", "protocol": "tcp"}


def health(command, interval="2s", timeout="3s", retries=60):
    return {"test": command, "interval": interval, "timeout": timeout, "retries": retries, "start_period": "3s"}


def compose_document(state, repository, binaries):
    labels = {LABEL: state["id"]}
    services = {}
    for service in SERVICES:
        services[service.replace("_", "-")] = {
            "image": IMAGES[service], "container_name": state["containers"][service],
            "labels": labels, "networks": ["verification"], "ports": [port(TARGETS[service])],
            "restart": "no", "stop_grace_period": "10s",
        }
    services["postgres"].update({
        "environment": {"POSTGRES_USER": "verify", "POSTGRES_PASSWORD": "local-verification-only", "POSTGRES_DB": "aegis_verify"},
        "tmpfs": ["/var/lib/postgresql/data:rw,size=1g", "/tmp:rw,size=64m"],
        "volumes": [bind(repository / "deploy/init.sql", "/docker-entrypoint-initdb.d/init.sql")],
        "healthcheck": health(["CMD", "pg_isready", "-h", "127.0.0.1", "-U", "verify", "-d", "aegis_verify"]),
    })
    services["redis"].update({"command": ["redis-server", "--save", "", "--appendonly", "no"],
        "tmpfs": ["/data:rw,size=128m"], "healthcheck": health(["CMD", "redis-cli", "ping"])})
    services["etcd"].update({"command": ["/usr/local/bin/etcd", "--name=etcd", "--data-dir=/etcd-data",
        "--listen-client-urls=http://0.0.0.0:2379", "--advertise-client-urls=http://etcd:2379",
        "--listen-peer-urls=http://0.0.0.0:2380", "--initial-advertise-peer-urls=http://etcd:2380",
        "--initial-cluster=etcd=http://etcd:2380", "--initial-cluster-state=new"],
        "tmpfs": ["/etcd-data:rw,size=128m"], "healthcheck": health(["CMD", "/usr/local/bin/etcdctl", "--endpoints=http://localhost:2379", "endpoint", "health"])})
    services["kafka"].update({"environment": {
        "KAFKA_NODE_ID": "1", "KAFKA_PROCESS_ROLES": "broker,controller", "KAFKA_CONTROLLER_QUORUM_VOTERS": "1@kafka:9093",
        "KAFKA_LISTENERS": "PLAINTEXT://:9092,CONTROLLER://:9093", "KAFKA_ADVERTISED_LISTENERS": "PLAINTEXT://kafka:9092",
        "KAFKA_LISTENER_SECURITY_PROTOCOL_MAP": "PLAINTEXT:PLAINTEXT,CONTROLLER:PLAINTEXT", "KAFKA_CONTROLLER_LISTENER_NAMES": "CONTROLLER",
        "KAFKA_INTER_BROKER_LISTENER_NAME": "PLAINTEXT", "KAFKA_OFFSETS_TOPIC_REPLICATION_FACTOR": "1",
        "KAFKA_TRANSACTION_STATE_LOG_REPLICATION_FACTOR": "1", "KAFKA_TRANSACTION_STATE_LOG_MIN_ISR": "1",
        "KAFKA_GROUP_INITIAL_REBALANCE_DELAY_MS": "0", "KAFKA_NUM_PARTITIONS": "3", "KAFKA_AUTO_CREATE_TOPICS_ENABLE": "true",
        "KAFKA_LOG_DIRS": "/tmp/kraft-combined-logs", "KAFKA_HEAP_OPTS": "-Xms128m -Xmx384m"},
        "tmpfs": ["/tmp:rw,size=768m,mode=1777", "/etc/kafka/secrets:rw,size=16m,mode=1777",
                  "/mnt/shared/config:rw,size=16m,mode=1777", "/var/lib/kafka/data:rw,size=768m,mode=1777"],
        "healthcheck": health(["CMD-SHELL", "/opt/kafka/bin/kafka-topics.sh --bootstrap-server localhost:9092 --list"], timeout="10s")})
    services["fixture"].update({"command": ["python", "/app/provider_fixture.py", "--port", "8080"],
        "volumes": [bind(repository / "scripts/verification/provider_fixture.py", "/app/provider_fixture.py")],
        "read_only": True, "tmpfs": ["/tmp:rw,size=32m"],
        "healthcheck": health(["CMD", "python", "-c", "import urllib.request; urllib.request.urlopen('http://127.0.0.1:8080/healthz', timeout=2).read()"]),
        "environment": {"PYTHONDONTWRITEBYTECODE": "1", "PYTHONUNBUFFERED": "1"}})
    database = {"POSTGRES_DSN": "host=postgres port=5432 sslmode=disable", "PGUSER": "verify", "PGPASSWORD": "local-verification-only", "PGDATABASE": "aegis_verify"}
    dependencies = {name: {"condition": "service_healthy"} for name in ("postgres", "redis", "etcd", "fixture")}
    for service in ("engine-a", "engine-b"):
        services[service].update({"command": ["/app/engine"],
            "volumes": [bind(binaries / "engine", "/app/engine"), bind(binaries / "mcp-demo", "/app/mcp-demo")],
            "read_only": True, "tmpfs": ["/tmp:rw,size=64m"], "depends_on": dependencies,
            "environment": dict(database, **{"GRPC_ADDR": ":50051", "METRICS_ADDR": ":9091", "REDIS_ADDR": "redis:6379", "ETCD_ADDR": "etcd:2379",
                "ENGINE_OWNER_ID": service, "LLM_BASE_URL": "http://fixture:8080/v1", "LLM_API_KEY": "verification-local-key",
                "LLM_MODEL": "verification-model", "EMBED_MODE": "mock", "EMBED_DIMS": "1536", "RATE_LIMIT_ENABLED": "false",
                "CONFIRM_TIMEOUT": "5s", "LEASE_TTL": "6s", "AGENT_TIMEOUT": "75s", "MULTI_AGENT_TIMEOUT": "80s"}),
            "healthcheck": health(["CMD-SHELL", "wget -qO- http://127.0.0.1:9091/readyz | grep -q '\"status\":\"ready\"'"]),
            "ports": [port(9091), port(50051)]})
    services["ingest"].update({"command": ["/app/ingest"], "volumes": [bind(binaries / "ingest", "/app/ingest")],
        "read_only": True, "tmpfs": ["/tmp:rw,size=64m"],
        "environment": dict(database, **{"KAFKA_BROKERS": "kafka:9092", "KAFKA_TOPIC_DOC_INGEST": "doc.ingest", "KAFKA_GROUP_INGEST": "verification-ingest",
            "METRICS_ADDR": ":9093", "EMBED_MODE": "mock", "EMBED_DIMS": "1536"}),
        "depends_on": {name: {"condition": "service_healthy"} for name in ("postgres", "kafka")},
        "healthcheck": health(["CMD", "wget", "-qO-", "http://127.0.0.1:9093/healthz"])})
    services["mcp"].update({"command": ["/app/mcp-demo", "-mode=http", "-addr=0.0.0.0:18080"],
        "volumes": [bind(binaries / "mcp-demo", "/app/mcp-demo")], "read_only": True, "tmpfs": ["/tmp:rw,size=32m"]})
    services["admin"].update({"command": ["java", "-Xms128m", "-Xmx512m", "-jar", "/app/admin.jar"],
        "volumes": [bind(binaries / "admin.jar", "/app/admin.jar")], "read_only": True, "tmpfs": ["/tmp:rw,size=128m"],
        "environment": {"DB_URL": "jdbc:postgresql://postgres:5432/aegis_verify", "POSTGRES_USER": "verify", "POSTGRES_PASSWORD": "local-verification-only",
            "REDIS_HOST": "redis", "REDIS_PORT": "6379", "SPRING_DATA_REDIS_TIMEOUT": "2s",
            "SPRING_DATA_REDIS_CONNECT_TIMEOUT": "2s", "KAFKA_BROKERS": "kafka:9092", "ETCD_ENDPOINTS": "http://etcd:2379",
            "AGENT_ENGINE_GRPC_TARGET": "engine-a:50051", "AGENT_ENGINE_GRPC_STREAM_TIMEOUT_SECONDS": "90",
            "JWT_SECRET": "verification-only-local-jwt-secret-at-least-32-characters", "JWT_DEV_LOGIN_ENABLED": "true",
            "DEV_ADMIN_PASSWORD": "admin", "DEV_DEVELOPER_PASSWORD": "developer", "DEV_VIEWER_PASSWORD": "viewer",
            "OUTBOX_POLL_INTERVAL_MS": "200", "SESSION_LOCK_TTL_SECONDS": "100"},
        "depends_on": dict(dependencies, **{"engine-a": {"condition": "service_healthy"}, "kafka": {"condition": "service_healthy"}}),
        "healthcheck": health(["CMD", "wget", "-qO-", "http://127.0.0.1:8080/actuator/health"], retries=90)})
    return {"name": state["project"], "services": services,
            "networks": {"verification": {"name": state["network"], "labels": labels}}}


def resolve_ports(state):
    for service in SERVICES:
        details = inspect_owned(state["containers"][service], state["id"])
        bindings = details["NetworkSettings"]["Ports"]
        for target, key in ((TARGETS[service], service), (50051, service + "_grpc")):
            if target == 50051 and service not in ("engine_a", "engine_b"):
                continue
            values = bindings.get(str(target) + "/tcp")
            if not values or values[0]["HostIp"] != "127.0.0.1":
                raise ValueError("Expected a loopback-only published port for " + key)
            state["ports"][key] = int(values[0]["HostPort"])
    state["urls"] = {service: "http://127.0.0.1:{}".format(state["ports"][service])
                     for service in ("admin", "engine_a", "engine_b", "ingest", "fixture", "mcp")}
    state["grpc_targets"] = {service: "127.0.0.1:{}".format(state["ports"][service + "_grpc"]) for service in ("engine_a", "engine_b")}


def doctor(state, state_path):
    observations = {"at": now(), "id": state["id"], "commit": state["commit"], "containers": {}, "health": {}}
    manifest = binary_manifest(state["binaries"], state["commit"])
    observations["binary_manifest"] = manifest
    expected_hashes = {item["name"]: item["sha256"].lower() for item in manifest["binaries"]}
    network = inspect_owned(state["network"], state["id"], kind="network")
    observations["network"] = {"id": network["Id"], "name": network["Name"]}
    # Docker may allocate new published ports when a stopped container starts.
    # Refresh observed endpoints before probing them, including failed probes.
    resolve_ports(state)
    write_json(state_path, state)
    for service, name in state["containers"].items():
        details = inspect_owned(name, state["id"])
        status = details["State"]
        observations["containers"][service] = {"running": status["Running"], "health": status.get("Health", {}).get("Status"),
            "image_id": details["Image"], "image": details["Config"]["Image"], "created": details["Created"]}
        if not status["Running"] or status.get("Health", {}).get("Status", "healthy") != "healthy":
            raise RuntimeError("Container is not healthy: " + name)
        artifact = {"engine_a": "engine", "engine_b": "engine", "ingest": "ingest", "mcp": "mcp-demo", "admin": "admin.jar"}.get(service)
        if artifact:
            executable = "/app/admin.jar" if service == "admin" else "/proc/1/exe"
            digest = run("docker", "exec", name, "sha256sum", executable, timeout=30).split()[0]
            if digest != expected_hashes[artifact]:
                raise ValueError("Running artifact differs from recorded build: " + service)
            observations["containers"][service]["artifact_sha256"] = digest
        if service in ("engine_a", "engine_b") and state.get("mcp_stdio_command"):
            if state["mcp_stdio_command"] != "/app/mcp-demo":
                raise ValueError("Unexpected verification stdio command")
            digest = run("docker", "exec", name, "sha256sum", "/app/mcp-demo", timeout=30).split()[0]
            if digest != expected_hashes["mcp-demo"]:
                raise ValueError("Engine stdio artifact differs from recorded build: " + service)
            observations["containers"][service]["mcp_stdio_sha256"] = digest
    for service, path in (("admin", "/actuator/health"), ("engine_a", "/readyz"), ("engine_b", "/readyz"), ("ingest", "/healthz"), ("fixture", "/healthz")):
        with urllib.request.urlopen(state["urls"][service] + path, timeout=10) as response:
            body = response.read().decode("utf-8")
            if response.status != 200:
                raise RuntimeError("Unhealthy endpoint " + service)
        if service.startswith("engine_") and json.loads(body).get("status") != "ready":
            raise RuntimeError("Engine readiness response was not ready")
        if service == "admin" and json.loads(body).get("status") != "UP":
            raise RuntimeError("Admin health response was not UP")
        observations["health"][service] = body
    with socket.create_connection(("127.0.0.1", state["ports"]["mcp"]), timeout=5):
        observations["health"]["mcp"] = "TCP reachable"
    observations["docker_version"] = run("docker", "version", "--format", "{{json .}}", timeout=30)
    write_json(state_path.parent / "doctor.json", observations)
    return observations


def capture(state, state_path):
    directory = state_path.parent / ("capture-" + datetime.datetime.now().strftime("%Y%m%d-%H%M%S-%f"))
    directory.mkdir()
    write_json(directory / "state.json", state)
    manifest_path = pathlib.Path(state["binaries"]) / "manifest.json"
    if manifest_path.is_file():
        (directory / "binary-manifest.json").write_bytes(manifest_path.read_bytes())
    errors, images = [], {}
    for service, name in state["containers"].items():
        try:
            details = inspect_owned(name, state["id"], missing_ok=True)
            if details is None:
                continue
            write_json(directory / (service + "-inspect.json"), details)
            images[service] = json.loads(run("docker", "image", "inspect", details["Image"], timeout=30))[0]
            logs = subprocess.run(["docker", "logs", "--timestamps", name], stdout=subprocess.PIPE, stderr=subprocess.STDOUT,
                                  timeout=30, encoding="utf-8", errors="replace")
            (directory / (service + ".log")).write_text(logs.stdout, encoding="utf-8")
            if logs.returncode:
                raise RuntimeError("docker logs failed for " + name)
        except Exception as error:
            errors.append(service + ": " + str(error))
    write_json(directory / "images.json", images)
    write_json(directory / "summary.json", {"id": state["id"], "at": now(), "errors": errors})
    if errors:
        raise RuntimeError("Capture incomplete: " + "; ".join(errors))
    return str(directory)


def cleanup(state, state_path):
    # Inspect the complete set before the first mutation. A forged state cannot
    # cause partial deletion when any extant resource has a different label.
    owned = []
    for name in state["containers"].values():
        details = inspect_owned(name, state["id"], missing_ok=True)
        if details is not None:
            owned.append(details["Id"])
    network = inspect_owned(state["network"], state["id"], kind="network", missing_ok=True)
    errors = []
    for identifier in reversed(owned):
        try:
            inspect_owned(identifier, state["id"])
            run("docker", "container", "rm", "--force", "--volumes", identifier, timeout=60)
        except Exception as error:
            errors.append(str(error))
    if network is not None:
        try:
            inspect_owned(network["Id"], state["id"], kind="network")
            run("docker", "network", "rm", network["Id"], timeout=30)
        except Exception as error:
            errors.append(str(error))
    state["phase"] = "cleanup_failed" if errors else "cleaned"
    state["cleaned_at"] = now()
    write_json(state_path, state)
    if errors:
        raise RuntimeError("Cleanup incomplete: " + "; ".join(errors))


def launch(state_path, binaries):
    if state_path.exists():
        state = load_state(state_path)
        if state["phase"] == "ready":
            doctor(state, state_path)
            return state
        raise ValueError("State already exists in phase {}; use a new evidence directory".format(state["phase"]))
    repository = pathlib.Path(__file__).resolve().parents[2]
    for name in ("engine", "ingest", "mcp-demo", "admin.jar"):
        if not (binaries / name).is_file():
            raise ValueError("Required verified binary is missing: " + str(binaries / name))
    commit = run("git", "-C", str(repository), "rev-parse", "HEAD", timeout=30)
    binary_manifest(binaries, commit)
    for source in (repository / "deploy/init.sql", repository / "scripts/verification/provider_fixture.py"):
        if not source.is_file():
            raise ValueError("Required stack fixture is missing: " + str(source))
    state_path.parent.mkdir(parents=True, exist_ok=True)
    # This stage owns no containers or networks. Propagate failures directly,
    # preserving preparation evidence without pretending cleanup was needed.
    prepare_images(state_path.parent)
    identifier = str(uuid.uuid4())
    prefix = "aegis-e2e-" + identifier[:12]
    state = {"id": identifier, "commit": commit,
        "created_at": now(), "containers": {service: prefix + "-" + service.replace("_", "-") for service in SERVICES},
        "urls": {}, "ports": {}, "compose_file": str(state_path.parent / "compose.json"), "phase": "launching",
        "network": prefix + "-net", "project": prefix, "binaries": str(binaries), "repository": str(repository),
        "mcp_stdio_command": "/app/mcp-demo"}
    write_json(state_path, state)
    write_json(pathlib.Path(state["compose_file"]), compose_document(state, repository, binaries))
    try:
        run("docker", "compose", "-f", state["compose_file"], "config", "--quiet", timeout=30)
        output = run("docker", "compose", "-f", state["compose_file"], "up", "--detach", "--wait", "--wait-timeout", "240", "--pull", "never", timeout=300)
        (state_path.parent / "launch.log").write_text(output, encoding="utf-8")
        resolve_ports(state)
        write_json(state_path, state)
        doctor(state, state_path)
        state["phase"] = "ready"
        state["ready_at"] = now()
        write_json(state_path, state)
        return state
    except Exception as error:
        state["phase"] = "launch_failed"
        state["error"] = str(error)
        write_json(state_path, state)
        recovery_errors = []
        for action in (capture, cleanup):
            try:
                action(state, state_path)
            except Exception as recovery_error:
                recovery_errors.append(str(recovery_error))
        raise RuntimeError("Launch failed: {}. Recovery errors: {}".format(error, recovery_errors)) from error


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("action", choices=("launch", "doctor", "capture", "cleanup"))
    parser.add_argument("--state", required=True)
    parser.add_argument("--binaries")
    args = parser.parse_args()
    state_path = absolute_path(args.state)
    if args.action == "launch":
        if not args.binaries:
            parser.error("launch requires --binaries")
        result = launch(state_path, absolute_path(args.binaries))
    else:
        state = load_state(state_path)
        result = {"doctor": doctor, "capture": capture, "cleanup": cleanup}[args.action](state, state_path)
    print(json.dumps(result, ensure_ascii=False, indent=2))


if __name__ == "__main__":
    sys.stdout.reconfigure(encoding="utf-8")
    sys.stderr.reconfigure(encoding="utf-8")
    try:
        main()
    except Exception as error:
        print("ERROR " + str(error), file=sys.stderr)
        sys.exit(1)
