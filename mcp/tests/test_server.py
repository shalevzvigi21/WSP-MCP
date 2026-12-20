import json, sys, pathlib
sys.path.insert(0, str(pathlib.Path(__file__).parent.parent))
import server


def test_no_direct_send_tool():
    names = {t for t in dir(server) if "send" in t.lower()}
    assert not names, f"אסור שיהיה כלי שליחה ישירה: {names}"


def test_bad_autonomy_rejected():
    import pytest
    with pytest.raises(ValueError):
        server.set_contact_profile("a@s", "x", "חבר", "חברי", autonomy="send_all")


def test_draft_calls_bridge(monkeypatch):
    calls = []
    monkeypatch.setattr(server, "_call", lambda m, p, **kw: calls.append((m, p, kw)) or {"id": 7})
    r = server.draft_message("a@s", "היי")
    assert r["status"] == "pending" and calls[0][1] == "/api/drafts"
