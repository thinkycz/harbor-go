from unittest import TestCase
from unittest.mock import patch
import ssl
import outage_probe as probe


class OutageProbeTest(TestCase):
    def test_exact_status_and_failures(self):
        pair = ("https://example.test/", 302)
        probe.validate(dict([pair]))
        with patch.object(probe, "first_status", side_effect=[302, 301, 500, ssl.SSLError(), TimeoutError()]):
            for expected in ["healthy", "needs_confirmation", "unexpected_response", "tls_failure", "unreachable"]:
                self.assertEqual(probe.check(pair)["status"], expected)

    def test_refuse_internal_or_private_config(self):
        for url in ["https://user@example.test/", "http://example.test/", "https://example.test/?key=x"]:
            with self.assertRaises(ValueError):
                probe.validate({url: 200})
        with patch.object(probe.socket, "getaddrinfo", return_value=[(None, None, None, None, ("127.0.0.1",443))]):
            self.assertEqual(probe.check(("https://example.test/", 200))["status"], "invalid_target")
