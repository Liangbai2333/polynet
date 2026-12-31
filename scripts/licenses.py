#!/usr/bin/env python3
"""Writes the licenses of the third-party software in what Polynet releases.

    scripts/licenses.py [--check] [polynet] [windows] [mac]

polynet is the command line program and service, windows the app and service for
Windows, mac Polynet.app; without names, all three. They go into licenses/, and
--check compares instead of writing. Only what is compiled in is listed.

Nothing is downloaded: Go libraries come from the module cache, Swift packages
from where Xcode has checked them out in apps/macos, and what is in the EasyTier
core from licenses/easytier-core.txt, which scripts/easytier_licenses.py writes.
"""

import argparse
import json
import os
import re
import subprocess
import sys
from dataclasses import dataclass, field
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
# The texts that no library ships, as published at gnu.org/licenses/gpl-3.0.txt
# and mozilla.org/media/MPL/2.0/index.txt.
TEXTS = Path(__file__).resolve().parent / "license-texts"

# Anything else, the GPL in particular, needs a decision before it goes into a
# release.
ALLOWED = {
    "0BSD",
    "Apache-2.0",
    "Apache-2.0 WITH LLVM-exception",
    "BSD-1-Clause",
    "BSD-2-Clause",
    "BSD-3-Clause",
    "CC0-1.0",
    "ISC",
    "LGPL-3.0",
    "MIT",
    "MPL-2.0",
    "SunPro",
    "Unicode-3.0",
    "Unlicense",
    "Zlib",
}

# Embedded files can be of anybody, under other licenses than the code around
# them, such as the font and scripts of a web page. So each one has to be known.
EMBEDDED = {
    "github.com/easytier/easytier/easytier-go/internal/artifact": {"easytier_core.wasm"},
    "github.com/egoist/mygo/internal/bridge": {"bridge.js", "browser.js", "console.js"},
    "github.com/egoist/mygo/internal/gpu/d3d11": {"classes.hlsl", "effect.hlsl", "shader.hlsl"},
    "github.com/egoist/mygo/internal/l10n": {"en.json", "messages/en.json"},
    "github.com/egoist/mygo/internal/publicsuffix": {"data/children", "data/nodes", "data/text"},
    "github.com/egoist/mygo/internal/windows": {"keys.js"},
    "golang.org/x/net/publicsuffix": {"data/children", "data/nodes", "data/text"},
    "google.golang.org/protobuf/internal/editiondefaults": {"editions_defaults.binpb"},
    "tailscale.com": {"ALPINE.txt", "VERSION.txt", "go.toolchain.next.rev", "go.toolchain.rev"},
    "tailscale.com/net/dnsfallback": {"dns-fallback-servers.json"},
}

# The packages that carry the Public Suffix List, which has a license of its own.
SUFFIX_LISTS = {"github.com/egoist/mygo/internal/publicsuffix", "golang.org/x/net/publicsuffix"}

EASYTIER = "github.com/easytier/easytier/easytier-go"
EASYTIER_CORE = ROOT / "licenses" / "easytier-core.txt"
RULE = "=" * 80

NOTES = {
    "tailscale.com": "Polynet's in-memory TUN device is adapted from a test of this module's tsnet\n"
    "package, under the license below.",
}

OUTPUTS = {
    "polynet": "the polynet command line program and background service for macOS",
    "windows": "Polynet for Windows: the app, the background service and wintun.dll",
    "mac": "Polynet.app for macOS, including the polynet inside it",
}


class Failure(Exception):
    pass


# Licenses, by their text.


def flat(text):
    text = text.replace("“", '"').replace("”", '"').replace("``", '"').replace("''", '"')
    return " ".join(text.split())


FORBIDDEN = [
    ("AGPL", r"GNU AFFERO GENERAL PUBLIC LICENSE"),
    ("GPL", r"GNU GENERAL PUBLIC LICENSE|under the terms of the GNU (Affero )?General Public License"),
    ("BSD-4-Clause", r"All advertising materials mentioning"),
    ("SSPL", r"Server Side Public License"),
    ("BUSL", r"Business Source License"),
    ("Commons Clause", r"Commons Clause"),
    # Any but CC0, whose own text names Creative Commons.
    ("Creative Commons", r"Creative Commons(?! Legal Code CC0| is not a party| Zero| CC0)|creativecommons\.org/licenses/"),
]


