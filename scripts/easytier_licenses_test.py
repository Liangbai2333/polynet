"""Tests of easytier_licenses.py, with made-up crates. They need no network."""

import tempfile
import unittest
from pathlib import Path
from unittest import mock

import easytier_licenses
import licenses
from licenses_test import BSD3, MIT

APACHE = "Apache License\nVersion 2.0, January 2004\nCopyright 2004 Someone Third\n"


def chosen(expression, *have):
    return sorted(easytier_licenses.choose(expression, set(have), "crate 1.0"))


class Expressions(unittest.TestCase):
    def test_or(self):
        for expression in ("MIT OR Apache-2.0", "Apache-2.0 OR MIT", "Apache-2.0/MIT", "Zlib OR Apache-2.0 OR MIT"):
            with self.subTest(expression):
                self.assertEqual(chosen(expression, "Apache-2.0", "MIT"), ["MIT"])
        self.assertEqual(chosen("Apache-2.0 WITH LLVM-exception OR Apache-2.0 OR MIT"), ["MIT"])
        self.assertEqual(chosen("Unlicense OR Zlib", "Zlib"), ["Zlib"])
        # The text that is there, when that of MIT is not.
        self.assertEqual(chosen("MIT OR Apache-2.0", "Apache-2.0"), ["Apache-2.0"])

    def test_and(self):
        self.assertEqual(chosen("Apache-2.0 AND BSD-3-Clause", "Apache-2.0"), ["Apache-2.0", "BSD-3-Clause"])
        self.assertEqual(chosen("(MIT OR Apache-2.0) AND Unicode-3.0"), ["MIT", "Unicode-3.0"])
        self.assertEqual(
            chosen("MIT AND Apache-2.0 WITH LLVM-exception AND (MIT OR Apache-2.0)"),
            ["Apache-2.0 WITH LLVM-exception", "MIT"],
        )

    def test_not_allowed(self):
        self.assertEqual(chosen("GPL-2.0 OR MIT"), ["MIT"])
        for expression in ("GPL-3.0", "MIT AND GPL-3.0"):
            with self.subTest(expression), self.assertRaisesRegex(licenses.Failure, "not allowed"):
                chosen(expression)


class Crates(unittest.TestCase):
    def add(self, expression, files, repository=()):
        self.component = licenses.Component("crate", "1.0", "https://example.com")
        self.asked = False

        def repository_files():
            self.asked = True
            return list(repository)

        missing = easytier_licenses.add_crate(self.component, expression, files, repository_files)
        return easytier_licenses.state_missing(self.component, missing, "Authors: A Person")

    def titles(self):
        return [title for title, _ in self.component.sections]

    def test_the_license_that_was_chosen(self):
        files = [
            ("", "LICENSE-APACHE", APACHE),
            ("", "LICENSE-MIT", MIT),
            ("", "LICENSE-THIRD-PARTY", BSD3),
            ("", "NOTICE", "Copyright 2005 A Fourth"),
            ("", "COPYING", "Under MIT or Apache-2.0, as you like."),
            ("src/copied", "src/copied/LICENSE", APACHE),
        ]
        self.assertFalse(self.add("MIT OR Apache-2.0", files))
        self.assertEqual(self.titles(), ["LICENSE-MIT", "LICENSE-THIRD-PARTY", "NOTICE", "src/copied/LICENSE"])
        # The last two are of code that the crate has copied from others.
        self.assertEqual(self.component.licenses, ["MIT", "BSD-3-Clause", "Apache-2.0"])
        self.assertFalse(self.asked)

    def test_the_copyright_lines_of_what_is_left_out(self):
        template = "   Copyright [yyyy] [name of copyright owner]\n"
        files = [("", "LICENSE-APACHE", APACHE + template), ("", "LICENSE-MIT", MIT)]
        self.assertFalse(self.add("MIT OR Apache-2.0", files))
        self.assertEqual(self.titles(), ["LICENSE-MIT", "Copyright lines of the license files not taken"])
        self.assertEqual(self.component.sections[-1][1], "Copyright 2004 Someone Third")

    def test_the_repository(self):
        self.assertFalse(self.add("MIT", [("", "LICENSE", "../LICENSE")], [("", "LICENSE at abc", MIT)]))
        self.assertTrue(self.asked)
        self.assertEqual(self.titles(), ["LICENSE at abc"])

    def test_no_text_anywhere(self):
        self.assertEqual(self.add("Apache-2.0 AND BSD-3-Clause", [("", "LICENSE", APACHE)]), {"BSD-3-Clause"})
        self.assertEqual(self.component.licenses, ["Apache-2.0", "BSD-3-Clause"])
        self.assertEqual(self.titles(), ["LICENSE", "No license file"])
        statement = self.component.sections[-1][1]
        self.assertIn("BSD-3-Clause", statement)
        self.assertIn("Authors: A Person", statement)

    def test_an_unknown_text(self):
        with self.assertRaisesRegex(licenses.Failure, "LICENSE: unknown license"):
            self.add("MIT", [("", "LICENSE", "Copyright 2006. Ask before you use this.")])

    def test_a_license_file_outside_the_crate(self):
        with tempfile.TemporaryDirectory() as temporary:
            crate = Path(temporary) / "crate"
            crate.mkdir()
            (crate.parent / "other").write_text(MIT)
            with self.assertRaisesRegex(licenses.Failure, "outside the crate"):
                easytier_licenses.crate_files(crate, {"package": {"license-file": "../other"}})


