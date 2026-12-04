"""Serve the real Portal code for the desktop app's end-to-end test.

    python tools/e2e/portal.py <portal checkout> <work dir> <tools dir> <portal port> <jira port>

- The Portal runs on 127.0.0.1:<portal port> with a fresh SQLite database in
  <work dir>, a member "alice" whose Jira connector points at a stand-in Jira
  on 127.0.0.1:<jira port>, and EFP_DESKTOP_TOOLS_DIR=<tools dir>.
- The company sign-in cannot run here, so a browser counts as signed in as
  alice when it sends the cookie "e2e_session=alice", and as root, a system
  administrator, with "e2e_session=root". Everything after that is the
  Portal's own code.
- The Portal's other settings are taken from the environment as they are.
  To try a release from publishing to the update, run the stand-in GitHub
  (go run ./tools/e2e/github <api port> <files port> <token>) and start
  this with APPS_GITHUB_API_URL=http://127.0.0.1:<api port>,
  EFP_DESKTOP_GITHUB_TOKEN=<token>, GITHUB_PROXY_URL=direct,
  EFP_DESKTOP_APP_REPO, EFP_DESKTOP_TOOLS_REPO and EFP_DESKTOP_RELEASES_DIR;
  root then pulls on /desktop/releases.
- The stand-in Jira answers /rest/api/2/myself and writes the Authorization
  header it was sent to <work dir>/jira-seen.txt.
"""
import http.server
import json
import os
import sys
import threading

portal_dir, work_dir, tools_dir, portal_port, jira_port = sys.argv[1:6]
portal_port, jira_port = int(portal_port), int(jira_port)
os.makedirs(work_dir, exist_ok=True)
database = os.path.join(work_dir, "portal.db").replace("\\", "/")
if os.path.exists(database):
    os.remove(database)

os.environ["K8S_ENABLED"] = "false"
os.environ["DATABASE_URL"] = "sqlite:///" + database
os.environ["EFP_DESKTOP_TOOLS_DIR"] = tools_dir
os.environ["SECRET_KEY"] = "e2e-only-secret-key-not-used-anywhere-else"
os.environ["ALLOW_INSECURE_SECRET_KEY"] = "true"
os.chdir(portal_dir)
sys.path.insert(0, portal_dir)

JIRA_TOKEN = "e2e-made-up-jira-token"
seen_path = os.path.join(work_dir, "jira-seen.txt")


class Jira(http.server.BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def do_GET(self):
        with open(seen_path, "a", encoding="utf-8") as handle:
            handle.write(f"{self.path}\t{self.headers.get('Authorization', '')}\n")
        if self.headers.get("Authorization") != f"Bearer {JIRA_TOKEN}":
            self.send_response(401)
            self.end_headers()
            return
        body = json.dumps({"name": "alice", "key": "alice", "displayName": "Alice From The Stand-in Jira", "emailAddress": "alice@example.com", "active": True}).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)


jira = http.server.ThreadingHTTPServer(("127.0.0.1", jira_port), Jira)
threading.Thread(target=jira.serve_forever, daemon=True).start()

from app import models  # noqa: E402,F401
from app.db import Base, SessionLocal, engine  # noqa: E402
from app.models import Group, User, UserAllowlistEntry  # noqa: E402
from app.services.runtime_profile_service import RuntimeProfileService  # noqa: E402

Base.metadata.create_all(bind=engine)
db = SessionLocal()
group = Group(name="Default", is_default=True, config_json="{}", connector_modes_json="{}")
db.add(group)
db.commit()
alice = User(username="alice", nickname="Alice", password_hash="x", role="user", is_active=True, group_id=group.id)
db.add(alice)
db.add(UserAllowlistEntry(username="alice", role="user", is_active=True, group_id=group.id))
db.commit()
db.refresh(alice)
root = User(username="root", nickname="Root", password_hash="x", role="admin", is_active=True, group_id=group.id)
db.add(root)
db.add(UserAllowlistEntry(username="root", role="admin", is_active=True, group_id=group.id))
db.commit()
db.refresh(root)
service = RuntimeProfileService(db)
row = service.get_or_create_for_user(alice)
config = json.loads(row.config_json)
config["jira"] = {
    "enabled": True,
    "instances": [{"name": "standin", "url": f"http://127.0.0.1:{jira_port}", "username": "alice", "token": JIRA_TOKEN}],
}
service.save_config(row, config)
members = {"alice": alice.id, "root": root.id}
db.close()

import app.web as web  # noqa: E402
from app.main import app  # noqa: E402
from app.repositories.user_repo import UserRepository  # noqa: E402


def signed_in(request):
    member = members.get(request.cookies.get("e2e_session") or "")
    if member is None:
        return None, "missing_session"
    session = SessionLocal()
    try:
        return UserRepository(session).get_by_id(member), None
    finally:
        session.close()


web._session_user_access = signed_in

import uvicorn  # noqa: E402

print("READY", flush=True)
uvicorn.run(app, host="127.0.0.1", port=portal_port, lifespan="off", log_level="warning")