def licenses_in(text):
    """The names of the licenses that a text holds."""
    text = flat(text)
    found = [name for name, pattern in FORBIDDEN if re.search(pattern, text)]

    def has(pattern, flags=re.I):
        return re.search(pattern, text, flags) is not None

    for version in re.findall(r"GNU LESSER GENERAL PUBLIC LICENSE Version ([\d.]+)", text):
        found.append("LGPL-3.0" if version == "3" else "LGPL-" + version)
    if has(r"Apache License Version 2\.0, January 2004|Licensed under (the )?Apache License,? (Version |v)2\.0"):
        found.append("Apache-2.0")
    if has(r"LLVM Exceptions to the Apache 2\.0 License"):
        found.append("Apache-2.0 WITH LLVM-exception")
    if has(r"Mozilla Public License,? Version 2\.0"):
        found.append("MPL-2.0")
    if has(r"Permission is hereby granted, free of charge, to any person") and has(
        r"The above copyright notice and this permission notice"
    ):
        found.append("MIT")
    if has(r"Redistribution and use in source and binary forms"):
        if has(r"Neither the name|may not be used to endorse|names? of (its |the )?(\w+ )?contributors may"):
            found.append("BSD-3-Clause")
        elif has(r"Redistributions in binary form must reproduce"):
            found.append("BSD-2-Clause")
        else:
            found.append("BSD-1-Clause")
    if has(r"Permission to use, copy, modify, (and/or|and) distribute this software for any purpose") and has(
        r"provided that the above copyright notice"
    ):
        found.append("ISC")
    # ISC without its condition.
    if has(r"Permission to use, copy, modify, and/or distribute this software for any purpose with or without fee is hereby granted\."):
        found.append("0BSD")
    if has(r"Permission to use, copy, modify, and distribute this software is freely granted"):
        found.append("SunPro")
    if has(r"UNICODE LICENSE V3"):
        found.append("Unicode-3.0")
    if has(r"creativecommons\.org/publicdomain/zero/1\.0|CC0 1\.0 Universal"):
        found.append("CC0-1.0")
    if has(r"Permission is granted to anyone to use this software for any purpose") and has(
        r"must not be misrepresented"
    ):
        found.append("Zlib")
    if has(r"This is free and unencumbered software released into the public domain"):
        found.append("Unlicense")
    return found


def allowed_licenses(text, where):
    found = licenses_in(text)
    if not found:
        raise Failure(f"{where}: unknown license")
    refused = [name for name in found if name not in ALLOWED]
    if refused:
        raise Failure(f"{where}: {', '.join(refused)} is not an allowed license")
    return found


# License files and the notices in source files.

LICENSE_FILE = re.compile(r"(un)?(licen[cs]e|copying|copyright|notices?)([-._].*)?", re.I)
CODE = {".c", ".go", ".h", ".py", ".rs", ".sh", ".swift", ".tmpl"}


def license_files(directory):
    return [
        path
        for path in sorted(directory.iterdir())
        if path.is_file() and LICENSE_FILE.fullmatch(path.name) and path.suffix.lower() not in CODE
    ]


def is_notice(path):
    return path.name.lower().startswith("notice")


def clean(text):
    return "\n".join(line.rstrip() for line in text.splitlines()).strip("\n")


def read(path):
    try:
        text = path.read_text(encoding="utf-8-sig")
    except (OSError, UnicodeDecodeError) as error:
        raise Failure(f"cannot read {path}: {error}") from error
    return clean(text)


TOKEN = re.compile(
    r'(?P<block>/\*.*?\*/)|(?P<line>//[^\n]*)|"(?:\\.|[^"\\\n])*"|\'(?:\\.|[^\'\\\n])+\'|`[^`]*`', re.S
)
GRANT = re.compile(
    r"Redistribution and use in source and binary|Permission is hereby granted|Permission to use, copy"
    r"|Permission is granted to anyone|GNU (Affero |Lesser )?General Public License|free and unencumbered software",
    re.I,
)


