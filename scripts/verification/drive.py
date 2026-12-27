"""Exercise public Aegis HTTP journeys against a labelled disposable stack."""

import argparse
import concurrent.futures
import json
from pathlib import Path
import re
import subprocess
import time
import urllib.error
import urllib.request
import uuid


def require(condition, message):
    if not condition:
        raise AssertionError(message)


def events_from_lines(lines):
    event = {"event": "message", "data": [], "id": None}
    for raw in lines:
        line = raw.decode("utf-8").rstrip("\r\n") if isinstance(raw, bytes) else raw.rstrip("\r\n")
        if not line:
            if event["data"]:
                yield {**event, "data": json.loads("\n".join(event["data"]))}
            event = {"event": "message", "data": [], "id": None}
            continue
        if line.startswith(":"):
            continue
        field, _, value = line.partition(":")
        value = value[1:] if value.startswith(" ") else value
        if field == "data":
            event["data"].append(value)
        elif field == "event":
            event["event"] = value
        elif field == "id":
            event["id"] = int(value) if value else None


class Driver:
    def __init__(self, state_path):
        self.state_path = Path(state_path).resolve()
        self.state = json.loads(self.state_path.read_text(encoding="utf-8-sig"))
        self.directory = self.state_path.parent / ("journeys-" + time.strftime("%Y%m%d-%H%M%S"))
        self.directory.mkdir(parents=True, exist_ok=False)
        self.base = self.state["urls"]["admin"].rstrip("/")
        self.tokens = {}
        self.actions = []
        self.results = []
        self.prefix = "verify-" + uuid.uuid4().hex[:10]

    def save(self):
        (self.directory / "actions.json").write_text(json.dumps(self.actions, ensure_ascii=False, indent=2), encoding="utf-8")
        (self.directory / "results.json").write_text(json.dumps({"commit": self.state["commit"], "stack_id": self.state["id"],
            "features": self.results}, ensure_ascii=False, indent=2), encoding="utf-8")

    def api(self, method, path, body=None, role="admin", expected=200):
        headers = {"Content-Type": "application/json"}
        if role in self.tokens:
            headers["Authorization"] = "Bearer " + self.tokens[role]
        request = urllib.request.Request(self.base + path, data=json.dumps(body).encode() if body is not None else None,
                                         headers=headers, method=method)
        started = time.monotonic()
        try:
            with urllib.request.urlopen(request, timeout=30) as response:
                status, raw = response.status, response.read().decode("utf-8")
        except urllib.error.HTTPError as exc:
            status, raw = exc.code, exc.read().decode("utf-8")
        value = json.loads(raw) if raw else None
        # Authentication responses contain disposable JWTs and are deliberately redacted.
        self.actions.append({"method": method, "path": path, "role": role, "request": body if "/auth/" not in path else {"username": role},
                             "status": status, "response": value if "/auth/" not in path else {"redacted": True},
                             "elapsed_ms": round((time.monotonic() - started) * 1000, 2)})
        require(status == expected, f"{method} {path} expected {expected}, received {status}: {raw}")
        return value

    def login(self):
        for role in ("admin", "developer", "viewer"):
            response = self.api("POST", "/api/v1/auth/token", {"username": role, "password": role}, role=role)
            self.tokens[role] = response["access_token"]

    def docker(self, *arguments):
        completed = subprocess.run(["docker", *arguments], check=True, timeout=90, capture_output=True, text=True, encoding="utf-8")
        output = completed.stdout + completed.stderr if arguments and arguments[0] == "logs" else completed.stdout
        return output.strip()

    def owned_container(self, service):
        name = self.state["containers"][service]
        details = json.loads(self.docker("inspect", name))[0]
        require(details["Config"]["Labels"].get("aegis.verify.id") == self.state["id"], "container ownership label mismatch")
        return name

    def sql(self, query):
        require(query.lstrip().upper().startswith("SELECT "), "verification evidence SQL must be read-only SELECT")
        result = self.docker("exec", "--env", "PGOPTIONS=-c default_transaction_read_only=on", self.owned_container("postgres"),
                             "psql", "-U", "verify", "-d", "aegis_verify", "-At", "-c", query)
        self.actions.append({"evidence": "read-only PostgreSQL observation", "query": query, "result": result})
        return result

    def wait(self, description, predicate, timeout=60):
        deadline = time.monotonic() + timeout
        while time.monotonic() < deadline:
            value = predicate()
            if value:
                return value
            time.sleep(0.3)
        raise AssertionError("timed out waiting for " + description)

    def create_agent(self, suffix, **overrides):
        body = {"name": self.prefix + "-" + suffix, "systemPrompt": "verification-system-" + suffix, "model": "verification-model",
                "temperature": 0, "toolIds": [], "kbIds": [], "mcpServers": [], "mode": "single", "maxIterations": 5}
        body.update(overrides)
        agent = self.api("POST", "/api/v1/agents", body)
        published = self.api("POST", f"/api/v1/agents/{agent['id']}/publish", {"version": 1})
        require(published["status"] == "published", "agent was not published")
        return agent["id"]

    def chat(self, agent, message, *, body=None, on_event=None, terminal="done", role="admin", require_session=True):
        payload = {"agentId": agent, "message": message, "requestId": self.prefix + "-" + uuid.uuid4().hex}
        payload.update(body or {})
        request = urllib.request.Request(self.base + "/api/v1/chat", data=json.dumps(payload).encode(), method="POST",
            headers={"Content-Type": "application/json", "Accept": "text/event-stream", "Authorization": "Bearer " + self.tokens[role]})
        events = []
        started = time.monotonic()
        try:
            with urllib.request.urlopen(request, timeout=100) as response:
                require(response.status == 200, "chat HTTP request failed")
                for event in events_from_lines(response):
                    events.append(event)
                    if on_event:
                        on_event(event, events)
        finally:
            self.actions.append({"method": "POST", "path": "/api/v1/chat", "role": role, "request": payload,
                                 "events": events, "elapsed_ms": round((time.monotonic() - started) * 1000, 2)})
        sequence = [event["id"] for event in events if event["id"] is not None]
        require(sequence == sorted(set(sequence)), f"SSE sequence is duplicated or out of order: {sequence}")
        if require_session:
            require(any(event["event"] == "session" for event in events), "first-session metadata missing")
        if terminal:
            require(any(event["event"] == terminal for event in events), f"missing terminal {terminal}: {events}")
            if terminal == "error":
                require(not any(event["event"] == "done" for event in events), "failed stream also reported success")
        return events, payload

    @staticmethod
    def event(events, kind):
        return next(event["data"] for event in events if event["event"] == kind)

    def auth_rbac(self):
        self.api("GET", "/api/v1/agents", role="anonymous", expected=401)
        self.api("GET", "/api/v1/agents", role="viewer")
        self.api("POST", "/api/v1/agents", {"name": self.prefix + "-forbidden"}, role="viewer", expected=403)
        self.api("POST", "/api/v1/auth/token", {"username": "admin", "password": "wrong"}, role="anonymous", expected=401)
        require(self.sql(f"SELECT count(*) FROM agents WHERE name='{self.prefix}-forbidden'") == "0", "denied write reached database")

    def agent_versioning(self):
        agent = self.create_agent("versions")
        def update(index):
            return self.api("PUT", f"/api/v1/agents/{agent}", {"systemPrompt": f"version-{index}"})
        with concurrent.futures.ThreadPoolExecutor(max_workers=4) as pool:
            versions = list(pool.map(update, range(4)))
        require(sorted(v["version"] for v in versions) == [2, 3, 4, 5], "concurrent versions were lost")
        with concurrent.futures.ThreadPoolExecutor(max_workers=2) as pool:
            list(pool.map(lambda version: self.api("POST", f"/api/v1/agents/{agent}/publish", {"version": version}), [4, 5]))
        records = self.api("GET", f"/api/v1/agents/{agent}/versions")
        require(len(records) == 5 and sum(v["status"] == "published" for v in records) == 1, "publication invariant failed")

    def session_access(self):
        agent = self.create_agent("session-access")
        events, _ = self.chat(agent, "admin owned session " + self.prefix)
        session = self.event(events, "session")["session_id"]
        count = self.sql(f"SELECT count(*) FROM messages WHERE session_id='{session}'")
        self.api("POST", f"/api/v1/sessions/{session}/cancel", {}, role="developer", expected=403)
        self.api("POST", "/api/v1/chat/confirm", {"sessionId": session, "callId": "forbidden", "approved": True}, role="developer", expected=403)
        denied, _ = self.chat(agent, "forbidden continuation", body={"sessionId": session, "userId": "admin"}, role="developer",
                              terminal="error", require_session=False)
        require(self.event(denied, "error")["code"] == "FORBIDDEN", "cross-owner chat was accepted")
        require(self.sql(f"SELECT count(*) FROM messages WHERE session_id='{session}'") == count, "denied session continuation changed transcript")
        own, _ = self.chat(agent, "developer owned session " + self.prefix, body={"userId": "admin"}, role="developer")
        developer_session = self.event(own, "session")["session_id"]
        require(self.sql(f"SELECT user_id FROM sessions WHERE id='{developer_session}'") == "developer", "client userId spoofed session owner")
        self.api("POST", f"/api/v1/sessions/{developer_session}/cancel", {}, role="admin")
        self.api("POST", f"/api/v1/sessions/{self.prefix}-unknown/cancel", {}, role="admin", expected=404)

    def chat_replay(self):
        agent = self.create_agent("calculator", toolIds=[1])
        original = "[calc] verification calculate 6*7"
        events, request = self.chat(agent, original)
        require("42" in json.dumps(self.event(events, "tool_result")), "calculator result missing")
        done = self.event(events, "done")
        require("42" in done["final_answer"], "final answer did not contain actual observation")
        session = self.event(events, "session")["session_id"]
        run_id = done["run_id"]
        count = self.sql(f"SELECT count(*) FROM messages WHERE session_id='{session}'")
        user_count = self.sql(f"SELECT count(*) FROM messages WHERE session_id='{session}' AND role='user'")
        assistant_count = self.sql(f"SELECT count(*) FROM messages WHERE session_id='{session}' AND role='assistant'")
        cutoff = next(event["id"] for event in events if event["event"] == "tool_call")
        replay, _ = self.chat(agent, "replacement input must not run", body={"requestId": request["requestId"], "sessionId": session,
            "runId": run_id, "resumeFromSeq": cutoff})
        require(all(event["id"] is None or event["id"] > cutoff for event in replay), "resume returned an old event")
        require(self.event(replay, "done")["final_answer"] == done["final_answer"], "terminal retry re-executed")
        require(self.sql(f"SELECT count(*) FROM messages WHERE session_id='{session}'") == count, "resume duplicated transcript")
        require(self.sql(f"SELECT status FROM agent_runs WHERE id='{run_id}'") == "SUCCEEDED", "run not durably successful")
        done_seq = next(event["id"] for event in events if event["event"] == "done")
        for terminal_cutoff in (done_seq, done_seq + 10):
            suffix, _ = self.chat(agent, "terminal replay must not execute", body={"requestId": request["requestId"],
                "sessionId": session, "runId": run_id, "resumeFromSeq": terminal_cutoff}, terminal="stream_complete")
            require(not any(event["id"] is not None for event in suffix), "terminal cutoff returned a persisted event")
            require(not any(event["event"] in ("done", "error", "token") for event in suffix), "terminal suffix changed business result")
            require(self.sql(f"SELECT count(*) FROM messages WHERE session_id='{session}'") == count, "terminal cutoff duplicated transcript")

        replacement = "zero-cutoff replacement must not replace the first request " + self.prefix
        persisted = [event for event in events if event["id"] is not None]
        for message in (original, replacement):
            retry = {"requestId": request["requestId"], "sessionId": session, "resumeFromSeq": 0}
            if message == replacement:
                retry["runId"] = run_id
            replay, _ = self.chat(agent, message, body=retry)
            require([event for event in replay if event["id"] is not None] == persisted, "zero-cutoff replay changed the full persisted event stream")
            repeated = self.event(replay, "done")
            require(repeated["run_id"] == run_id and repeated["final_answer"] == done["final_answer"], "zero-cutoff replay changed run or answer")
            observed = (self.sql(f"SELECT count(*) FROM messages WHERE session_id='{session}'"),
                self.sql(f"SELECT count(*) FROM messages WHERE session_id='{session}' AND role='user'"),
                self.sql(f"SELECT count(*) FROM messages WHERE session_id='{session}' AND role='assistant'"))
            self.actions.append({"evidence": "zero-cutoff transcript counts", "message": message,
                "expected": [count, user_count, assistant_count], "observed": observed})
            require(observed == (count, user_count, assistant_count), "zero-cutoff replay duplicated transcript total/user/assistant messages")

        followup = "history after zero-cutoff replay " + self.prefix
        self.chat(agent, followup, body={"sessionId": session})
        with urllib.request.urlopen(self.state["urls"]["fixture"] + "/observations", timeout=5) as response:
            observations = json.load(response)
        calls = [call for call in observations["requests"] if any(message.get("role") == "user" and message.get("content") == followup
                 for message in call["messages"])]
        require(calls, "follow-up production model request was not observed")
        messages = calls[-1]["messages"]
        require(sum(message.get("role") == "user" and message.get("content") == original for message in messages) == 1,
                "zero-cutoff retry duplicated the original user in model history")
        require(not any(message.get("role") == "user" and message.get("content") == replacement for message in messages),
                "zero-cutoff retry changed the first request text")
        tool_call = self.event(events, "tool_call")
        tool_result = self.event(events, "tool_result")
        call_id = tool_call["call_id"]
        prior_calls = [(index, call) for index, message in enumerate(messages) if message.get("role") == "assistant"
                       for call in message.get("tool_calls", []) if call.get("id") == call_id]
        prior_results = [(index, message) for index, message in enumerate(messages) if message.get("role") == "tool"
                         and message.get("tool_call_id") == call_id]
        require(len(prior_calls) == 1 and len(prior_results) == 1, "historical tool call/result history is incomplete or duplicated")
        call_index, call = prior_calls[0]
        result_index, result = prior_results[0]
        arguments = call.get("function", {}).get("arguments")
        arguments = json.loads(arguments) if isinstance(arguments, str) else arguments
        require(call.get("function", {}).get("name") == tool_call["tool"] and arguments == tool_call["arguments"],
                "historical tool call arguments changed")
        require(result.get("content") == tool_result["result"] and call_index < result_index,
                "historical tool result history changed or is out of order")
        require(any(index > result_index and message.get("role") == "assistant" and message.get("content") == done["final_answer"]
                    for index, message in enumerate(messages)), "historical assistant answer was lost")
        self.actions.append({"evidence": "zero-cutoff replay preserved transcript and tool history", "run_id": run_id,
                             "request_id": request["requestId"], "messages": messages})

    def knowledge(self):
        kb = self.api("POST", "/api/v1/knowledge-bases", {"name": self.prefix + "-knowledge"})
        path = f"/api/v1/knowledge-bases/{kb['id']}/documents"
        document = {"title": "verification source", "source": "verification://source", "contentType": "markdown", "externalId": self.prefix,
                    "content": "# Verification\n\nverification nebula copper lantern is the verified retrieval phrase."}
        uploaded = self.api("POST", path, document)
        doc_id = uploaded["id"]
        self.wait("Kafka ingestion and embeddings", lambda: self.api("GET", path + f"/{doc_id}")["status"] == "done", timeout=90)
        require(int(self.sql(f"SELECT count(*) FROM kb_chunks WHERE doc_id={doc_id} AND embedding IS NOT NULL")) > 0, "no persisted vectors")
        agent = self.create_agent("rag", kbIds=[kb["id"]])
        events, _ = self.chat(agent, "[rag] verification nebula copper lantern")
        require("verification://source" in json.dumps(self.event(events, "tool_result")), "RAG source citation missing")
        document["content"] = "# Updated\n\nverification nebula copper lantern revision two replaces the first generation."
        updated = self.api("POST", path, document)
        require(updated["id"] == doc_id, "externalId update created duplicate document")
        self.wait("updated chunk generation", lambda: "revision two" in self.sql(f"SELECT string_agg(content,' ') FROM kb_chunks WHERE doc_id={doc_id}")
                  and self.api("GET", path + f"/{doc_id}")["status"] == "done", timeout=90)
        require(self.sql(f"SELECT count(*) FROM kb_documents WHERE kb_id={kb['id']} AND external_id='{self.prefix}'") == "1", "duplicate externalId")

    def supervisor_mcp(self):
        worker = self.create_agent("worker", toolIds=[1])
        supervisor = self.create_agent("supervisor", mode="supervisor", workers=[{"name": "arithmetic", "agent_id": str(worker)}])
        events, _ = self.chat(supervisor, "[supervisor] delegate arithmetic")
        require("42" in self.event(events, "done")["final_answer"], "supervisor lost worker observation")
        versions = self.api("GET", f"/api/v1/agents/{supervisor}/versions")
        frozen = json.loads(versions[0]["workers"]) if isinstance(versions[0]["workers"], str) else versions[0]["workers"]
        require(frozen[0].get("definition") and frozen[0].get("agent_version") == 1, "worker definition was not frozen")
        private_name = self.prefix + "-mcp-http-private"
        self.register_mcp({"name": private_name, "transport": "streamable_http", "endpoint": "http://mcp:18080", "status": "active"})
        for service in ("engine_a", "engine_b"):
            rejected = self.wait("private HTTP MCP rejection on " + service,
                lambda service=service: self.mcp_log(service, "mcp_apply_spec_failed", private_name), timeout=30)
            require("禁止访问内网地址" in rejected, "private HTTP MCP failed without an SSRF rejection")
            require(not self.mcp_log(service, "mcp_attached", private_name), "private HTTP MCP bypassed SSRF guard")
            self.actions.append({"evidence": "MCP private HTTP rejected", "service": service, "server": private_name, "log": rejected})

        name = self.prefix + "-mcp-stdio"
        require(self.state.get("mcp_stdio_command") == "/app/mcp-demo", "verification stack must include a manifest-verified stdio binary")
        self.register_mcp({"name": name, "transport": "stdio", "endpoint": "/app/mcp-demo", "args": ["-mode=stdio"], "status": "active"})
        # mcp_attached is emitted only after a real MCP tools/list installs the tools.
        for service in ("engine_a", "engine_b"):
            attached = self.wait("stdio MCP tools/list on " + service,
                lambda service=service: self.mcp_log(service, "mcp_attached", name), timeout=30)
            require("tools=2" in attached and "transport=stdio" in attached, "stdio MCP tool catalog is incomplete")
            self.actions.append({"evidence": "MCP stdio tools/list completed", "service": service, "server": name, "log": attached})
        agent = self.create_agent("mcp", mcpServers=[name])
        events, _ = self.chat(agent, "[mcp] echo verification")
        require("verification-mcp-echo" in json.dumps(self.event(events, "tool_result")), "MCP call result missing")

    def register_mcp(self, configuration):
        server = self.api("POST", "/api/v1/mcp-servers", configuration)
        identifier = int(server["id"])
        self.wait("MCP outbox publication for " + configuration["name"], lambda: self.sql(
            f"SELECT count(*) FROM outbox_events WHERE aggregate_type='mcp_server' AND aggregate_id='{identifier}' AND status='PUBLISHED'") == "1")
        value = self.docker("exec", self.owned_container("etcd"), "etcdctl", "--endpoints=http://localhost:2379",
            "get", "/agent-platform/mcp-servers/" + configuration["name"], "--print-value-only")
        observed = json.loads(value)
        require(all(observed.get(key) == expected for key, expected in configuration.items()), "MCP etcd catalog differs from public API configuration")
        self.actions.append({"evidence": "MCP Outbox published to etcd", "server_id": identifier, "configuration": observed})

    def mcp_log(self, service, message, server):
        logs = self.docker("logs", self.owned_container(service))
        for line in logs.splitlines():
            if re.search(r"(?:^|\s)msg=" + re.escape(message) + r"(?:\s|$)", line) and re.search(
                    r"(?:^|\s)server=" + re.escape(server) + r"(?:\s|$)", line):
                return line
        return ""

    def confirmation(self):
        name = "verify_confirm_" + uuid.uuid4().hex[:8]
        tool = self.api("POST", "/api/v1/tools", {"name": name, "description": "verification restricted network call", "type": "http",
            "schema": {"type": "object", "properties": {"value": {"type": "string"}}}, "endpoint": "http://fixture:8080/side-effect",
            "timeoutMs": 2000, "requiresConfirmation": True, "readOnly": False, "idempotencyKey": "verification"})
        self.wait("tool outbox publication", lambda: self.sql(f"SELECT count(*) FROM outbox_events WHERE aggregate_type='tool' AND aggregate_id='{tool['id']}' AND status='PUBLISHED'") == "1")
        agent = self.create_agent("confirm", toolIds=[tool["id"]])
        for decision in (False, True, None):
            current = {"session": None, "confirmations": 0}
            def respond(event, _events):
                if event["event"] == "session":
                    current["session"] = event["data"]["session_id"]
                if event["event"] == "confirm_request":
                    current["confirmations"] += 1
                    require(current["session"], "confirmation arrived before first-session metadata")
                    if decision is not None:
                        self.api("POST", "/api/v1/chat/confirm", {"sessionId": current["session"], "callId": event["data"]["call_id"],
                            "approved": decision, "reason": "verification decision"})
            events, _ = self.chat(agent, "[confirm] decision=" + str(decision), on_event=respond)
            require(current["confirmations"] == 1, "confirmation was not requested exactly once")
            result = json.dumps(self.event(events, "tool_result"), ensure_ascii=False)
            if decision is not True:
                require("denied" in result, "denied or timed-out tool executed")
            else:
                require("error" in result.lower() or "禁止" in result or "private" in result.lower(), "private fixture endpoint bypassed SSRF guard")
        with urllib.request.urlopen(self.state["urls"]["fixture"] + "/observations", timeout=5) as response:
            require(json.load(response)["side_effects"] == 0, "restricted side effect was executed")

    def failures_cancel(self):
        agent = self.create_agent("failures")
        for marker in ("[truncate]", "[api-error]"):
            events, _ = self.chat(agent, marker + " " + self.prefix, terminal="error")
            require(self.event(events, "error").get("code"), "upstream error lacks code")
        state = {"session": None, "cancelled": False}
        def cancel(event, _events):
            if event["event"] == "session":
                state["session"] = event["data"]["session_id"]
            if event["event"] == "token" and not state["cancelled"]:
                state["cancelled"] = True
                self.api("POST", f"/api/v1/sessions/{state['session']}/cancel", {})
        events, _ = self.chat(agent, "[slow] cancellation " + self.prefix, on_event=cancel, terminal="error")
        require(state["cancelled"], "cancel path was not exercised")

    def failover(self):
        agent = self.create_agent("failover")
        state = {"session": None, "killed": False, "run_id": None}
        victim = self.owned_container("engine_a")
        def kill_owner(event, _events):
            if event["event"] == "session":
                state["session"] = event["data"]["session_id"]
            if event["event"] == "token" and not state["killed"]:
                row = self.sql(f"SELECT id FROM agent_runs WHERE session_id='{state['session']}' ORDER BY created_at DESC LIMIT 1")
                require(row, "in-flight run missing")
                state["run_id"] = row
                owner = self.docker("exec", self.owned_container("redis"), "redis-cli", "get", "run:lease:" + row)
                details = json.loads(self.docker("inspect", victim))[0]
                owner_id = next(item.split("=", 1)[1] for item in details["Config"]["Env"] if item.startswith("ENGINE_OWNER_ID="))
                self.actions.append({"evidence": "actual owner lease before kill", "run_id": row, "lease": owner, "victim_owner_id": owner_id})
                require(owner.startswith(owner_id + ":"), "in-flight lease does not belong to the victim")
                self.docker("kill", victim)
                state["killed"] = True
                state["killed_at"] = time.monotonic()
        try:
            _interrupted, request = self.chat(agent, "[failover] " + self.prefix, on_event=kill_owner, terminal=None)
            require(state["killed"], "owner failure was not exercised")
            self.wait("survivor recovery", lambda: self.sql(f"SELECT status FROM agent_runs WHERE id='{state['run_id']}'") == "SUCCEEDED", timeout=60)
            row = self.sql(f"SELECT fencing_token || '|' || last_event_seq FROM agent_runs WHERE id='{state['run_id']}'")
            require(int(row.split("|")[0]) >= 2, "survivor did not acquire a new durable fencing token")
            self.actions.append({"evidence": "real owner loss recovery", "run_id": state["run_id"], "rto_seconds": round(time.monotonic() - state["killed_at"], 3), "durable_state": row})
        finally:
            self.docker("start", victim)
            self.refresh_engine_ports("engine_a")
            self.wait("restored engine", lambda: self.http_ready(self.state["urls"]["engine_a"] + "/readyz"), timeout=30)
        run_id, session = state["run_id"], state["session"]
        last_seq = int(row.split("|")[1])
        for _ in range(2):
            suffix, _ = self.chat(agent, "resume after real owner loss", body={"requestId": request["requestId"],
                "sessionId": session, "runId": run_id, "resumeFromSeq": last_seq}, terminal="stream_complete")
            require(not any(event["id"] is not None for event in suffix), "completed failover suffix replayed an event")
            require(self.sql(f"SELECT count(*) FROM messages WHERE session_id='{session}' AND role='assistant'") == "1",
                    "first recovery answer was lost or duplicated")
        answer = self.sql(f"SELECT content FROM messages WHERE session_id='{session}' AND role='assistant'")
        require(answer, "recovered transcript answer is empty")
        followup = "history after recovery " + self.prefix
        self.chat(agent, followup, body={"sessionId": session})
        with urllib.request.urlopen(self.state["urls"]["fixture"] + "/observations", timeout=5) as response:
            observations = json.load(response)
        calls = [call for call in observations["requests"] if any(message.get("role") == "user" and message.get("content") == followup
                 for message in call["messages"])]
        require(calls and any(message.get("role") == "assistant" and message.get("content") == answer
                for message in calls[-1]["messages"]), "next model request omitted recovered assistant history")
        self.actions.append({"evidence": "next production model request contains recovered assistant", "messages": calls[-1]["messages"]})

    def refresh_engine_ports(self, service):
        details = json.loads(self.docker("inspect", self.owned_container(service)))[0]
        for target, key in ((9091, service), (50051, service + "_grpc")):
            bindings = details["NetworkSettings"]["Ports"][str(target) + "/tcp"]
            require(bindings and bindings[0]["HostIp"] == "127.0.0.1", "restored port is not loopback-only")
            self.state["ports"][key] = int(bindings[0]["HostPort"])
        self.state["urls"][service] = "http://127.0.0.1:" + str(self.state["ports"][service])
        self.state["grpc_targets"][service] = "127.0.0.1:" + str(self.state["ports"][service + "_grpc"])
        temporary = self.state_path.with_suffix(".json.tmp")
        temporary.write_text(json.dumps(self.state, ensure_ascii=False, indent=2), encoding="utf-8")
        temporary.replace(self.state_path)
        self.actions.append({"evidence": "restored container port mapping", "service": service,
                             "http": self.state["urls"][service], "grpc": self.state["grpc_targets"][service]})

    @staticmethod
    def http_ready(url):
        try:
            with urllib.request.urlopen(url, timeout=2) as response:
                return json.load(response).get("status") == "ready"
        except (OSError, ValueError):
            return False

    def run(self, features):
        try:
            self.login()
            for name in features:
                started = time.monotonic()
                try:
                    getattr(self, name)()
                    self.results.append({"feature": name, "passed": True, "elapsed_seconds": round(time.monotonic() - started, 3)})
                    print("PASS " + name, flush=True)
                except Exception as exc:
                    self.results.append({"feature": name, "passed": False, "error": repr(exc)})
                    raise
                finally:
                    self.save()
        finally:
            self.save()


FEATURES = ["auth_rbac", "agent_versioning", "session_access", "chat_replay", "knowledge", "supervisor_mcp", "confirmation", "failures_cancel", "failover"]


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("--state", required=True)
    parser.add_argument("--feature", action="append", choices=FEATURES)
    args = parser.parse_args()
    driver = Driver(args.state)
    print("Evidence " + str(driver.directory), flush=True)
    driver.run(args.feature or FEATURES)
