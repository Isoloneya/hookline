import argparse
import json
import sys
import urllib.error
import urllib.request


def send_event(base_url, api_key, event_type, payload, idempotency_key=None):
    body = {"type": event_type, "payload": payload}
    if idempotency_key:
        body["idempotency_key"] = idempotency_key
    request = urllib.request.Request(
        f"{base_url.rstrip('/')}/api/v1/events",
        data=json.dumps(body).encode(),
        headers={"Content-Type": "application/json", "Authorization": f"Bearer {api_key}"},
        method="POST",
    )
    try:
        with urllib.request.urlopen(request, timeout=10) as response:
            return response.status, json.loads(response.read())
    except urllib.error.HTTPError as error:
        return error.code, json.loads(error.read() or b"{}")


def main(argv=None):
    parser = argparse.ArgumentParser(prog="hooklinectl")
    commands = parser.add_subparsers(dest="command", required=True)
    send = commands.add_parser("send", help="send an event")
    send.add_argument("--url", required=True)
    send.add_argument("--key", required=True)
    send.add_argument("--type", required=True)
    send.add_argument("--payload", default="{}")
    send.add_argument("--idempotency-key")
    args = parser.parse_args(argv)

    try:
        payload = json.loads(args.payload)
    except json.JSONDecodeError as error:
        parser.exit(2, f"error: payload is not valid JSON: {error}\n")
    status, result = send_event(args.url, args.key, args.type, payload, args.idempotency_key)
    print(json.dumps(result, ensure_ascii=False, indent=2))
    return 0 if 200 <= status < 300 else 1


if __name__ == "__main__":
    sys.exit(main())