def comments(source):
    """The comments of a source file, with adjacent line comments as one."""
    lines, end = [], 0
    for token in TOKEN.finditer(source):
        kind = token.lastgroup
        if kind is None:
            continue
        adjacent = kind == "line" and source[end : token.start()].strip() == "" and source[end : token.start()].count("\n") == 1
        if lines and not adjacent:
            yield "\n".join(lines)
            lines = []
        if kind == "line":
            lines.append(token.group()[2:])
            end = token.end()
        else:
            body = token.group()[2:-2]
            yield "\n".join(re.sub(r"^\s*\*( |$)", "", line) for line in body.split("\n"))
    if lines:
        yield "\n".join(lines)


def source_notices(files, base):
    """The licenses that source files hold in their comments, which no license
    file has to repeat. Returns (text, names of the files)."""
    notices = {}
    for path in sorted(files):
        source = path.read_text(encoding="utf-8", errors="replace")
        if not GRANT.search(re.sub(r"\n[ \t]*(//|\*)?", " ", source)):
            continue
        for comment in comments(source):
            if not GRANT.search(flat(comment)):
                continue
            text = "\n".join(line.rstrip() for line in comment.split("\n")).strip("\n")
            notices.setdefault(flat(text), (text, []))[1].append(path.relative_to(base).as_posix())
    return list(notices.values())


@dataclass
class Component:
    name: str
    version: str
    url: str
    licenses: list = field(default_factory=list)
    notes: list = field(default_factory=list)
    sections: list = field(default_factory=list)  # (title, text)

    def add(self, title, text, where):
        for name in allowed_licenses(text, where):
            if name not in self.licenses:
                self.licenses.append(name)
        self.sections.append((title, text))

    def add_files(self, files, base):
        for path in files:
            title, text = path.relative_to(base).as_posix(), read(path)
            if is_notice(path):
                self.sections.append((title, text))
            else:
                self.add(title, text, f"{self.name} {self.version}, {title}")

    def add_notices(self, sources, base):
        have = [flat(text) for _, text in self.sections]
        for text, files in source_notices(sources, base):
            if any(flat(text) in other for other in have):
                continue
            title = "From " + files[0] + (f" (and {len(files) - 1} more)" if len(files) > 1 else "")
            self.add(title, text, f"{self.name} {self.version}, {files[0]}")

    def add_gpl(self):
        # The LGPL only adds permissions to the GPL, so it needs both texts.
        if "LGPL-3.0" in self.licenses:
            self.sections.append(("GNU General Public License, version 3", read(TEXTS / "gpl-3.0.txt")))

    def block(self):
        out = [f"{self.name} {self.version}", self.url, "License: " + ", ".join(self.licenses)]
        for note in self.notes:
            out += ["", note]
        for title, text in self.sections:
            out += ["", f"--- {title} ---", "", text]
        block = "\n".join(out)
        # The line that separates the libraries of a file must not be in a text.
        if RULE in block.split("\n"):
            raise Failure(f"{self.name} {self.version}: a text has a line of 80 '='")
        return block


@dataclass
class Listed:
    """A library as it already is in a file."""

    name: str
    version: str
    text: str

    def block(self):
        return self.text


# Go.


def run(command, cwd, env=None, hint=""):
    try:
        done = subprocess.run(command, cwd=cwd, env=env, capture_output=True, encoding="utf-8")
    except OSError as error:
        raise Failure(f"cannot run {command[0]}: {error}") from error
    if done.returncode != 0:
        raise Failure(f"{' '.join(command[:3])} failed in {cwd}:\n{done.stderr.strip()}{hint}")
    return done.stdout


def go_env(**values):
    return {
        **os.environ,
        "CGO_ENABLED": "0",
        "GOFLAGS": "-mod=readonly",
        "GOPROXY": "off",
        "GOTOOLCHAIN": "local",
        "GOWORK": "off",
        **values,
    }


