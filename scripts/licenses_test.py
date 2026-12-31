"""Tests of licenses.py, with made-up modules and packages. They need go."""

import tempfile
import unittest
from pathlib import Path
from unittest import mock

import licenses

MIT = """MIT License

Copyright (c) 2001 Somebody

Permission is hereby granted, free of charge, to any person obtaining a copy of
this software, to deal in the Software without restriction.

The above copyright notice and this permission notice shall be included in all
copies.
"""

BSD = """Copyright (c) 2002 Somebody Else. All rights reserved.

Redistribution and use in source and binary forms, with or without modification,
are permitted provided that the following conditions are met:

1. Redistributions of source code must retain the above copyright notice.
2. Redistributions in binary form must reproduce the above copyright notice.
"""

BSD3 = BSD + "3. Neither the name of the author may be used to endorse products.\n"

BUILD_SH = 'tags=omit_page\ngo build -tags="$tags" -o "$output" ./cmd/polynet\n'


class GoModules(unittest.TestCase):
    """A program in a module of its own that uses the module example.com/dep."""

    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.root = Path(temporary.name).resolve()
        self.app, self.dep = self.root / "app", self.root / "dep"
        self.write(
            "app/go.mod",
            "module example.com/app\n\ngo 1.25\n\n"
            "require example.com/dep v1.0.0\n\nreplace example.com/dep => ../dep\n",
        )
        self.write("app/main.go", 'package main\n\nimport _ "example.com/dep/sub"\n\nfunc main() {}\n')
        self.write("dep/go.mod", "module example.com/dep\n\ngo 1.25\n")
        self.write("dep/sub/sub.go", "package sub\n")
        self.write("dep/LICENSE", MIT)
        root = mock.patch.object(licenses, "ROOT", self.app)
        root.start()
        self.addCleanup(root.stop)

    def write(self, path, text):
        path = self.root / path
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(text, encoding="utf-8")

    def listed(self, tags=""):
        found = licenses.go_components([(self.app, ".", "linux", "amd64", tags)])
        return {component.name: component for component in found}

    def render(self):
        return licenses.render("polynet", self.listed().values())

    def test_a_module_and_the_go_library(self):
        listed = self.listed()
        self.assertEqual(sorted(listed), ["Go standard library and runtime", "example.com/dep"])
        self.assertEqual(listed["example.com/dep"].licenses, ["MIT"])
        self.assertIn("Copyright (c) 2001 Somebody", listed["example.com/dep"].sections[0][1])

    def test_a_license_in_a_directory_of_the_module(self):
        self.write("dep/sub/LICENSE", BSD)
        self.write("dep/unused/LICENSE", BSD3)
        component = self.listed()["example.com/dep"]
        self.assertEqual([title for title, _ in component.sections], ["LICENSE", "sub/LICENSE"])
        self.assertEqual(sorted(component.licenses), ["BSD-2-Clause", "MIT"])

    def test_a_notice(self):
        self.write("dep/NOTICE", "Dep\nCopyright 2003 A Third\n")
        self.assertIn("Copyright 2003 A Third", self.render())

    def test_no_license(self):
        (self.dep / "LICENSE").unlink()
        self.write("dep/NOTICE", "Dep\n")
        with self.assertRaisesRegex(licenses.Failure, "example.com/dep .*no license file"):
            self.listed()

    def test_a_license_for_part_of_a_module_is_not_enough(self):
        (self.dep / "LICENSE").unlink()
        self.write("dep/other/LICENSE", MIT)
        with self.assertRaisesRegex(licenses.Failure, "no license file"):
            self.listed()

    def test_an_unknown_license(self):
        self.write("dep/LICENSE", "You may use this on Tuesdays.\n")
        with self.assertRaisesRegex(licenses.Failure, "example.com/dep .*unknown license"):
            self.listed()

    def test_a_license_that_is_not_allowed(self):
        self.write("dep/LICENSE", licenses.read(licenses.TEXTS / "gpl-3.0.txt"))
        with self.assertRaisesRegex(licenses.Failure, "GPL is not an allowed license"):
            self.listed()

    def test_the_license_in_a_source_file(self):
        notice = "".join(f"// {line}\n" for line in BSD3.splitlines())
        self.write("dep/sub/copied.go", notice + "\npackage sub\n")
        self.write("dep/sub/more.go", notice + "\npackage sub\n")
        component = self.listed()["example.com/dep"]
        title, text = component.sections[-1]
        self.assertEqual(title, "From sub/copied.go (and 1 more)")
        self.assertIn("Copyright (c) 2002 Somebody Else", text)
        self.assertIn("BSD-3-Clause", component.licenses)

    def test_a_source_file_under_a_license_that_is_not_allowed(self):
        self.write(
            "dep/sub/copied.go",
            "/*\nThis is free software under the terms of the GNU General Public\nLicense.\n*/\npackage sub\n",
        )
        with self.assertRaisesRegex(licenses.Failure, "sub/copied.go: GPL is not an allowed license"):
            self.listed()

    def test_an_unknown_embedded_file(self):
        self.write("dep/sub/page.go", 'package sub\n\nimport _ "embed"\n\n//go:embed font.woff2\nvar font []byte\n')
        self.write("dep/sub/font.woff2", "a font")
        with self.assertRaisesRegex(licenses.Failure, "example.com/dep/sub embeds files .*font.woff2"):
            self.listed()

    def test_the_build_tags(self):
        self.write(
            "dep/sub/page.go",
            '//go:build !omit_page\n\npackage sub\n\nimport _ "embed"\n\n//go:embed font.woff2\nvar font []byte\n',
        )
        self.write("dep/sub/font.woff2", "a font")
        self.assertIn("example.com/dep", self.listed("omit_page"))
        with self.assertRaisesRegex(licenses.Failure, "font.woff2"):
            self.listed()

    def test_the_same_every_time(self):
        self.write("dep/sub/LICENSE", BSD)
        self.write("dep/NOTICE", "Dep\n")
        listed = list(self.listed().values())
        self.assertEqual(licenses.render("polynet", listed[::-1]), self.render())

    def test_reads_the_tags_from_the_build_script(self):
        self.write("app/scripts/build.sh", BUILD_SH)
        self.assertEqual(licenses.build_tags(), "omit_page")
        # Tags that the build does not get would leave out what is compiled in.
        self.write("app/scripts/build.sh", BUILD_SH.replace('-tags="$tags" ', ""))
        with self.assertRaisesRegex(licenses.Failure, "build.sh"):
            licenses.build_tags()