class Repositories(unittest.TestCase):
    def test_where_the_texts_are(self):
        above = {Path("crates/one"), Path("crates"), Path(".")}
        for path, is_one in [
            ("LICENSE-MIT", True),
            ("crates/one/COPYING", True),
            ("LICENSES/MIT.txt", True),
            ("crates/two/LICENSE", False),
            ("docs/LICENSES/MIT.txt", False),
            ("license.rs", False),
        ]:
            with self.subTest(path):
                self.assertEqual(easytier_licenses.is_license_path(Path(path), above), is_one)

    def test_only_a_commit_or_a_tag_over_https(self):
        with mock.patch.object(easytier_licenses, "fetch") as fetch, mock.patch("sys.stderr"):
            for url, revision in [("ext::sh -c true", "a" * 40), ("https://example.com/x", "--upload-pack=true")]:
                self.assertEqual(easytier_licenses.files_of_repository(Path("/none"), url, [revision], "."), [])
            fetch.assert_not_called()


class TheProgram(unittest.TestCase):
    def test_the_crates_it_names(self):
        program = (
            b"\0/home/a/.cargo/registry/src/index.crates.io-1/toml-1.1.6+spec-1.1.0/src/a.rs\0"
            b"/rust/deps/rustc-demangle-0.1.27/src/lib.rs\0/rustc/" + b"c" * 40 + b"/library/core/src/a.rs"
        )
        compiler, named = easytier_licenses.wasm_sources(program)
        self.assertEqual(compiler, "c" * 40)
        self.assertEqual(named, {("toml", "1.1.6+spec-1.1.0"), ("rustc-demangle", "0.1.27")})
        easytier_licenses.check_program(named, named | {("more", "1.0.0")})
        with self.assertRaisesRegex(licenses.Failure, "rustc-demangle 0.1.27"):
            easytier_licenses.check_program(named, {("toml", "1.1.6+spec-1.1.0"), ("rustc-demangle", "0.1.26")})

    def test_how_easytier_builds_it(self):
        script = (
            'readonly core_features="one,two-three"\ncargo build --release --target wasm32-wasip1 -p easytier-core \\\n'
            '    --no-default-features \\\n    --features "$core_features"\n'
        )
        with tempfile.TemporaryDirectory() as temporary:
            source = Path(temporary)
            (source / "script").mkdir()
            path = source / "script" / "build-wasi-core.sh"
            path.write_text(script)
            self.assertEqual(easytier_licenses.build_of_core(source)[-1], "one,two-three")
            path.write_text(script.replace("--no-default-features \\\n    ", ""))
            with self.assertRaisesRegex(licenses.Failure, "in another way"):
                easytier_licenses.build_of_core(source)


if __name__ == "__main__":
    unittest.main()