def json_stream(text):
    decoder, at = json.JSONDecoder(), 0
    while at < len(text):
        value, at = decoder.raw_decode(text, at)
        yield value
        at = len(text) - len(text[at:].lstrip())


def build_tags():
    """The build tags of polynet, which decide what is compiled into it."""
    script = read(ROOT / "scripts" / "build.sh")
    tags = re.findall(r"^tags=([\w.,]+)$", script, re.M)
    if len(tags) != 1 or not re.search(r'go build\b.* -tags="\$tags" ', script):
        raise Failure('scripts/build.sh has to set tags=... and build with -tags="$tags"')
    return tags[0]


def go_packages(directory, package, system, processor, tags=""):
    command = ["go", "list", "-deps", "-tags", tags]
    command.append("-json=Dir,ImportPath,Standard,Module,GoFiles,CgoFiles,SFiles,CFiles,HFiles,EmbedFiles,Error")
    command.append(package)
    hint = "\nIf modules are missing, run 'go mod download' there."
    out = run(command, directory, go_env(GOOS=system, GOARCH=processor), hint)
    return list(json_stream(out))


def own_module():
    return re.search(r"^module (\S+)$", read(ROOT / "go.mod"), re.M).group(1)


def module_identity(module):
    """The name, version and directory of a module, after replacements."""
    name, version = module["Path"], module.get("Version", "")
    replaced = module.get("Replace")
    if replaced:
        if replaced["Path"] != name:
            version = replaced.get("Version", "(local copy)")
            if replaced.get("Version"):
                name = f"{name} => {replaced['Path']}"
        else:
            version = replaced.get("Version", version)
    return name, version, Path((replaced or module)["Dir"])


@dataclass
class Module:
    path: str
    directory: Path
    packages: set = field(default_factory=set)  # import paths
    directories: set = field(default_factory=set)
    sources: set = field(default_factory=set)


def go_components(builds):
    """The components of the Go programs of builds: (directory, package,
    system, processor, tags) each."""
    own = own_module()
    modules, wintun = {}, False
    for build in builds:
        for package in go_packages(*build):
            path = package["ImportPath"]
            if package.get("Error"):
                raise Failure(f"{path}: {package['Error']['Err']}")
            if package.get("Standard"):
                continue
            module = package["Module"]
            directory = Path(package["Dir"])
            embedded = package.get("EmbedFiles", [])
            if module["Path"] == own or module["Path"].startswith(own + "/"):
                wintun = wintun or any(re.fullmatch(r"wintun\w*\.dll", file) for file in embedded)
                continue
            unknown = sorted(set(embedded) - EMBEDDED.get(path, set()))
            if unknown:
                raise Failure(
                    f"{path} embeds files that scripts/licenses.py does not know: {', '.join(unknown)}\n"
                    "Find out under which license they are and add them there, or leave them out\n"
                    "with a build tag in scripts/build.sh."
                )
            name, version, root = module_identity(module)
            entry = modules.setdefault((name, version), Module(module["Path"], root))
            entry.packages.add(path)
            entry.directories.add(directory)
            entry.directories.update((directory / file).parent for file in embedded)
            for kind in ("GoFiles", "CgoFiles", "SFiles", "CFiles", "HFiles"):
                entry.sources.update(directory / file for file in package.get(kind, []))

    components = [go_library(build[0]) for build in builds[:1]]
    suffix_lists = {}
    for (name, version), module in modules.items():
        component = Component(name, version, f"https://pkg.go.dev/{module.path}@{version}")
        files = set()
        for directory in module.directories:
            covered = False
            while True:
                here = license_files(directory)
                files.update(here)
                covered = covered or any(not is_notice(path) for path in here)
                if directory == module.directory:
                    break
                directory = directory.parent
            if not covered:
                raise Failure(f"{name} {version}: no license file")
        component.add_files(sorted(files), module.directory)
        component.add_notices(module.sources, module.directory)
        if module.path in NOTES:
            component.notes.append(NOTES[module.path])
        if module.path == EASYTIER:
            commit = easytier_commit(module.directory)
            component.notes.append(easytier_note(commit))
            components += easytier_core(commit)
        component.add_gpl()
        components.append(component)
        for package in sorted(module.packages & SUFFIX_LISTS):
            table = read(module.directory / package.removeprefix(module.path + "/") / "table.go")
            revision = re.search(r"public_suffix_list\.dat, git revision ([0-9a-f]{40})", table)
            if not revision:
                raise Failure(f"{package}: table.go does not say which Public Suffix List it has")
            suffix_lists[revision.group(1)] = package
    components += [suffix_list(revision, package) for revision, package in suffix_lists.items()]
    if wintun:
        components.append(wintun_driver())
    return components