ISC_GRANT = "Permission to use, copy, modify, and/or distribute this software "


class Licenses(unittest.TestCase):
    def test_names(self):
        for text, names in [
            (MIT, ["MIT"]),
            (BSD, ["BSD-2-Clause"]),
            (BSD3, ["BSD-3-Clause"]),
            (licenses.read(licenses.TEXTS / "mpl-2.0.txt"), ["MPL-2.0"]),
            (licenses.read(licenses.TEXTS / "gpl-3.0.txt"), ["GPL"]),
            ("GNU GENERAL PUBLIC LICENSE\n Version 2, June 1991", ["GPL"]),
            ("Free software under the terms of the GNU General Public License.", ["GPL"]),
            ("GNU LESSER GENERAL PUBLIC LICENSE\n Version 3, 29 June 2007", ["LGPL-3.0"]),
            ("GNU LESSER GENERAL PUBLIC LICENSE\n Version 2.1, February 1999", ["LGPL-2.1"]),
            ("GNU AFFERO GENERAL PUBLIC LICENSE\n Version 3", ["AGPL"]),
            ("UNICODE LICENSE V3\n\nPermission is hereby granted, free of charge, to any person", ["Unicode-3.0"]),
            (ISC_GRANT + "for any purpose with or without fee is hereby granted.", ["0BSD"]),
            (ISC_GRANT + "for any purpose with or without fee is hereby granted, provided that the above "
             "copyright notice appear in all copies.", ["ISC"]),
            ("---- LLVM Exceptions to the Apache 2.0 License ----", ["Apache-2.0 WITH LLVM-exception"]),
            ("Permission to use, copy, modify, and distribute this\nsoftware is freely granted", ["SunPro"]),
            ("released to the public domain, as explained at\nhttp://creativecommons.org/publicdomain/zero/1.0/", ["CC0-1.0"]),
            ("Creative Commons Legal Code\n\nCC0 1.0 Universal\n\nCreative Commons is not a party", ["CC0-1.0"]),
            ("Creative Commons Legal Code\n\nAttribution 3.0 Unported", ["Creative Commons"]),
            ("Creative Commons Attribution-ShareAlike 4.0 International License", ["Creative Commons"]),
            ("See <http://creativecommons.org/licenses/by-sa/4.0/>.", ["Creative Commons"]),
        ]:
            with self.subTest(names=names):
                self.assertEqual(licenses.licenses_in(text), names)


