import unittest

from provision_database import provision_grants


class ProvisionGrantsTests(unittest.TestCase):
    def test_only_exact_schema_scope(self):
        usage = "GRANT USAGE ON *.* TO `my_app`@`localhost`"
        grants = r"GRANT ALL PRIVILEGES ON `my\_app`.* TO `my_app`@`localhost`"
        provision_grants("my_app", [usage, grants], False)
        for bad in ([usage], [usage, grants, grants], [usage, grants+" WITH GRANT OPTION"],
                    [usage, grants.replace(r"\_", "_")], [usage, grants.replace(r"`my\_app`", "*")]):
            with self.assertRaises(ValueError):
                provision_grants("my_app", bad, False)