def go_library(directory):
    out = run(["go", "env", "GOROOT", "GOVERSION"], directory, go_env())
    root, version = out.split("\n")[:2]
    component = Component("Go standard library and runtime", version, "https://go.dev/")
    path = Path(root) / "LICENSE"
    if not path.is_file():
        raise Failure(f"Go has no license file at {path}")
    component.add_files([path], Path(root))
    return component


def easytier_commit(directory):
    """The commit that the EasyTier core of an easytier-go is built from."""
    provenance = read(directory / "internal" / "artifact" / "provenance.go")
    commit = re.search(r'Commit\s*=\s*"([0-9a-f]{40})"', provenance)
    if not commit:
        raise Failure("easytier-go does not say from which commit its EasyTier core is")
    return commit.group(1)


def easytier_core(commit, path=EASYTIER_CORE):
    """The libraries in the EasyTier core, which have to be those of the commit."""
    head, *blocks = read(path).split(f"\n\n{RULE}\n") if path.is_file() else [""]
    listed = re.search(r"^EasyTier commit ([0-9a-f]{40})$", head, re.M)
    if not listed or listed.group(1) != commit:
        raise Failure(
            f"licenses/easytier-core.txt is not of the EasyTier core in easytier-go, from commit {commit}.\n"
            "Run 'python3 scripts/easytier_licenses.py' and then 'python3 scripts/licenses.py' at the\n"
            "top of the repository, and commit the result."
        )
    return [Listed(*block.split("\n", 1)[0].rsplit(" ", 1), block) for block in blocks]


def easytier_note(commit):
    source = f"https://github.com/EasyTier/EasyTier/tree/{commit}"
    return (
        "This includes the EasyTier core, compiled to WebAssembly from commit\n"
        f"{commit}. Its source is at\n{source}\n"
        "and easytier-go is in the same repository. Both are under the LGPL, version 3,\n"
        "and used unchanged. Polynet's source is public at\n"
        f"https://{own_module()}, so you can build it with another\n"
        "version of EasyTier: point go.mod at your copy of easytier-go with a replace\n"
        "directive, and run scripts/build.sh. The libraries in the core are listed here\n"
        "too, marked easytier_core.wasm."
    )


def suffix_list(revision, package):
    component = Component("Public Suffix List", revision, f"https://github.com/publicsuffix/list/tree/{revision}")
    component.notes.append(
        f"Compiled in by the package {package},\n"
        "in a compact form. The list itself is at the address above."
    )
    component.add("Mozilla Public License, version 2.0", read(TEXTS / "mpl-2.0.txt"), "the Public Suffix List")
    return component


def wintun_driver():
    directory = ROOT / "internal" / "osnet" / "wintun"
    version = re.search(r"wintun-([\d.]+)\.zip", read(directory / "wintun.go"))
    text = read(directory / "LICENSE.txt")
    if not version or not text.startswith("Prebuilt Binaries License"):
        raise Failure("internal/osnet/wintun: cannot tell the version or license of wintun.dll")
    # Not open source, and allowed for this one file only, so it is not in ALLOWED.
    component = Component("Wintun (wintun.dll)", version.group(1), "https://www.wintun.net/")
    component.licenses.append("Wintun prebuilt binaries license")
    component.notes.append("Distributed unchanged.")
    component.sections.append(("LICENSE.txt", text))
    return component


