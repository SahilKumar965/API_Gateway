"""Check all inline examples against their OpenAPI 3.1 JSON Schemas."""
import json
import yaml
from jsonschema import Draft202012Validator

with open("docs/openapi.yaml") as f:
    spec = yaml.safe_load(f)
root = Draft202012Validator(spec)

def check(node):
    if isinstance(node, list):
        return sum(map(check, node))
    if not isinstance(node, dict):
        return 0
    if "example" in node:
        root.evolve(schema={"components": spec["components"], **node["schema"]}).validate(node["example"])
        return 1
    return sum(map(check, node.values()))

assert check(spec) == 4
with open("examples/essay.json") as f:
    assert json.load(f) == spec["paths"]["/v1/chat/completions"]["post"]["requestBody"]["content"]["application/json"]["example"]
print("4 example schemas passed")
