# Orbix Go AI Agent (Reference Application)

Zero-dependency Go HTTP AI Agent compatible with Ollama (`http://127.0.0.1:11434/v1`) and any OpenAI-compatible LLM provider.

## Endpoints
- `GET /health` — Health check polled by Orbix Deploy.
- `GET /version` — Reports active version and model for rollout/rollback verification.
- `POST /agent/chat` — Proxies real chat completions to `AI_BASE_URL` with optional Bearer authentication via `AGENT_API_KEY`.
