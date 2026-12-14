"""Run exclusively inside the network-disabled fixture container."""
import os
import secrets

os.environ["JWT_SECRET"] = secrets.token_hex(32)
os.environ["LLM_PROVIDER"] = "relay"
from app.services.llm import evaluate, overall_score

result, model = evaluate("Describe rain in a city.", "Rain cools the city.",
                          [{"source": "Synthetic rubric", "text": "Use concrete details."}],
                          {"word_count": 4})
assert model == os.environ["RELAY_MODEL"]
scores = {name: getattr(result, name).score for name in
          ("grammar", "coherence", "content", "vocabulary")}
assert overall_score(scores) == 6.25
print("Fixture only", model, scores, overall_score(scores), result.suggestions)

# No external request on a timeout or an unavailable provider.
from unittest.mock import patch
from app.services.llm import EvaluationError

for code, status, expected in (("timeout", 504, "timed out"),
                               ("upstream_503", 503, "temporarily unavailable")):
    with patch("app.services.relay_essay.http.client.HTTPConnection") as connection:
        response = connection.return_value.getresponse.return_value
        response.status = status
        response.read.return_value = ('{"error":{"code":"' + code + '","message":"private"}}').encode()
        try:
            evaluate("Describe rain.", "Rain cools the city.", [], {})
        except EvaluationError as exc:
            assert expected in str(exc) and "private" not in str(exc)
        else:
            raise AssertionError("evaluation should have failed")
        assert connection.return_value.request.call_count == 1
