#!/usr/bin/env python3
"""countdown: the example plugin of docs/PLUGINS.md, in Python with nothing but its standard library (3.9 or later).

It is the same plugin as ../countdown/main.go, and answers alike: it counts the days until a date, such as the start
of an event, for the pages of the sites that use it. It is one file, with the protocol in plain sight, for those who
write a plugin in a language other than Go; ../../openapi.yaml describes every request and answer.

Camus starts it itself (exec: ./countdown.py) and tells it where to listen and which token to ask for. Started by
hand, it listens where CAMUS_PLUGIN_LISTEN says:

    CAMUS_PLUGIN_LISTEN=127.0.0.1:9301 CAMUS_PLUGIN_TOKEN=dev ./countdown.py
    curl -H 'Authorization: Bearer dev' http://127.0.0.1:9301/v1alpha1/manifest
"""

import base64
import hmac
import json
import os
import signal
import socketserver
import sys
import threading
from datetime import date, datetime, timedelta, timezone
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from urllib.parse import parse_qs
from zoneinfo import ZoneInfo, ZoneInfoNotFoundError

# What the plugin is and offers (GET /v1alpha1/manifest). Its texts are in English; translations has them in German.
MANIFEST = {
    "api": "camus.plugin/v1alpha1",
    "id": "countdown",
    "version": "1.0.0",
    "title": "Countdown",
    "description": "Counts the days until a date, such as the start of an event.",
    "settings": [{
        "name": "time_zone", "label": "Time zone", "default": "UTC",
        "help": "The time zone in which the days are counted, such as Europe/Berlin.",
    }],
    "events": [{"type": "camus.release.live"}],
    "functions": [{
        "name": "until", "description": "The days until a date, and what that is in words.",
        "max_age": 3600, "stale": -1,  # an answer from yesterday would count wrong
    }],
    "routes": [{"path": "/until", "description": "The days until ?date=…, as JSON."}],
    "actions": [{
        "id": "count", "context": "site", "label": "Count the days", "role": "editor",
        "params": [{"name": "date", "label": "Date", "help": "Such as 2026-12-24.", "required": True}],
    }],
    "translations": {"de": {
        "Counts the days until a date, such as the start of an event.":
            "Zählt die Tage bis zu einem Datum, etwa dem Beginn einer Veranstaltung.",
        "Time zone": "Zeitzone",
        "The time zone in which the days are counted, such as Europe/Berlin.":
            "Die Zeitzone, in der die Tage gezählt werden, etwa Europe/Berlin.",
        "The days until a date, and what that is in words.": "Die Tage bis zu einem Datum, und was das in Worten ist.",
        "The days until ?date=…, as JSON.": "Die Tage bis ?date=…, als JSON.",
        "Count the days": "Tage zählen",
        "Date": "Datum",
        "Such as 2026-12-24.": "Etwa 2026-12-24.",
    }},
}

TOKEN = os.environ.get("CAMUS_PLUGIN_TOKEN", "")


class Refused(Exception):
    """What a request asks cannot be done, now or later: it is answered 422, and Camus does not ask it again."""


def log(level, msg, **attrs):
    """Logs a line of JSON on stderr, which a server that started the plugin takes into its own log."""
    record = {"time": datetime.now(timezone.utc).isoformat(), "level": level, "msg": msg, **attrs}
    print(json.dumps(record), file=sys.stderr, flush=True)


# The protocol: what answers each request.

def until(req):
    """POST /v1alpha1/functions/until: {{ with .Env.Plugin "countdown" "until" (dict "date" .Fields.start) }}."""
    days, now = count(req.get("site") or {}, str((req.get("args") or {}).get("date", "")))
    # the answer holds until the day ends in the time zone of the site
    return {"value": answer(days, req.get("language")), "max_age": until_midnight(now)}


def on_route(req):
    """POST /v1alpha1/routes: GET /-/plugins/countdown/until?date=… of a visitor, answered as JSON."""
    query = parse_qs(req.get("query") or "")
    try:
        days, _ = count(req.get("site") or {}, query.get("date", [""])[0])
    except Refused as err:
        # a question the visitor asked wrong is answered, not failed
        return json_response(400, {"error": str(err)}, "no-store")
    return json_response(200, answer(days, (req.get("headers") or {}).get("Accept-Language")), "max-age=300")


def count_days(req):
    """POST /v1alpha1/actions/count: the action Count the days."""
    value = (req.get("params") or {}).get("date", "")
    days, _ = count(req.get("site") or {}, value)
    return {"message": f"{value}: {say(days, 'en')}."}


def on_event(event):
    """POST /v1alpha1/events: a CloudEvent. None answers 204: taken."""
    if event.get("type") == "camus.release.live":
        live = event.get("data") or {}
        sites = ",".join(site.get("name", "") for site in live.get("sites") or [])
        log("INFO", "a release went live", release=live.get("release"), sites=sites)
    return None


FUNCTIONS = {"until": until}
ACTIONS = {"count": count_days}


# What the plugin knows.

def count(site, value):
    """How many days lie between today, in the time zone of the site, and the date (2026-12-24, or the start of an
    event such as 2026-12-24T19:00), and the time now in that zone."""
    name = (site.get("settings") or {}).get("time_zone") or "UTC"
    try:
        zone = ZoneInfo(name)
    except (ZoneInfoNotFoundError, ValueError):
        raise Refused(f'the time zone "{name}" is unknown') from None
    try:
        day = date.fromisoformat(value[:10])
    except ValueError:
        raise Refused(f'"{value}" is no date such as 2026-12-24') from None
    now = datetime.now(zone)
    return (day - now.date()).days, now


