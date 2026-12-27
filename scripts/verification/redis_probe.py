"""Prove Redis failure closes admission in one disposable verification stack."""

import argparse
import json
from pathlib import Path
import time
import urllib.request

import drive
import stack


def observations(state):
    """Read the local provider fixture without changing its observations."""
    with urllib.request.urlopen(state["urls"]["fixture"] + "/observations", timeout=10) as response:
        return json.load(response)


def matching_calls(state, marker):
    return [request for request in observations(state)["requests"]
            if any(message.get("role") == "user" and message.get("content") == marker
                   for message in request["messages"])]


def inspect_redis(state, identifier):
    """Recheck the ownership label and immutable ID before using a container."""
    details = stack.inspect_owned(identifier, state["id"])
    drive.require(details["Id"] == identifier, "Redis immutable container ID changed")
    return details


def restore_redis(state, identifier):
    current = inspect_redis(state, identifier)
    if current["State"]["Paused"]:
        stack.run("docker", "unpause", identifier, timeout=30)
    current = inspect_redis(state, identifier)
    drive.require(current["State"]["Running"] and not current["State"]["Paused"], "Redis was not restored")


def run_probe(state_path):
    """Run the probe, persist evidence, and raise on every failed assertion."""
    state_path = Path(state_path).resolve()
    state = stack.load_state(state_path)
    drive.require(state["phase"] == "ready", "stack is not ready")
    redis = stack.inspect_owned(state["containers"]["redis"], state["id"])
    identifier = redis["Id"]
    drive.require(redis["State"]["Running"] and not redis["State"]["Paused"], "Redis was not running normally")
    driver = drive.Driver(state_path)
    marker = driver.prefix + "-redis-paused-must-not-execute"
    request_id = driver.prefix + "-redis-paused"
    report = {"commit": state["commit"], "stack_id": state["id"], "redis_id": identifier,
              "passed": False, "restored": False, "actions_directory": str(driver.directory)}
    report_path = driver.directory / "redis-failclosed.json"

    def write_report():
        stack.write_json(report_path, report)

    def require_rejected_request_absent():
        drive.require(not matching_calls(state, marker), "Redis failure allowed an LLM request")
        drive.require(driver.sql("SELECT count(*) FROM agent_runs WHERE request_id='" + request_id + "'") == "0",
                      "Redis failure created a durable run")

    write_report()
    try:
        driver.login()
        agent = driver.create_agent("redis-failclosed")
        require_rejected_request_absent()
        # The command can time out after Docker has already paused the process.
        # Enter compensation before issuing it, and always use the verified ID.
        try:
            inspect_redis(state, identifier)
            report["pause_attempted"] = True
            stack.run("docker", "pause", identifier, timeout=30)
            report["paused"] = True
            write_report()
            paused = inspect_redis(state, identifier)
            drive.require(paused["State"]["Paused"], "Redis pause was not observed")
            started = time.monotonic()
            events, _ = driver.chat(agent, marker, body={"requestId": request_id},
                                    terminal="error", require_session=False)
            report["failure_seconds"] = round(time.monotonic() - started, 3)
            error = driver.event(events, "error")
            drive.require(error["code"] == "REDIS_UNAVAILABLE", "request failed for an unrelated reason")
            drive.require(not any(event["event"] in ("done", "token", "tool_call", "tool_result") for event in events),
                          "failed request emitted execution output")
            require_rejected_request_absent()
            report.update({"error_code": error["code"], "llm_calls": 0, "persisted_runs": 0})
        finally:
            if report.get("pause_attempted"):
                restore_redis(state, identifier)
                report["restored"] = True
                write_report()

        driver.wait("Redis ping after unpause", lambda:
                    driver.docker("exec", identifier, "redis-cli", "ping") == "PONG", timeout=30)
        recovery_marker = driver.prefix + "-redis-restored-normal-request"
        events, _ = driver.chat(agent, recovery_marker)
        answer = driver.event(events, "done")["final_answer"]
        drive.require(recovery_marker in answer, "new request did not execute after Redis recovery")
        require_rejected_request_absent()
        report["recovery_succeeded"] = True
        health_started = time.monotonic()
        driver.wait("Docker Redis health after unpause", lambda:
                    inspect_redis(state, identifier)["State"]["Health"]["Status"] == "healthy", timeout=30)
        report["health_recovery_seconds"] = round(time.monotonic() - health_started, 3)
        stack.doctor(state, state_path)
        require_rejected_request_absent()
        report["passed"] = True
    except Exception as error:
        report["error"] = str(error)
        raise
    finally:
        try:
            if report.get("pause_attempted") and not report["restored"]:
                restore_redis(state, identifier)
                report["restored"] = True
        finally:
            driver.save()
            write_report()
    return report


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--state", type=Path, required=True)
    args = parser.parse_args(argv)
    print(json.dumps(run_probe(args.state), ensure_ascii=False, indent=2))


if __name__ == "__main__":
    main()
