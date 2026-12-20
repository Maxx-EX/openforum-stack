"""Text moderation.

Design notes
------------
* The service returns a *signal*, never a final verdict: the Go layer decides
  what to do and may always downgrade to review. This keeps a model regression
  from silencing users.
* Two engines: a deterministic rule engine (always available, explainable) and
  an optional transformer classifier. Scores are fused conservatively: the
  maximum of the two, so either engine can raise a concern.
"""

from __future__ import annotations

import re
import unicodedata
from dataclasses import dataclass, field
from typing import Dict, List, Tuple

from app.config import Settings

# Weighted lexicons. Kept deliberately short and generic: instances extend the
# list through the database-backed sensitive word table on the Go side.
LEXICONS: Dict[str, List[str]] = {
    "violence": ["kill yourself", "kys", "shoot up", "bomb the", "massacre"],
    "hate": ["subhuman", "vermin", "ethnic cleansing"],
    "harassment": ["you are worthless", "nobody likes you", "stupid idiot"],
    "sexual": ["underage", "cp link", "child porn"],
    "self_harm": ["kill myself", "end my life", "cut myself"],
    "spam": ["free crypto", "click here to win", "100% guaranteed profit", "buy followers"],
}

# Patterns that indicate coordinated spam or off-platform funneling.
PATTERNS: List[Tuple[str, re.Pattern[str], float]] = [
    ("spam.link_flood", re.compile(r"(https?://\S+\s*){3,}", re.I), 0.55),
    ("spam.crypto", re.compile(r"\b(bitcoin|usdt|airdrop)\b.{0,40}\b(giveaway|double)\b", re.I), 0.6),
    ("spam.contact", re.compile(r"\b(wechat|whatsapp|telegram)\b[:：]?\s*[\w+\-]{5,}", re.I), 0.5),
    ("pii.phone", re.compile(r"(?<!\d)(?:\+?86)?1[3-9]\d{9}(?!\d)"), 0.35),
    ("pii.id", re.compile(r"(?<!\d)\d{17}[\dXx](?!\d)"), 0.5),
    ("shouting", re.compile(r"[A-Z]{24,}"), 0.25),
]

# Severity multipliers: physically dangerous categories escalate to block with
# a single unambiguous hit, while spam needs repetition or patterns.
SEVERITY = {
    "violence": 1.3,
    "self_harm": 1.25,
    "sexual": 1.35,
    "hate": 1.2,
    "harassment": 1.0,
    "spam": 0.9,
}

ZERO_WIDTH = dict.fromkeys(map(ord, "\u200b\u200c\u200d\u2060\ufeff"), None)


def normalize(text: str) -> str:
    """Fold compatibility forms and strip zero-width characters so trivial
    obfuscation (full-width letters, invisible joiners) cannot bypass rules."""
    text = unicodedata.normalize("NFKC", text)
    text = text.translate(ZERO_WIDTH)
    return re.sub(r"\s+", " ", text).strip()


@dataclass
class Decision:
    action: str
    score: float
    reasons: List[str] = field(default_factory=list)
    categories: List[Dict[str, float]] = field(default_factory=list)
    model: str = "rules-v1"


class ModerationEngine:
    def __init__(self, settings: Settings) -> None:
        self.settings = settings
        self._classifier = None
        if settings.enable_transformer:
            self._load_classifier()

    # -- transformer (optional) -------------------------------------------
    def _load_classifier(self) -> None:  # pragma: no cover - heavy import
        try:
            from transformers import pipeline  # type: ignore

            self._classifier = pipeline(
                "text-classification",
                model="unitary/toxic-bert",
                truncation=True,
                max_length=512,
            )
        except Exception:  # pragma: no cover - offline installs
            self._classifier = None

    def _transformer_score(self, text: str) -> Tuple[float, List[str]]:
        if not self._classifier:
            return 0.0, []
        try:  # pragma: no cover
            out = self._classifier(text[:2000])[0]
            label = str(out.get("label", "")).lower()
            score = float(out.get("score", 0.0))
            toxic = "toxic" in label or label in {"label_1", "hate", "insult"}
            return (score if toxic else max(0.0, 1.0 - score) * 0.2), ([f"model.{label}"] if toxic else [])
        except Exception:  # pragma: no cover
            return 0.0, []

    # -- public API --------------------------------------------------------
    def moderate(self, text: str, kind: str = "post") -> Decision:
        clean = normalize(text)[: self.settings.max_text_chars]
        lowered = clean.lower()
        scores: Dict[str, float] = {name: 0.0 for name in LEXICONS}
        reasons: List[str] = []
        weights = {"post": 1.0, "comment": 1.0, "message": 0.9, "profile": 0.9,
                   "certification": 0.6, "channel": 0.9}
        factor = weights.get(kind, 1.0)

        for category, terms in LEXICONS.items():
            hits = [t for t in terms if t in lowered]
            if hits:
                severity = SEVERITY.get(category, 1.0)
                scores[category] = min(1.0, (0.55 + 0.15 * len(hits)) * severity)
                reasons.extend(f"{category}:{h[:24]}" for h in hits[:3])

        for name, pattern, base in PATTERNS:
            if pattern.search(clean):
                category = name.split(".")[0]
                scores[category] = max(scores.get(category, 0.0), base)
                reasons.append(name)

        model_score, model_reasons = self._transformer_score(clean)
        if model_reasons:
            scores["model"] = model_score
            reasons.extend(model_reasons)

        peak_category, peak = max(scores.items(), key=lambda kv: kv[1]) if scores else ("none", 0.0)
        final = min(1.0, peak * factor + (0.05 if len(reasons) > 3 else 0.0))

        block_at = self.settings.block_threshold
        review_at = self.settings.review_threshold
        # Self-harm and sexual content involving minors always go to review at
        # minimum, regardless of the numeric score.
        if scores.get("self_harm", 0) > 0 or scores.get("sexual", 0) > 0:
            review_at = min(review_at, 0.5)

        if final >= block_at:
            action = "block"
        elif final >= review_at:
            action = "review"
        else:
            action = "allow"

        categories = [
            {"category": name, "score": round(score, 4)}
            for name, score in sorted(scores.items(), key=lambda kv: kv[1], reverse=True)
            if score > 0
        ]
        return Decision(
            action=action,
            score=round(final, 4),
            reasons=reasons[:8],
            categories=categories,
            model="toxic-bert+rules-v1" if self._classifier else "rules-v1",
        )
