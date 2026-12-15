"""Exercise the guest's real APT solver against an isolated, simulation-only index."""

import socket
import tempfile


def check_php_solver():
    assert socket.gethostname() == "lima-harbor-bootstrap"
    with tempfile.TemporaryDirectory() as folder:
        root = Path(folder)
        source = root / "source.list"
        source.write_text("deb file:/tmp/harbor-test ./\n")
        status = root / "status"
        status.write_text("".join(
            f"Package: {p}\nStatus: install ok installed\nArchitecture: arm64\nVersion: 1\nDescription: lab\n\n"
            for p in ("php-common", "php-json")
        ))

        def entry(name, deps=""):
            return (
                f"Package: {name}\nArchitecture: arm64\nVersion: 2\nSize: 1234\nSHA256: {'1' * 64}\n"
                f"Filename: pool/{name}.deb\nDescription: lab\n"
                + (f"Depends: {deps}\n" if deps else "") + "\n"
            )

        (root / "_tmp_harbor-test_._Packages").write_text(
            entry("php8.5-fpm", "php8.6-cli | php8.5-cli, libapache2-mod-php8.6 | php8.5-common, php-common (>= 2) | php8.5-common")
            + entry("php8.6-cli", "php-json (>= 2)") + entry("php8.5-cli")
            + entry("libapache2-mod-php8.6", "apache2-bin") + entry("apache2-bin")
            + entry("php8.5-common") + entry("php-common") + entry("php-json")
        )
        apt = [
            "apt-get", "--no-install-recommends", "--no-remove",
            "-o", "Dir::Etc::sourcelist=" + str(source), "-o", "Dir::Etc::sourceparts=-",
            "-o", "Dir::State::lists=" + folder, "-o", "Dir::State::status=" + str(status),
        ]
        cmd = ["install", "php8.5-fpm"]
        original = install_packages(apt, "-s", cmd, "")
        for name in ("apache2-bin", "php8.6-cli", "php-common", "php-json"):
            assert "Inst " + name in original, original
        prefs = php_preferences("php8.5", "php-common installed 1\nphp-json installed 1")
        result = install_packages(apt, "-s", cmd, prefs)
        assert set(re.findall(r"^Inst (\S+)", result, re.M)) == {"php8.5-cli", "php8.5-common", "php8.5-fpm"}, result
        check_install(result, "php8.5", "/usr/bin/php8.4", True)


check_php_solver()