class EasyTierCore(unittest.TestCase):
    def test_the_list_is_of_the_core_in_easytier_go(self):
        with tempfile.TemporaryDirectory() as temporary:
            path = Path(temporary) / "easytier-core.txt"
            header = ["Libraries in the core.", "EasyTier commit " + "a" * 40]
            listed = [licenses.Component("two words", "1.0", "https://example.com", ["MIT"])]
            path.write_text(licenses.document(header, listed), encoding="utf-8")
            (library,) = licenses.easytier_core("a" * 40, path)
            self.assertEqual((library.name, library.version), ("two words", "1.0"))
            self.assertEqual(library.block(), listed[0].block())
            for commit, file in (("b" * 40, path), ("a" * 40, path.with_name("missing.txt"))):
                with self.assertRaisesRegex(licenses.Failure, r"python3 scripts/easytier_licenses\.py"):
                    licenses.easytier_core(commit, file)


class SwiftPackages(unittest.TestCase):
    def test_what_is_linked(self):
        def target(name, *dependencies, kind="regular"):
            return {"name": name, "type": kind, "dependencies": list(dependencies)}

        def product(name):
            return {"name": name, "targets": [name]}

        manifests = {
            ".": {
                "dependencies": [{"sourceControl": [{"identity": "far"}]}],
                "products": [product("App")],
                "targets": [
                    target(
                        "App",
                        {"byName": ["Model", None]},
                        {"byName": ["Far", None]},
                        {"product": ["Mac", "far", None, {"platformNames": ["macos"]}]},
                        {"product": ["Linux", "far", None, {"platformNames": ["linux"]}]},
                        {"target": ["Generator", None]},
                    ),
                    target("Model"),
                    target("Generator", {"byName": ["Syntax", None]}, kind="macro"),
                    target("Syntax"),
                ],
            },
            "far": {
                "dependencies": [],
                "products": [product("Far"), product("Mac"), product("Linux"), product("Tool")],
                "targets": [target("Far"), target("Mac"), target("Linux"), target("Tool")],
            },
        }
        linked = licenses.linked_targets(manifests.__getitem__, [(".", "App")])
        self.assertEqual(linked, {(".", "App"), (".", "Model"), ("far", "Far"), ("far", "Mac")})


class Check(unittest.TestCase):
    def test_says_what_changed(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            listed = [licenses.Component("example.com/new", "v2", "https://example.com")]
            text = licenses.render("polynet", listed)
            path = root / "polynet.txt"
            path.write_text(text.replace("example.com/new v2", "example.com/old v1"), encoding="utf-8")
            with mock.patch.object(licenses, "ROOT", root):
                problem = licenses.outdated("polynet", path, text)
                self.assertIn("new: example.com/new v2", problem)
                self.assertIn("gone: example.com/old v1", problem)
                self.assertIn("python3 scripts/licenses.py polynet", problem)
                path.write_text(text, encoding="utf-8")
                self.assertIsNone(licenses.outdated("polynet", path, text))


if __name__ == "__main__":
    unittest.main()
