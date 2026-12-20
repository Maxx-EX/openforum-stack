from app.config import Settings
from app.services.moderation import ModerationEngine, normalize


def engine() -> ModerationEngine:
    return ModerationEngine(Settings(api_key="test"))


def test_normalize_strips_zero_width_and_fullwidth():
    assert normalize("h\u200bello　ｗorld") == "hello world"


def test_clean_text_allowed():
    d = engine().moderate("I really enjoyed the architecture write-up, thanks!")
    assert d.action == "allow"
    assert d.score < 0.45


def test_threat_blocks():
    d = engine().moderate("kill yourself right now")
    assert d.action == "block"
    assert any(r.startswith("self_harm") or r.startswith("violence") for r in d.reasons)


def test_self_harm_minimum_review():
    d = engine().moderate("sometimes I want to end my life")
    assert d.action in {"review", "block"}
    assert d.score >= 0.45


def test_spam_link_flood_flagged():
    d = engine().moderate("win now https://a.io https://b.io https://c.io https://d.io")
    assert d.action in {"review", "block"}
    assert any("spam" in r for r in d.reasons)


def test_phone_pii_review():
    d = engine().moderate("call me on 13800138000 to finish the trade")
    assert d.score >= 0.3


def test_scores_are_bounded():
    d = engine().moderate("hate " * 500)
    assert 0.0 <= d.score <= 1.0