# Swift.

MAC = ROOT / "apps" / "macos"


def identity(url):
    return url.rstrip("/").rsplit("/", 1)[-1].removesuffix(".git").lower()


def swift_pins():
    pins = {}
    for path in (
        MAC / "Package.resolved",
        MAC / "Polynet.xcodeproj" / "project.xcworkspace" / "xcshareddata" / "swiftpm" / "Package.resolved",
    ):
        for pin in json.loads(read(path))["pins"]:
            other = pins.setdefault(pin["identity"], pin)
            if other["state"]["revision"] != pin["state"]["revision"]:
                raise Failure(f"the two Package.resolved files of apps/macos differ about {pin['identity']}")
    return pins


def checkout(pin):
    """Where Xcode has the source of a package, checked to be the pinned one."""
    name = pin["location"].rstrip("/").rsplit("/", 1)[-1].removesuffix(".git")
    directory = MAC / ".build" / "xcode" / "SourcePackages" / "checkouts" / name
    hint = "\nRun 'mise run licenses' in apps/macos, which fetches the packages."
    if not directory.is_dir():
        raise Failure(f"the source of {name} is not there: {directory}{hint}")
    revision = run(["git", "rev-parse", "HEAD"], directory, hint=hint).strip()
    if revision != pin["state"]["revision"]:
        raise Failure(f"{directory} is at {revision}, not at {pin['state']['revision']}{hint}")
    return directory


def dump_package(directory):
    return json.loads(run(["swift", "package", "dump-package", "--package-path", str(directory)], directory))


def app_products():
    """The products that the app links: (package, product), "." for our own."""
    project = read(MAC / "Polynet.xcodeproj" / "project.pbxproj")
    urls = dict(
        re.findall(r'(\w+) /\* XCRemoteSwiftPackageReference[^\n]*\*/ = \{[^}]*?repositoryURL = "([^"]+)"', project)
    )
    products = []
    for body in re.findall(r"isa = XCSwiftPackageProductDependency;([^}]*)\}", project):
        package = re.search(r"package = (\w+)", body)
        name = re.search(r'productName = "?([\w-]+)', body).group(1)
        products.append((identity(urls[package.group(1)]) if package else ".", name))
    return products


def linked_targets(manifest, products, system="macos"):
    """The targets that are compiled into the products: a set of (package,
    target). manifest returns what dump-package says about a package."""
    linked = set()

    def target(package, name):
        if (package, name) in linked:
            return
        found = [t for t in manifest(package)["targets"] if t["name"] == name]
        if not found:
            raise Failure(f"swift package {package} has no target {name}")
        # Macros and plugins only run while the app is built.
        if found[0]["type"] in ("macro", "plugin"):
            return
        linked.add((package, name))
        for dependency in found[0]["dependencies"]:
            (kind, values), = dependency.items()
            condition = values[-1]
            if condition and condition.get("platformNames") and system not in condition["platformNames"]:
                continue
            if kind == "product":
                product(values[1].lower(), values[0])
            elif kind == "target" or any(t["name"] == values[0] for t in manifest(package)["targets"]):
                target(package, values[0])
            else:
                for other in dependencies(package):
                    if any(p["name"] == values[0] for p in manifest(other)["products"]):
                        product(other, values[0])
                        break
                else:
                    raise Failure(f"swift package {package}: nothing provides {values[0]}")

    def dependencies(package):
        return [d["identity"] for each in manifest(package)["dependencies"] for d in each.get("sourceControl", [])]

    def product(package, name):
        found = [p for p in manifest(package)["products"] if p["name"] == name]
        if not found:
            raise Failure(f"swift package {package} has no product {name}")
        for each in found[0]["targets"]:
            target(package, each)

    for package, name in products:
        product(package, name)
    return linked


