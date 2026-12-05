#!/usr/bin/env python3
"""Check the production login gate without credentials or challenge tokens."""

import http.client
import json
import sys

HOST = "clarin.naperu.cloud"


def request(method, path, payload=None):
    headers = {"Accept": "application/json", "Cache-Control": "no-cache"}
    data = None
    if payload is not None:
        data = json.dumps(payload).encode()
        headers.update({"Content-Type": "application/json", "Origin": "https://" + HOST})
    conn = http.client.HTTPSConnection(HOST, timeout=15)
    try:
        conn.request(method, path, body=data, headers=headers)
        response = conn.getresponse()
        return response.status, response.headers, response.read(1048576)
    finally:
        conn.close()


def verify():
    status, _, body = request("GET", "/api/public/security-config")
    config = json.loads(body)
    if status != 200 or not (config.get("success") is True and
                             config.get("login_enabled") is True and
                             config.get("login_turnstile_required") is True and
                             config.get("has_turnstile_secret") is True and
                             isinstance(config.get("turnstile_site_key"), str) and
                             config["turnstile_site_key"].strip()):
        raise ValueError("Incomplete public Turnstile configuration")

    status, headers, _ = request("GET", "/login")
    if status != 200 or "challenges.cloudflare.com" not in headers.get("Content-Security-Policy", ""):
        raise ValueError("Login page or challenge content policy unavailable")

    status, _, body = request("POST", "/api/auth/login",
                              {"username": "turnstile-check.invalid", "password": "synthetic-probe"})
    if status != 400 or "Completa la verificación de seguridad" not in body.decode("utf-8"):
        raise ValueError("Expected missing-challenge rejection")
    return {"ok": True, "public_config_requires_turnstile": True, "login_allows_widget_origin": True,
            "login_without_token": status, "interactive_login": "requires_human"}


if __name__ == "__main__":
    try:
        print(json.dumps(verify()))
    except Exception as error:
        # Provider responses and application configuration stay out of logs.
        print(json.dumps({"ok": False, "error_type": type(error).__name__}))
        sys.exit(1)
