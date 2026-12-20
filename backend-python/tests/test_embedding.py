from app.config import Settings
from app.services.embedding import HashingEmbedder, VectorIndex, build_embedder
from app.services.text import extract_tags, summarize


def test_embedding_is_deterministic_and_normalised():
    emb = HashingEmbedder(dim=128)
    a = emb.encode(["OpenForum is a community platform"])[0]
    b = emb.encode(["OpenForum is a community platform"])[0]
    assert a == b
    assert abs(sum(v * v for v in a) - 1.0) < 1e-6


def test_similar_texts_score_higher():
    emb = HashingEmbedder(dim=256)
    q = emb.encode(["postgres database migration"])[0]
    near = emb.encode(["database migration for postgres"])[0]
    far = emb.encode(["sunset photography tips"])[0]
    dot = lambda x, y: sum(i * j for i, j in zip(x, y))
    assert dot(q, near) > dot(q, far)


def test_index_upsert_and_search():
    idx = VectorIndex(build_embedder(Settings()))
    idx.upsert(1, "how to configure postgres backups")
    idx.upsert(2, "growing tomatoes in a small garden")
    hits = idx.search("postgres backup", top_k=1)
    assert hits and hits[0]["index"] == 1


def test_index_remove():
    idx = VectorIndex(build_embedder(Settings()))
    idx.upsert(3, "temporary document")
    idx.remove(3)
    assert idx.size == 0


def test_summarize_keeps_sentences():
    text = ("OpenForum ships a Go backend. It also ships a Python AI service. "
            "The frontend is a Vue PWA. Deployment uses Docker Compose.")
    summary = summarize(text, max_sentences=2)
    assert 0 < len(summary.split(".")) <= 4


def test_extract_tags_prefers_title_terms():
    tags = extract_tags("PostgreSQL performance tuning", "postgres tuning indexes queries", 3)
    assert any("postgres" in t for t in tags)