def swift_components():
    pins = swift_pins()
    manifests = {}

    def directory(package):
        if package == ".":
            return MAC
        if package not in pins:
            raise Failure(f"swift package {package} is in neither Package.resolved")
        return checkout(pins[package])

    def manifest(package):
        if package not in manifests:
            manifests[package] = dump_package(directory(package))
        return manifests[package]

    packages = {}
    for package, name in sorted(linked_targets(manifest, app_products())):
        if package != ".":
            target = next(t for t in manifest(package)["targets"] if t["name"] == name)
            packages.setdefault(package, []).append(target)

    components = []
    for package, targets in packages.items():
        base = directory(package)
        pin = pins[package]
        url = pin["location"].removesuffix(".git")
        name = url.rsplit("/", 1)[-1]
        component = Component(name, pin["state"].get("version") or pin["state"]["revision"], url)
        files = set(license_files(base))
        if not any(not is_notice(path) for path in files):
            raise Failure(f"{name} {component.version}: no license file")
        sources = set()
        for target in targets:
            if target["type"] == "binary":
                continue
            top = base / (target.get("path") or f"Sources/{target['name']}")
            if not top.is_dir():
                raise Failure(f"{name}: there is no source of the target {target['name']} at {top}")
            for parent in top.parents:
                if parent == base:
                    break
                files.update(license_files(parent))
            for folder, _, names in os.walk(top):
                files.update(license_files(Path(folder)))
                sources.update(
                    Path(folder) / file
                    for file in names
                    if file.endswith((".S", ".c", ".cc", ".cpp", ".h", ".inc", ".m", ".s", ".swift"))
                )
        component.add_files(sorted(files), base)
        component.add_notices(sources, base)
        components.append(component)
    return components


# The three files.


def components(output):
    desktop = ROOT / "apps" / "desktop"
    program = "./cmd/polynet"
    if output == "polynet":
        return go_components([(ROOT, program, "darwin", "arm64", build_tags())])
    if output == "mac":
        return go_components([(ROOT, program, "darwin", "arm64", build_tags())]) + swift_components()
    builds = []
    for processor in ("amd64", "arm64"):
        builds.append((ROOT, program, "windows", processor, build_tags()))
        builds.append((desktop, ".", "windows", processor, ""))
    return go_components(builds)


def document(header, listed):
    blocks = [c.block() for c in sorted(listed, key=lambda c: (c.name.casefold(), c.version))]
    return f"\n\n{RULE}\n".join(["\n".join(header), *blocks]) + "\n"


def render(output, listed):
    header = [
        f"Third-party software in {OUTPUTS[output]}.",
        "Polynet itself is under the MIT license.",
        "Generated by scripts/licenses.py; do not edit.",
    ]
    return document(header, listed)


def entries(text):
    return set(re.findall(r"^={80}\n(.+)$", text, re.M))


def outdated(output, path, text):
    have = path.read_text(encoding="utf-8") if path.is_file() else ""
    if have == text:
        return None
    lines = [f"{path.relative_to(ROOT).as_posix()} is out of date."]
    lines += [f"  new: {name}" for name in sorted(entries(text) - entries(have))]
    lines += [f"  gone: {name}" for name in sorted(entries(have) - entries(text))]
    lines.append(f"Run 'python3 scripts/licenses.py {output}' at the top of the repository and commit the result.")
    return "\n".join(lines)


def main(arguments):
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--check", action="store_true", help="compare with the files, and write nothing")
    parser.add_argument("outputs", nargs="*", metavar="polynet|windows|mac")
    options = parser.parse_args(arguments)
    unknown = [name for name in options.outputs if name not in OUTPUTS]
    if unknown:
        parser.error(f"unknown name: {unknown[0]}")
    failed = False
    for output in options.outputs or list(OUTPUTS):
        try:
            text = render(output, components(output))
        except Failure as error:
            print(f"licenses/{output}.txt: {error}", file=sys.stderr)
            return 1
        path = ROOT / "licenses" / f"{output}.txt"
        if options.check:
            problem = outdated(output, path, text)
            if problem:
                print(problem, file=sys.stderr)
                failed = True
        else:
            path.parent.mkdir(exist_ok=True)
            path.write_text(text, encoding="utf-8", newline="\n")
            print(f"wrote {path.relative_to(ROOT).as_posix()}")
    return 1 if failed else 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
