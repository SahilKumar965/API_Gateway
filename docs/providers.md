# Provider contracts

Checked 2026-12-14 against [OpenAI Chat Completions](https://developers.openai.com/api/reference/resources/chat/subresources/completions/methods/create), [chat types](https://developers.openai.com/api/reference/resources/chat), [Gemini generateContent](https://ai.google.dev/api/generate-content) and [thinking](https://ai.google.dev/gemini-api/docs/thinking).

Only gpt-4.1-mini (Chat Completions with max_completion_tokens, store disabled) and gemini-2.5-flash (generateContent with maxOutputTokens, thinkingBudget zero) are allowed by the live template. System messages become systemInstruction on Gemini and assistant becomes model. Unsupported finishes fail closed. Refusals return a fixed content_filter message. No model availability, billing, quota, retention or live credentials were tested. Verify model lifecycle and access with each vendor before enabling. Live mode requires both vendor keys and explicit startup with bin/relay -config live.json.

## Optional essay connection

Checked the [Gemini 3.5 Flash-Lite model](https://ai.google.dev/gemini-api/docs/models/gemini-3.5-flash-lite), [thinking settings](https://ai.google.dev/gemini-api/docs/thinking) and [generateContent reference](https://ai.google.dev/api/generate-content) on 2026-12-14. The separate gemini.json profile uses gemini-3.5-flash-lite with MINIMAL thinking, a single attempt and a 60-second total budget. The alias remains essay-gemini. It never routes to OpenAI. Relay records each attempt in the Compose database without caching. The provider can still charge for requests. The model list is local configuration and does not verify Google access.

With the standard Compose database and Redis already running, start the optional service from the Relay directory. Use a fresh shell so exported credentials do not override .env. The overlay accepts GEMINI_API_KEY or the existing Gemini_API_KEY spelling.

```sh
docker compose -f compose.yaml -f compose.gemini.yaml up -d --build --no-deps --wait gemini
```

Only after approving a possible charge, `python3 examples/relay_essay.py --send-once` sends the synthetic feedback sample once, limited to 100 output tokens. Check the existing Compose dashboard for provider gemini and alias essay-gemini. Filter to that provider to exclude unrelated synthetic rows. The mock endpoint on 28080 remains independent. Stop the optional service with `docker compose -f compose.yaml -f compose.gemini.yaml stop gemini` before stopping the base stack.

The Python connector accepts the essay project's build_messages output and Evaluation class. A host process uses 127.0.0.1:28081. For containers on a shared private Docker network use RELAY_HOST=gemini and RELAY_PORT=18080. Only supply the gateway RELAY_API_KEY to that client. A full evaluation requests up to 2,048 output tokens. The connector asks for JSON in the system message and validates with Pydantic. Do not automatically replay failed evaluations.

Run `bash scripts/essay-fixture.sh` with the installed essay backend image for an isolated offline test. Override ESSAY_BACKEND and ESSAY_IMAGE if needed. This loads the actual essay prompt builder, validates the simulated output and computes the app's weighted score. It leaves the running essay backend unchanged.

### Connected local essay UI

The neighboring Automated-Essay-Scoring-System-main backend now supports LLM_PROVIDER=relay in app/services/llm.py. The original provider remains the default. The installed backend container on 8080 references a removed checkout, so the connected session mounts the matching updated source read-only and uses independent database, vector storage and login credentials.

After starting the optional Gemini service, run `bash scripts/essay-local.sh` to start or reconnect the isolated [essay app](http://127.0.0.1:28082). This requires the two locally installed essayautomatedscoring images. Register a fresh local account. Submitting an essay sends the essay, prompt, rubric chunks and NLP features via Relay to Google and may incur a charge. Use synthetic data only. A new evaluation can use up to 2,048 output tokens. The backend does not retry or switch to another vendor. Refresh the [dashboard](http://127.0.0.1:29090/admin) with provider gemini selected. Re-run the script if the Gemini container is recreated. Stop the isolated UI, backend and database with `bash scripts/essay-local.sh stop`. Keep .env.essay.local private and retain it with the volumes.

The single approved live test returned upstream_503. This verifies failure handling and accounting, while a successful live evaluation remains unverified. The offline scoring test uses app.services.llm.evaluate directly.

### Rotating the Gemini key

After saving a replacement key in Relay's .env, run `make reload-gemini` from the gateway directory. This recreates the Gemini service and restores its private connection to the local essay backend. A key change, health check or model listing generates no usage record. Only chat requests sent through this gateway appear in the journal. Use the app on 28082 and refresh the dashboard on 29090 with the Gemini provider selected. Calls directly to Google and the original app on 8080 bypass Relay.

## Optional Groq essay provider

Checked [Groq Chat Completions](https://console.groq.com/docs/api-reference), [reasoning settings](https://console.groq.com/docs/reasoning) and [rate limits](https://console.groq.com/docs/rate-limits) on 2026-12-14. The Groq profile uses openai/gpt-oss-20b at api.groq.com with low reasoning effort. Only the configured Groq destination receives this request. There is no cross-provider fallback.

With the local Compose database, Redis and essay setup available, set GROQ_API_KEY to a fresh Groq key in .env. Run `make essay-groq` to start the gateway on 28083 and switch the connected app on 28082. Do this when no evaluation is active. The separate `make reload-groq` target only refreshes that gateway. The app uses alias essay-groq. To switch back with the Gemini gateway running, use `make essay-gemini`. The change applies on future submissions. Choose the matching provider when starting the essay stack again. Groq and xAI are separate services. Never reuse a provider key across them.
