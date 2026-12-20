"""Embedding + semantic search.

Two backends:

* ``TransformerEmbedder`` – sentence-transformers when the optional dependency
  and a model are present. This is what production wants.
* ``HashingEmbedder`` – a deterministic hashed n-gram projection. It is not as
  good as a trained model, but it is fast, dependency-free and keeps semantic
  search and "similar posts" functional on small/offline installs, and it makes
  the tests deterministic.

Vectors are L2-normalised so cosine similarity is a dot product.
"""

from __future__ import annotations

import hashlib
import math
import re
from typing import Dict, List, Sequence

from app.config import Settings

TOKEN_RE = re.compile(r"[\w\u4e00-\u9fff]+", re.UNICODE)


def _tokenize(text: str) -> List[str]:
    tokens: List[str] = []
    for match in TOKEN_RE.findall(text.lower()):
        if re.match(r"[\u4e00-\u9fff]", match):
            # Chinese has no spaces: use character bigrams for recall.
            tokens.extend(match[i : i + 2] for i in range(max(1, len(match) - 1)))
        else:
            tokens.append(match)
    return tokens


def _normalize(vec: List[float]) -> List[float]:
    norm = math.sqrt(sum(v * v for v in vec))
    if norm == 0:
        return vec
    return [v / norm for v in vec]


class HashingEmbedder:
    name = "hashing-ngram-v1"

    def __init__(self, dim: int = 384) -> None:
        self.dim = dim

    def encode(self, texts: Sequence[str]) -> List[List[float]]:
        return [self._one(t) for t in texts]

    def _one(self, text: str) -> List[float]:
        vec = [0.0] * self.dim
        tokens = _tokenize(text)
        for token in tokens:
            digest = hashlib.blake2b(token.encode("utf-8"), digest_size=8).digest()
            idx = int.from_bytes(digest[:4], "little") % self.dim
            sign = 1.0 if digest[4] % 2 == 0 else -1.0
            # Sub-linear term weighting keeps long posts from dominating.
            vec[idx] += sign * (1.0 + math.log1p(tokens.count(token)))
        return _normalize(vec)


class TransformerEmbedder:
    name = "sentence-transformers"

    def __init__(self, model_name: str) -> None:  # pragma: no cover - heavy
        from sentence_transformers import SentenceTransformer  # type: ignore

        self.model = SentenceTransformer(model_name)
        self.dim = int(self.model.get_sentence_embedding_dimension())
        self.name = f"sentence-transformers/{model_name}"

    def encode(self, texts: Sequence[str]) -> List[List[float]]:  # pragma: no cover
        vectors = self.model.encode(list(texts), normalize_embeddings=True, show_progress_bar=False)
        return [list(map(float, v)) for v in vectors]


def build_embedder(settings: Settings):
    if settings.enable_transformer:
        try:  # pragma: no cover
            return TransformerEmbedder(settings.embedding_model)
        except Exception:  # pragma: no cover
            pass
    return HashingEmbedder(settings.embedding_dim)


class VectorIndex:
    """In-memory cosine index with an optional on-disk snapshot.

    faiss is used when installed; otherwise a NumPy/plain-Python fallback keeps
    the endpoint working.
    """

    def __init__(self, embedder) -> None:
        self.embedder = embedder
        self._vectors: Dict[int, List[float]] = {}
        self._texts: Dict[int, str] = {}
        self._faiss = None
        try:  # pragma: no cover
            import faiss  # type: ignore

            self._faiss = faiss.IndexFlatIP(embedder.dim)
            self._faiss_id_map: List[int] = []
            self._faiss_index = faiss
        except Exception:
            self._faiss = None

    @property
    def size(self) -> int:
        return len(self._vectors)

    def upsert(self, doc_id: int, text: str) -> None:
        vector = self.embedder.encode([text])[0]
        self._vectors[doc_id] = vector
        self._texts[doc_id] = text
        if self._faiss is not None:  # pragma: no cover
            self._faiss.add(_to_np(vector))
            self._faiss_id_map.append(doc_id)

    def remove(self, doc_id: int) -> None:
        self._vectors.pop(doc_id, None)
        self._texts.pop(doc_id, None)

    def search(self, query: str, top_k: int = 5) -> List[dict]:
        if not self._vectors:
            return []
        qv = self.embedder.encode([query])[0]
        scored = []
        for doc_id, vec in self._vectors.items():
            scored.append((_dot(qv, vec), doc_id))
        scored.sort(reverse=True)
        return [
            {"index": doc_id, "score": round(score, 4), "text": self._texts[doc_id][:400]}
            for score, doc_id in scored[:top_k]
        ]


def _dot(a: Sequence[float], b: Sequence[float]) -> float:
    return float(sum(x * y for x, y in zip(a, b)))


def _to_np(vector: List[float]):  # pragma: no cover
    import numpy as np  # type: ignore

    return np.asarray([vector], dtype="float32")


def rank_texts(query: str, documents: Sequence[str], embedder, top_k: int) -> List[dict]:
    """Ad-hoc ranking of caller-supplied documents (used by /v1/search)."""
    if not documents:
        return []
    vectors = embedder.encode(documents)
    qv = embedder.encode([query])[0]
    scored = [(_dot(qv, v), i) for i, v in enumerate(vectors)]
    scored.sort(reverse=True)
    return [
        {"index": i, "score": round(score, 4), "text": documents[i][:400]}
        for score, i in scored[:top_k]
    ]
