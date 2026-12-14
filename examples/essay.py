"""Send only the synthetic sample in this directory."""
import json
import os
from pathlib import Path
from urllib import request, error

headers = {"Authorization": "Bearer " + os.environ["RELAY_API_KEY"],
           "Content-Type": "application/json", "X-Relay-Cache-Mode": "allow"}
chat = request.Request("http://127.0.0.1:18080/v1/chat/completions",
                       Path(__file__).with_suffix(".json").read_bytes(), headers)
try:
    with request.urlopen(chat, timeout=16) as response:
        for field in ("X-Request-ID", "X-Relay-Provider", "X-Relay-Fallback", "X-Relay-Cache"):
            print(field, response.headers[field])
        print(json.load(response)["choices"][0]["message"]["content"])
except error.HTTPError as exc:
    print(exc.code, json.load(exc)["error"]["code"], "Retry-After", exc.headers.get("Retry-After"))
    raise SystemExit(1)
