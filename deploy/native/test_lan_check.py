import importlib.util
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch
import ssl

spec = importlib.util.spec_from_file_location("lan", Path(__file__).with_name("lan_check.py"))
lan = importlib.util.module_from_spec(spec)
spec.loader.exec_module(lan)


class AccessTest(unittest.TestCase):
    def test_reload_restart_revoke_and_custom_ports(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            rules = '-P INPUT DROP\n'
            def read(cmd):
                self.assertIn(cmd[0], ('iptables','ip'))
                return rules if cmd[0] == 'iptables' else 'route dev lan'
            def report():
                return lan.host(8443,7881,'10.0.0.20',root,read)
            self.assertEqual(report()['web_listener'],'unknown')
            (root/'tcp').write_text('head\n0: 0100007F:20FB 0 0A\n')
            self.assertEqual(report()['web_listener'],'loopback')
            (root/'tcp').write_text('head\n0: 00000000:20FB 0 0A\n')
            (root/'udp').write_text('head\n0: 00000000:1EC9 0 07\n')
            self.assertEqual(report()['web_listener'],'bound')
            self.assertEqual(report()['media_listener'],'bound')
            self.assertEqual(report()['return_route'],'found')
            self.assertEqual(report()['firewall'],'filtering_possible')
            rules += '-A INPUT -p tcp --dport 8443 -j ACCEPT\n'
            self.assertEqual(report()['firewall'],'explicit_rule_seen')
            self.assertEqual(report(),report())
            rules = '-P INPUT DROP\n'
            self.assertEqual(report()['firewall'],'filtering_possible')
            self.assertEqual(report()['lan_https'],'not_tested')
            self.assertEqual(report()['two_way_audio'],'not_tested')

    def test_peer_no_redirect_no_assumed_audio(self):
        with patch.object(lan.http.client, 'HTTPSConnection') as connect:
            conn = connect.return_value
            resp = conn.getresponse.return_value
            resp.status = 302
            self.assertEqual(lan.peer('10.0.0.10',7577),'not_ready')
            resp.status = 200
            resp.read.return_value = b'{"status":"ok"}'
            self.assertEqual(lan.peer('10.0.0.10',7577),'ready')
            conn.request.side_effect = ssl.SSLCertVerificationError()
            self.assertEqual(lan.peer('10.0.0.10',7577),'certificate_untrusted')
            conn.request.side_effect = TimeoutError()
            self.assertEqual(lan.peer('10.0.0.10',7577),'timeout')
            conn.request.side_effect = ConnectionRefusedError()
            self.assertEqual(lan.peer('10.0.0.10',7577),'refused')
        for value in ('0.0.0.0','127.0.0.1','224.0.0.1','192.0.2.1'):
            with self.assertRaises(ValueError):
                lan.private(value)
