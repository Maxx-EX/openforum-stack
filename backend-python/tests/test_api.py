from fastapi.testclient import TestClient

from app.config import get_settings
from app.main import app

get_settings.cache_clear()
client = TestClient(app)


def test_healthz():
    r = client.get("/healthz")
    assert r.status_code == 200
    assert r.json()["status"] == "ok"


def test_moderate_endpoint():
    r = client.post("/v1/moderate", json={"kind": "post", "text": "normal friendly message"})
    assert r.status_code == 200
    assert r.json()["action"] == "allow"


def test_embed_endpoint_shape():
    r = client.post("/v1/embed", json={"texts": ["hello world", "goodbye"]})
    body = r.json()
    assert r.status_code == 200
    assert len(body["vectors"]) == 2
    assert len(body["vectors"][0]) == body["dim"]


def test_search_with_documents():
    r = client.post("/v1/search", json={"query": "database", "documents": ["postgres database", "cooking pasta"], "top_k": 1})
    assert r.status_code == 200
    assert r.json()["hits"][0]["index"] == 0


def test_api_key_enforced(monkeypatch):
    from app import deps

    settings = get_settings()
    monkeypatch.setattr(settings, "api_key", "secret")
    r = client.post("/v1/moderate", json={"text": "hello"})
    assert r.status_code == 401
    r = client.post("/v1/moderate", json={"text": "hello"}, headers={"X-Api-Key": "secret"})
    assert r.status_code == 200
    _ = deps
