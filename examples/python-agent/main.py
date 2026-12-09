import hmac
import logging
import os
from contextlib import asynccontextmanager
from typing import Optional

import httpx
from fastapi import FastAPI, Header, HTTPException
from pydantic import BaseModel, Field

logging.basicConfig(
    level=os.getenv("LOG_LEVEL", "INFO").upper(),
    format="%(asctime)s %(levelname)s [python-agent] %(message)s",
)
logger = logging.getLogger("orbix.python_agent")

APP_VERSION = os.getenv("APP_VERSION", "1.0.0")
AI_BASE_URL = os.getenv("AI_BASE_URL", "http://127.0.0.1:11434/v1").rstrip("/")
AI_API_KEY = os.getenv("AI_API_KEY", "")
AI_MODEL = os.getenv("AI_MODEL", "llama3.2")
AGENT_API_KEY = os.getenv("AGENT_API_KEY", "")


@asynccontextmanager
async def lifespan(_: FastAPI):
    logger.info(
        "starting python-agent version=%s port=%s model=%s provider=%s",
        APP_VERSION,
        os.getenv("PORT", "8000"),
        AI_MODEL,
        AI_BASE_URL,
    )
    yield
    logger.info("graceful shutdown complete for python-agent version=%s", APP_VERSION)


app = FastAPI(title="Orbix Python AI Agent", version=APP_VERSION, lifespan=lifespan)


class ChatRequest(BaseModel):
    message: str = Field(..., min_length=1, max_length=8000)
    system_prompt: Optional[str] = Field(
        default="You are a concise, helpful AI assistant deployed on Orbix Deploy."
    )


class ChatResponse(BaseModel):
    reply: str
    model: str
    version: str


@app.get("/health")
async def health():
    return {
        "status": "ok",
        "service": "orbix-python-agent",
        "version": APP_VERSION,
        "provider_url": AI_BASE_URL,
        "auth_enabled": bool(AGENT_API_KEY),
    }


@app.get("/version")
async def version():
    return {
        "service": "orbix-python-agent",
        "version": APP_VERSION,
        "model": AI_MODEL,
    }


@app.post("/agent/chat", response_model=ChatResponse)
async def chat(
    req: ChatRequest,
    authorization: Optional[str] = Header(default=None),
):
    if AGENT_API_KEY:
        expected = f"Bearer {AGENT_API_KEY}"
        if not authorization or not hmac.compare_digest(authorization, expected):
            raise HTTPException(status_code=401, detail="Unauthorized")

    headers = {"Content-Type": "application/json"}
    if AI_API_KEY:
        headers["Authorization"] = f"Bearer {AI_API_KEY}"

    payload = {
        "model": AI_MODEL,
        "messages": [
            {"role": "system", "content": req.system_prompt or ""},
            {"role": "user", "content": req.message},
        ],
        "temperature": 0.2,
    }

    try:
        async with httpx.AsyncClient(timeout=60.0) as client:
            resp = await client.post(
                f"{AI_BASE_URL}/chat/completions",
                headers=headers,
                json=payload,
            )
    except httpx.HTTPError as exc:
        logger.error("upstream AI provider error: %s", exc)
        raise HTTPException(
            status_code=503,
            detail=f"AI provider unreachable at {AI_BASE_URL}: {exc}",
        ) from exc

    if resp.status_code >= 400:
        raise HTTPException(
            status_code=502,
            detail=f"AI provider returned HTTP {resp.status_code}",
        )

    data = resp.json()
    try:
        content = data["choices"][0]["message"]["content"]
    except (KeyError, IndexError, TypeError) as exc:
        raise HTTPException(
            status_code=502, detail="Unexpected AI provider response format"
        ) from exc

    return ChatResponse(
        reply=content,
        model=data.get("model", AI_MODEL),
        version=APP_VERSION,
    )


if __name__ == "__main__":
    import uvicorn

    port = int(os.getenv("PORT", "8000"))
    uvicorn.run("main:app", host="127.0.0.1", port=port)
