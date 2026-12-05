"""Import complete XiaoSeek model-proxy runs from HA's retained automation traces.

Set HA_URL and HA_TOKEN. Pass room=automation_id for each source. The default
reports counts only. --apply writes to the running xiaoseek_memory integration.
Requires websocket-client.
"""
import argparse
import json
import os
from urllib.parse import urlsplit, urlunsplit

import websocket


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("source", nargs="+", metavar="ROOM=AUTOMATION_ID")
    parser.add_argument("--apply", action="store_true")
    args = parser.parse_args()
    url = urlsplit(os.environ["HA_URL"])
    if url.scheme not in ("https", "http") or not url.hostname:
        parser.error("HA_URL must be the Home Assistant base URL")
    endpoint = urlunsplit(("wss" if url.scheme == "https" else "ws", url.netloc,
                           url.path.rstrip("/") + "/api/websocket", "", ""))
    ws = websocket.create_connection(endpoint, timeout=30)
    seq = 0

    def call(**payload):
        nonlocal seq
        seq += 1
        ws.send(json.dumps(dict(payload, id=seq)))
        reply = json.loads(ws.recv())
        if reply.get("id") != seq or not reply.get("success"):
            raise RuntimeError("HA rejected " + payload["type"])
        return reply.get("result")

    try:
        ws.recv()
        ws.send(json.dumps({"type": "auth", "access_token": os.environ["HA_TOKEN"]}))
        if json.loads(ws.recv()).get("type") != "auth_ok":
            raise RuntimeError("HA authentication failed")
        for source in args.source:
            room, separator, automation = source.partition("=")
            if not separator or not room or not automation:
                parser.error("Each source must be ROOM=AUTOMATION_ID")
            where = {"domain": "automation", "item_id": automation}
            runs = call(type="trace/list", **where)
            count = 0
            for run in runs:
                trace = call(type="trace/get", run_id=run["run_id"], **where)
                variables = {}
                for step in trace["trace"].values():
                    for change in step:
                        variables.update(change.get("changed_variables", {}))
                result = variables.get("result") or {}
                utterance = variables.get("utterance") or {}
                answer = result.get("response", {}).get("speech", {}).get("plain", {}).get("speech")
                question = utterance.get("question", variables.get("question"))
                turn = utterance.get("turn", variables.get("turn"))
                if not answer or not question or not turn:
                    continue
                if variables.get("route") not in ("deepseek", "chatgpt"):
                    continue
                if args.apply:
                    call(type="call_service", domain="xiaoseek_memory", service="remember",
                         service_data={"room": room, "turn": turn,
                         "model": variables["route"], "question": question,
                         "answer": answer, "created": run["timestamp"]["start"],
                         "conversation": (variables.get("response") or {}).get("thread")
                         or variables.get("next_thread") or result.get("conversation_id") or ""})
                count += 1
            print(f"{room}: {count} complete turns out of {len(runs)} retained traces")
    finally:
        ws.close()


if __name__ == "__main__":
    main()
