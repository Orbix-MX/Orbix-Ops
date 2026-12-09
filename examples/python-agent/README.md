# Orbix Python AI Agent (Reference Application)

FastAPI AI Agent supporting any OpenAI-compatible endpoint (including local **Ollama** via `http://127.0.0.1:11434/v1`, OpenAI, OpenRouter, Groq, or Gemini OpenAI-compatible APIs).

## Endpoints
- `GET /health` — Health check endpoint polled by Orbix Deploy before promotion.
- `GET /version` — Reports active version and configured model (used to verify rollouts & rollbacks).
- `POST /agent/chat` — Sends a real chat completion request to `AI_BASE_URL`. Protected by `Authorization: Bearer <AGENT_API_KEY>` when `AGENT_API_KEY` is configured.

## Environment Variables
- `PORT` — Automatically injected by Orbix Deploy.
- `APP_VERSION` — Version string reported by `/health` and `/version` (default: `1.0.0`).
- `AI_BASE_URL` — OpenAI-compatible base URL (default: `http://127.0.0.1:11434/v1`).
- `AI_API_KEY` — Provider API key (store via `orbix secrets set`).
- `AI_MODEL` — Model name (default: `llama3.2`).
- `AGENT_API_KEY` — Optional Bearer key protecting `POST /agent/chat` (store via `orbix secrets set`).
