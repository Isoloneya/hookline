#!/usr/bin/env python3
"""Перевіряє, що відповіді працюючого API відповідають схемам з api/openapi.json.

Запуск (API, воркер і база мають працювати, а ADMIN_EMAIL/ADMIN_PASSWORD вказувати на адміністратора):
    python3 tools/contract_check.py http://127.0.0.1:8080
"""
import http.cookiejar
import json
import warnings
import os
import sys
import urllib.error
import urllib.request

warnings.filterwarnings("ignore", category=DeprecationWarning)
from jsonschema import Draft4Validator, RefResolver  # noqa: E402

BASE = (sys.argv[1] if len(sys.argv) > 1 else "http://127.0.0.1:8080").rstrip("/")
SPEC_FILE = os.path.join(os.path.dirname(__file__), "..", "api", "openapi.json")
def to_draft4(schema):
    """OpenAPI 3.0 -> JSON Schema draft 4: nullable стає дозволом на null."""
    if isinstance(schema, dict):
        converted = {key: to_draft4(value) for key, value in schema.items()}
        if converted.pop("nullable", False) and "type" in converted:
            converted["type"] = [converted["type"], "null"]
            converted.pop("format", None) if converted["type"][0] != "string" else None
        return converted
    if isinstance(schema, list):
        return [to_draft4(item) for item in schema]
    return schema


# Конвертуємо весь документ, щоб $ref теж розгортались уже без OpenAPI-специфічного nullable.
SPEC = to_draft4(json.load(open(SPEC_FILE, encoding="utf-8")))
RESOLVER = RefResolver.from_schema(SPEC)
jar = http.cookiejar.CookieJar()
opener = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(jar))
failures = []
checked = 0


def schema_for(method, template, status):
    operation = SPEC["paths"][template][method.lower()]
    response = operation["responses"].get(str(status))
    if response is None:
        return None, f"status {status} is not documented for {method} {template}"
    content = response.get("content", {}).get("application/json")
    return (content["schema"] if content else {}), None


def call(method, template, path, body=None, expect=200, auth=None, csrf=True):
    global checked
    data = json.dumps(body).encode() if body is not None else None
    request = urllib.request.Request(BASE + path, data=data, method=method)
    if data is not None:
        request.add_header("Content-Type", "application/json")
    if csrf and method != "GET":
        request.add_header("X-Requested-With", "hookline")
    if auth:
        request.add_header("Authorization", f"Bearer {auth}")
    try:
        with opener.open(request) as response:
            status, text = response.status, response.read().decode()
    except urllib.error.HTTPError as error:
        status, text = error.code, error.read().decode()
    label = f"{method} {path}"
    if status != expect:
        failures.append(f"{label}: expected {expect}, got {status}: {text[:200]}")
        return None
    schema, problem = schema_for(method, template, status)
    if problem:
        failures.append(f"{label}: {problem}")
        return None
    payload = json.loads(text) if text else None
    if schema:
        errors = list(Draft4Validator(schema, resolver=RESOLVER).iter_errors(payload))
        for error in errors[:3]:
            failures.append(f"{label}: response does not match the schema: {error.message} at /{'/'.join(map(str, error.path))}")
    checked += 1
    return payload


call("POST", "/api/v1/auth/login", "/api/v1/auth/login",
     {"email": os.environ.get("ADMIN_EMAIL", "admin@example.com"), "password": os.environ.get("ADMIN_PASSWORD", "password123")})

key = call("POST", "/api/v1/api-keys", "/api/v1/api-keys", {"name": "contract"}, 201)
call("POST", "/api/v1/api-keys", "/api/v1/api-keys", {"name": " "}, 422)
call("GET", "/api/v1/api-keys", "/api/v1/api-keys")
call("PATCH", "/api/v1/api-keys/{id}", f"/api/v1/api-keys/{key['id']}", {"is_active": True})
call("PATCH", "/api/v1/api-keys/{id}", "/api/v1/api-keys/9999", {"is_active": True}, 404)

ok_endpoint = call("POST", "/api/v1/endpoints", "/api/v1/endpoints",
                   {"url": "http://127.0.0.1:19100/hook", "description": "ok", "event_types": ["order.paid"]}, 201)
bad_endpoint = call("POST", "/api/v1/endpoints", "/api/v1/endpoints",
                    {"url": "http://127.0.0.1:19999/none", "event_types": ["order.paid"]}, 201)
call("POST", "/api/v1/endpoints", "/api/v1/endpoints", {"url": "ftp://x", "event_types": ["a"]}, 422)
call("GET", "/api/v1/endpoints", "/api/v1/endpoints?is_active=true&page=1&page_size=5")
call("GET", "/api/v1/endpoints/{id}", f"/api/v1/endpoints/{ok_endpoint['id']}")
call("GET", "/api/v1/endpoints/{id}", "/api/v1/endpoints/9999", expect=404)
call("PATCH", "/api/v1/endpoints/{id}", f"/api/v1/endpoints/{ok_endpoint['id']}", {"description": "changed"})
call("POST", "/api/v1/endpoints/{id}/rotate-secret", f"/api/v1/endpoints/{ok_endpoint['id']}/rotate-secret")

event = call("POST", "/api/v1/events", "/api/v1/events", {"type": "order.paid", "payload": {"id": 1}}, 201, auth=key["key"], csrf=False)
import time
time.sleep(2.5)

listing = call("GET", "/api/v1/deliveries", "/api/v1/deliveries?page_size=50")
call("GET", "/api/v1/deliveries", f"/api/v1/deliveries?status=failed&endpoint_id={bad_endpoint['id']}&event_type=order.paid&from=2020-01-01T00:00:00Z")
call("GET", "/api/v1/deliveries", "/api/v1/deliveries?status=nonsense", expect=422)
failed = next(item for item in listing["items"] if item["endpoint_id"] == bad_endpoint["id"])
delivered = next(item for item in listing["items"] if item["endpoint_id"] == ok_endpoint["id"])
call("GET", "/api/v1/deliveries/{id}", f"/api/v1/deliveries/{failed['id']}")
call("GET", "/api/v1/deliveries/{id}", "/api/v1/deliveries/9999", expect=404)
call("POST", "/api/v1/deliveries/{id}/retry", f"/api/v1/deliveries/{failed['id']}/retry")
call("POST", "/api/v1/deliveries/{id}/retry", f"/api/v1/deliveries/{delivered['id']}/retry", expect=409)
call("POST", "/api/v1/deliveries/{id}/retry", "/api/v1/deliveries/9999/retry", expect=404)
call("GET", "/api/v1/dashboard", "/api/v1/dashboard")
call("GET", "/api/v1/audit-log", "/api/v1/audit-log?entity_type=endpoint&page_size=5")
call("GET", "/api/v1/audit-log", "/api/v1/audit-log?actor_id=abc", expect=422)

print(f"{checked} responses checked against api/openapi.json")
if failures:
    print("\nCONTRACT VIOLATIONS:")
    for failure in failures:
        print(" -", failure)
    sys.exit(1)
print("all responses match the documented contract")
