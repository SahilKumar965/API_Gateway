"""Opt-in text adapter for the essay app. Only the Relay bearer key goes here."""
import http.client
import json
import os


def complete(messages, max_tokens, *, host="127.0.0.1", port=28081):
    body = {"model": "essay-gemini", "messages": messages,
            "temperature": 0, "max_tokens": max_tokens}
    connection = http.client.HTTPConnection(host, port, timeout=66)
    try:
        connection.request("POST", "/v1/chat/completions", json.dumps(body), {
            "Authorization": "Bearer " + os.environ["RELAY_API_KEY"],
            "Content-Type": "application/json",
        })
        response = connection.getresponse()
        data = json.load(response)
        if response.status != 200:
            raise RuntimeError(f"Relay HTTP {response.status} ({data['error']['code']})")
        if data["choices"][0]["finish_reason"] != "stop":
            raise RuntimeError("Relay returned a blocked or incomplete response")
        return data, response.getheader("X-Request-ID")
    finally:
        connection.close()


def evaluate_via_relay(messages, evaluation_type):
    """Accept build_messages() output and the app's Pydantic Evaluation class."""
    system, human = messages
    schema = json.dumps(evaluation_type.model_json_schema(), separators=(",", ":"))
    data, _ = complete([
        {"role": "system", "content": system[1] +
         "\nReturn only one JSON object matching this schema. No markdown.\n" + schema},
        {"role": "user", "content": human[1]},
    ], 2048, host=os.getenv("RELAY_HOST", "127.0.0.1"),
       port=int(os.getenv("RELAY_PORT", "28081")))
    text = data["choices"][0]["message"]["content"].strip()
    if text.startswith("```json\n") and text.endswith("```"):
        text = text[8:-3].strip()
    result = evaluation_type.model_validate_json(text)
    return result, data["model"]


if __name__ == "__main__":
    import argparse
    from pathlib import Path

    parser = argparse.ArgumentParser()
    parser.add_argument("--send-once", action="store_true", required=True,
                        help="Send one potentially billable synthetic request")
    parser.parse_args()
    env = Path(__file__).resolve().parents[1] / ".env"
    for line in env.read_text().splitlines():
        if line.startswith("RELAY_API_KEY="):
            os.environ["RELAY_API_KEY"] = line.partition("=")[2].strip()
            break
    sample = json.loads(Path(__file__).with_name("essay.json").read_text())
    result, request_id = complete(sample["messages"], 100)
    print(request_id, result["model"], result.get("usage", "usage unavailable"))
    print(result["choices"][0]["message"]["content"])