def until_midnight(now):
    """How many seconds are left of the day of now, in its time zone."""
    tomorrow = datetime.combine(now.date() + timedelta(days=1), datetime.min.time(), tzinfo=now.tzinfo)
    return max(1, min(86400, int(tomorrow.timestamp() - now.timestamp())))


def answer(days, language):
    """What the function and the route give: the days, and what that is in words in the language."""
    return {"days": days, "text": say(days, language)}


TEXTS = {
    "en": ("today", "tomorrow", "yesterday", "in {} days", "{} days ago"),
    "de": ("heute", "morgen", "gestern", "in {} Tagen", "vor {} Tagen"),
}


def say(days, language):
    """The days in words, in German for a language such as "de" or "de-DE,de;q=0.9", else in English."""
    today, tomorrow, yesterday, later, ago = TEXTS["de" if (language or "").lower().startswith("de") else "en"]
    if days == 0:
        return today
    if days == 1:
        return tomorrow
    if days == -1:
        return yesterday
    return later.format(days) if days > 1 else ago.format(-days)


def json_response(status, value, cache_control):
    """An answer to a visitor with the value as JSON; the body goes in base64."""
    body = json.dumps(value, separators=(",", ":")).encode()
    return {
        "status": status,
        "headers": {"Content-Type": "application/json", "Cache-Control": cache_control},
        "body": base64.b64encode(body).decode(),
    }


# HTTP: the requests of Camus, each with its token.

class Handler(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def log_message(self, *args):
        pass  # Camus logs the requests; a Unix socket has no address of a client to log

    def do_GET(self):
        if not self.authorized():
            return
        if self.path == "/v1alpha1/manifest":
            self.send(200, MANIFEST)
        elif self.path == "/v1alpha1/health":
            self.send(200, None)
        else:
            self.send(404, {"error": f"no such request: GET {self.path}"})

    def do_POST(self):
        length = int(self.headers.get("Content-Length") or 0)
        data = self.rfile.read(length)
        if not self.authorized():
            return
        try:
            req = json.loads(data or b"null") or {}
        except ValueError:
            self.send(400, {"error": "the request is no JSON"})
            return
        path = self.path
        try:
            if path == "/v1alpha1/events":
                reply = on_event(req)
                self.send(204 if reply is None else 200, reply)
            elif path.startswith("/v1alpha1/functions/") and path.split("/")[-1] in FUNCTIONS:
                self.send(200, FUNCTIONS[path.split("/")[-1]](req))
            elif path.startswith("/v1alpha1/actions/") and path.split("/")[-1] in ACTIONS:
                self.send(200, ACTIONS[path.split("/")[-1]](req))
            elif path == "/v1alpha1/routes":
                self.send(200, on_route(req))
            else:
                self.send(404, {"error": f"no such request: POST {path}"})
        except Refused as err:
            log("ERROR", "a request was refused", path=path, err=str(err))
            self.send(422, {"error": str(err)})
        except Exception as err:  # noqa: BLE001 - whatever it is, Camus asks again later
            log("ERROR", "a request failed", path=path, err=repr(err))
            self.send(503, {"error": "the plugin failed"})

    def authorized(self):
        """Whether the request carries the token; one that does not is answered 401."""
        if not TOKEN or hmac.compare_digest(self.headers.get("Authorization", "").encode(),
                                            f"Bearer {TOKEN}".encode()):
            return True
        self.send(401, {"error": "the token is missing or wrong"})
        self.close_connection = True
        return False

    def send(self, status, value):
        body = b"" if value is None else json.dumps(value).encode()
        self.send_response(status)
        if body:
            self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)


class UnixHTTPServer(socketserver.ThreadingMixIn, socketserver.UnixStreamServer):
    daemon_threads = True


def serve(address):
    """A server at the address: "unix:/path/to.sock", or "host:port" (":8080" for every address)."""
    if address.startswith("unix:"):
        path = address[len("unix:"):]
        if os.path.exists(path):
            os.remove(path)  # what a plugin that was killed left
        return UnixHTTPServer(path, Handler)
    host, _, port = address.rpartition(":")
    return ThreadingHTTPServer((host, int(port)), Handler)


def main():
    address = os.environ.get("CAMUS_PLUGIN_LISTEN") or ":8080"
    server = serve(address)
    stop = threading.Event()
    signal.signal(signal.SIGTERM, lambda *_: stop.set())
    signal.signal(signal.SIGINT, lambda *_: stop.set())
    threading.Thread(target=server.serve_forever, daemon=True).start()
    log("INFO", "the plugin listens", id=MANIFEST["id"], version=MANIFEST["version"], at=address)
    # a server of Camus that started the plugin names itself; the plugin ends when it is gone (killed, crashed)
    parent = os.environ.get("CAMUS_PLUGIN_PARENT")
    while not stop.wait(1):
        if parent and str(os.getppid()) != parent:
            log("INFO", "the server that started the plugin is gone; the plugin ends")
            break
    server.shutdown()
    server.server_close()
    if address.startswith("unix:") and os.path.exists(address[len("unix:"):]):
        os.remove(address[len("unix:"):])


if __name__ == "__main__":
    main()
