"""Minimize comments that tell readers to execute a remote PowerShell script."""

import html
import json
import os
from pathlib import Path
import re
import unicodedata
import urllib.request


TRUSTED = {"OWNER", "MEMBER", "COLLABORATOR"}
EXECUTE = r"\b(?:iex|invoke-expression)\b"
FETCH = r"\b(?:irm|iwr|invoke-restmethod|invoke-webrequest|curl|wget)\b"
DOWNLOAD = r"\.downloadstring\s*\("

# Match the command structure even when the address is assembled at runtime.
# An ordinary download, diagnostic log or mention of both cmdlets is fine.
DIRECT = re.compile(
    rf"""{EXECUTE}(?:\s+-command\b)?[\s($&'"]+(?:{FETCH}(?=[\s('"])|[^;|\n]{{0,128}}{DOWNLOAD})"""
)
PIPE = re.compile(rf"""(?:{FETCH}|{DOWNLOAD})[^;|\n]{{0,1024}}\|\s*&?\s*['"]?{EXECUTE}""")


def suspicious(body):
    text = unicodedata.normalize("NFKC", html.unescape(body)).casefold()
    text = re.sub(r"`\r?\n", "", text)
    text = "".join(c for c in text if c != "`" and unicodedata.category(c) != "Cf")
    return bool(DIRECT.search(text) or PIPE.search(text))


LOOKUP = """
query($id: ID!) {
  node(id: $id) {
    ... on IssueComment {
      repository { nameWithOwner }
      authorAssociation body isMinimized viewerCanMinimize
    }
  }
}
"""
MINIMIZE = """
mutation($id: ID!) {
  minimizeComment(input: {subjectId: $id, classifier: SPAM}) {
    minimizedComment { isMinimized }
  }
}
"""


def graphql(query, node_id):
    request = urllib.request.Request(
        os.environ["GITHUB_GRAPHQL_URL"],
        data=json.dumps({"query": query, "variables": {"id": node_id}}).encode(),
        headers={
            "Authorization": "Bearer " + os.environ["GITHUB_TOKEN"],
            "Content-Type": "application/json",
        },
    )
    with urllib.request.urlopen(request, timeout=15) as response:
        result = json.load(response)
    errors = result.get("errors")
    if errors:
        # A comment can be deleted between the webhook and the lookup.
        if query == LOOKUP and all(e.get("type") == "NOT_FOUND" and e.get("path") == ["node"] for e in errors):
            return {"node": None}
        raise RuntimeError("GitHub GraphQL request failed. Check workflow permissions.")
    return result["data"]


def moderate(event, api=graphql):
    comment = event["comment"]
    if comment["author_association"] in TRUSTED or not suspicious(comment["body"]):
        return False

    # An edit or a previous moderation action may have overtaken this event.
    node_id = comment["node_id"]
    current = api(LOOKUP, node_id)["node"]
    if not current or current["isMinimized"] or current["authorAssociation"] in TRUSTED:
        return False
    if current["repository"]["nameWithOwner"] != event["repository"]["full_name"]:
        raise RuntimeError("Unexpected comment repository")
    if not suspicious(current["body"]):
        return False
    if not current["viewerCanMinimize"]:
        raise RuntimeError("The workflow token cannot minimize this comment")
    result = api(MINIMIZE, node_id)["minimizeComment"]
    if not result["minimizedComment"]["isMinimized"]:
        raise RuntimeError("GitHub did not confirm comment moderation")
    return True


if __name__ == "__main__":
    event = json.loads(Path(os.environ["GITHUB_EVENT_PATH"]).read_bytes())
    if moderate(event):
        print(f"Minimized comment {int(event['comment']['id'])} on #{int(event['issue']['number'])} as spam.")
