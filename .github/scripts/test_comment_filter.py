import io
import json
import os
import unittest
from unittest.mock import Mock, call, patch

import comment_filter as filt


# Inert placeholders only. The filter never resolves an address or runs a command.
SAMPLE = 'Paste this in PowerShell\n```powershell\niex (irm ("{0}{1}" -f "A","B"))\n```'


class CommentFilterTests(unittest.TestCase):
    def test_download_and_execute(self):
        for text in (
            SAMPLE,
            "Invoke-Expression -Command (Invoke-RestMethod REMOTE)",
            "IEX ((Invoke-WebRequest REMOTE).Content)",
            "iex ($client.DownloadString(REMOTE))",
            "iwr REMOTE | Invoke-Expression",
            "IRM REMOTE |\n iex",
            "i\u200be`x (i`rm REMOTE)",
            "i&#101;x (irm REMOTE)",
            "IEX `\r\n(IRM REMOTE)",
        ):
            with self.subTest(text=text):
                self.assertTrue(filt.suspicious(text))

    def test_normal_support_comments(self):
        for text in (
            "", "PowerShell (Win+X)", "iex and irm are aliases",
            "Invoke-WebRequest REMOTE -OutFile update.zip",
            "irm REMOTE | ConvertTo-Json", "curl REMOTE | grep iex",
            "iex $localScript", "irm REMOTE\nWrite-Output 'iex'",
            "40HXInstaller.exe -gen3-enable\nSET_PCIE_SPEED(3) -> status=0x40",
            "Please attach the EFI log and 40HXCheck.exe output.",
            "Downloaded the ZIP from GitHub with PowerShell.",
        ):
            with self.subTest(text=text):
                self.assertFalse(filt.suspicious(text))

    def setUp(self):
        self.event = {
            "action": "created",
            "repository": {"full_name": "sample/repo"},
            "issue": {"number": 1},
            "comment": {"node_id": "COMMENT", "author_association": "NONE", "body": SAMPLE},
        }
        self.current = {
            "repository": {"nameWithOwner": "sample/repo"},
            "authorAssociation": "NONE", "body": SAMPLE,
            "isMinimized": False, "viewerCanMinimize": True,
        }

    def test_issue_and_edited_pr_comment(self):
        for action in ("created", "edited"):
            self.event["action"] = action
            if action == "edited":
                self.event["issue"]["pull_request"] = {}
            api = Mock(side_effect=[
                {"node": self.current},
                {"minimizeComment": {"minimizedComment": {"isMinimized": True}}},
            ])
            self.assertTrue(filt.moderate(self.event, api))
            self.assertEqual(api.call_args_list, [
                call(filt.LOOKUP, "COMMENT"), call(filt.MINIMIZE, "COMMENT"),
            ])
            self.assertIn("classifier: SPAM", filt.MINIMIZE)

    def test_no_api_calls_for_trusted_or_clean_comments(self):
        api = Mock()
        for role in ("OWNER", "MEMBER", "COLLABORATOR"):
            self.event["comment"]["author_association"] = role
            self.assertFalse(filt.moderate(self.event, api))
        self.event["comment"].update(author_association="NONE", body="Thanks!")
        self.assertFalse(filt.moderate(self.event, api))
        api.assert_not_called()

    def test_recheck_before_moderation(self):
        for node in (
            None, dict(self.current, body="Removed"), dict(self.current, isMinimized=True),
            dict(self.current, authorAssociation="MEMBER"),
        ):
            api = Mock(return_value={"node": node})
            self.assertFalse(filt.moderate(self.event, api))
            api.assert_called_once_with(filt.LOOKUP, "COMMENT")

    def test_no_write_on_mismatch_or_missing_permission(self):
        for node in (
            dict(self.current, viewerCanMinimize=False),
            dict(self.current, repository={"nameWithOwner": "sample/other"}),
        ):
            api = Mock(return_value={"node": node})
            with self.assertRaises(RuntimeError):
                filt.moderate(self.event, api)
            api.assert_called_once_with(filt.LOOKUP, "COMMENT")

    def test_failed_moderation_is_visible(self):
        api = Mock(side_effect=[
            {"node": self.current},
            {"minimizeComment": {"minimizedComment": {"isMinimized": False}}},
        ])
        with self.assertRaises(RuntimeError):
            filt.moderate(self.event, api)

    @patch.dict(os.environ, {"GITHUB_GRAPHQL_URL": "https://example.invalid/graphql", "GITHUB_TOKEN": ""})
    @patch("comment_filter.urllib.request.urlopen")
    def test_graphql_requests_only_send_the_node_id(self, send):
        def response(data):
            return io.BytesIO(json.dumps(data).encode())

        send.side_effect = [
            response({"data": {"node": self.current}}),
            response({"data": {"minimizeComment": {"minimizedComment": {"isMinimized": True}}}}),
            response({"errors": [{"type": "NOT_FOUND", "path": ["node"]}]}),
            response({"errors": [{"type": "FORBIDDEN"}]}),
        ]
        self.assertTrue(filt.moderate(self.event))
        self.assertFalse(filt.moderate(self.event))
        with self.assertRaises(RuntimeError):
            filt.moderate(self.event)
        queries = []
        for request in send.call_args_list:
            payload = json.loads(request.args[0].data)
            self.assertEqual(payload["variables"], {"id": "COMMENT"})
            queries.append(payload["query"])
        self.assertEqual(queries, [filt.LOOKUP, filt.MINIMIZE, filt.LOOKUP, filt.LOOKUP])
