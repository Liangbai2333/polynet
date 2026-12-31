#!/usr/bin/env python3
"""Writes licenses/easytier-core.txt: the libraries that are linked into
easytier_core.wasm, which easytier-go embeds, with their licenses.

    python3 scripts/easytier_licenses.py

Run it after updating easytier-go, and then scripts/licenses.py. It needs git,
the Rust toolchain that EasyTier names, installed with rustup, and the network.
It puts what it downloads into a temporary directory, some 400 MB of it, and
deletes that. It runs no code of what it downloads, and does not compile it.

What is built: script/build-wasi-core.sh of EasyTier, which easytier-go's
cmd/update-wasm runs, builds the package easytier-core for wasm32-wasip1 without
default features and with those in core_features. That is read from the source
of the commit. The Rust standard library of the compiler that the program names
is linked in too, and wasi-libc of the wasi-sdk that Rust builds it with.
"""

import json
import os
import re
import sys
import tempfile
from pathlib import Path, PurePosixPath

sys.dont_write_bytecode = True
import licenses
from licenses import Component, Failure, clean, read, run

EASYTIER_SOURCE = "https://github.com/EasyTier/EasyTier"
RUST_SOURCE = "https://github.com/rust-lang/rust"
SDK_SOURCE = "https://github.com/WebAssembly/wasi-sdk"
LIBC_SOURCE = "https://github.com/WebAssembly/wasi-libc"
TARGET = "wasm32-wasip1"
NOTE = "In the EasyTier core (easytier_core.wasm)."
# A line that says who holds a copyright, and not the blank of a template.
COPYRIGHT = re.compile(r"^\W*(?:portions )?copyright\s*(?:\(c\)|©|\d{4}).*", re.I | re.M)
# A crate that is built with one of these has code that is not in Rust, and maybe
# not under the license of the crate.
C_BUILDERS = {"bindgen", "cc", "cmake", "nasm-rs"}


def wasm_sources(program):
    """The Rust compiler and the crates that the panic messages of a program name."""
    if b"git/checkouts/" in program:
        raise Failure("easytier_core.wasm has code of a git dependency, which this script cannot list")
    compilers = set(re.findall(rb"/rustc/([0-9a-f]{40})/", program))
    if len(compilers) != 1:
        raise Failure("cannot tell which Rust compiler built easytier_core.wasm")
    crates = re.findall(rb"(?:/registry/src/[^/]+|/rust/deps)/([\w-]+)-(\d+\.\d+\.\d+[\w.+-]*)/", program)
    return compilers.pop().decode(), {(name.decode(), version.decode()) for name, version in crates}


def check_program(named, listed):
    """Every crate that the program names has to be in the list."""
    missing = sorted(named - listed)
    if missing:
        names = ", ".join(f"{name} {version}" for name, version in missing)
        raise Failure(f"easytier_core.wasm has crates that are not in the list: {names}")


# Which license of a crate, and which of its files.


def alternatives(expression):
    """A license expression of a Cargo.toml as the sets of licenses of which one
    has to be followed."""
    tokens = re.findall(r"\(|\)|/|[^\s()/]+", expression)

    def either():
        found = both()
        while tokens and tokens[0] in ("OR", "/"):
            tokens.pop(0)
            found += both()
        return found

    def both():
        found = one()
        while tokens and tokens[0] == "AND":
            tokens.pop(0)
            right = one()
            found = [a | b for a in found for b in right]
        return found

    def one():
        token = tokens.pop(0)
        if token == "(":
            found = either()
            tokens.pop(0)
            return found
        if tokens and tokens[0] == "WITH":
            tokens.pop(0)
            token += " WITH " + tokens.pop(0)
        return [frozenset([token])]

    return either()


def choose(expression, have, where):
    """The licenses to follow: rather those whose text is there, then MIT."""
    usable = [each for each in alternatives(expression) if each <= licenses.ALLOWED]
    if not usable:
        raise Failure(f"{where}: {expression!r} is not allowed")
    return min(usable, key=lambda each: (not each <= have, "MIT" not in each, len(each)))


def classify(files, where):
    """(folder, title, text, licenses) of the (folder, title, text) that say
    something. A notice has None for the licenses."""
    classified = []
    for folder, title, text in files:
        if PurePosixPath(title).name.lower().startswith("notice"):
            classified.append((folder, title, text, None))
            continue
        found = set(licenses.licenses_in(text))
        if found:
            classified.append((folder, title, text, found))
        # Such as "MIT OR Apache-2.0", or the path of a file that is elsewhere.
        elif len(text) > 300 or "copyright" in text.lower():
            raise Failure(f"{where}, {title}: unknown license")
    return classified


def add_crate(component, expression, files, repository_files):
    """Adds to the component the license texts of a crate. files are (folder,
    title, text) of its license files and notices, and repository_files returns
    those of its repository. Returns the licenses that no file has."""
    where = f"{component.name} {component.version}"
    files = classify(files, where)

    def texts():
        return set().union(*(found for *_, found in files if found))

    chosen = choose(expression, texts(), where)
    if not chosen <= texts():
        files += classify(repository_files(), where)
        chosen = choose(expression, texts(), where)
    offered = set().union(*alternatives(expression))
    component.licenses = sorted(chosen, key=lambda name: (name != "MIT", name))
    with_chosen = {folder for folder, _, _, found in files if found and found & chosen}
    left = []
    for folder, title, text, found in files:
        if found is not None:
            # An alternative that was not taken.
            if folder in with_chosen and found <= offered - chosen:
                left.append(text)
                continue
            licenses.allowed_licenses(text, f"{where}, {title}")
            # Licenses of code that the crate has copied from others, such as that
            # of a folder that offers none of the chosen ones.
            own = chosen if folder and folder not in with_chosen else offered
            component.licenses += sorted(found - own - set(component.licenses))
        component.sections.append((title, text))
    # No copyright line is lost with the file that had it.
    kept = " ".join(" ".join(text.split()) for _, text in component.sections)
    lines = [line.strip() for text in left for line in COPYRIGHT.findall(text)]
    lines = [line for line in dict.fromkeys(lines) if " ".join(line.split()) not in kept]
    if lines:
        component.sections.append(("Copyright lines of the license files not taken", "\n".join(lines)))
    return chosen - texts()


def state_missing(component, missing, about):
    """Says in the component which of the missing licenses have no text in it,
    and returns them."""
    missing = missing - {name for _, text in component.sections for name in licenses.licenses_in(text)}
    if missing:
        component.sections.append(
            (
                "No license file",
                f"Neither the crate nor its repository has the text of {', '.join(sorted(missing))}.\n{about}",
            )
        )
    return missing


# Sources.


def git(directory, *arguments):
    # No hooks, and never a password from the user or the keychain.
    command = ["git", "-c", "core.hooksPath=/dev/null", "-c", "credential.helper=", *arguments]
    return run(command, directory, {**os.environ, "GIT_TERMINAL_PROMPT": "0"})


def fetch(directory, url, revision, *options):
    """Fetches one commit, which FETCH_HEAD in directory then is."""
    directory.mkdir(parents=True)
    git(directory, "init", "--quiet")
    git(directory, "remote", "add", "origin", url)
    git(directory, "fetch", "--quiet", "--depth=1", *options, "origin", revision)
    return directory


def show(directory, path):
    return clean(git(directory, "show", f"FETCH_HEAD:{path}"))


def is_license_path(path, above):
    """Whether a repository has license text at path, for code in one of above."""
    # REUSE has a folder of texts, named after the licenses.
    if path.parent.name == "LICENSES":
        return path.parent.parent in above
    return (
        path.parent in above
        and licenses.LICENSE_FILE.fullmatch(path.name) is not None
        and path.suffix.lower() not in licenses.CODE
    )


def files_of_repository(work, url, revisions, path):
    """The license files at and above path, in the repository of a crate, at the
    first of revisions that it has."""
    url = url.split("/tree/")[0].rstrip("/")
    # Both are what a crate says about itself, and go on the command line of git.
    if not url.startswith("https://"):
        print(f"not a repository that this script fetches: {url}", file=sys.stderr)
        return []
    errors = []
    for revision in revisions:
        if not re.fullmatch(r"[0-9a-f]{40}|refs/tags/[\w.+-]+", revision):
            continue
        directory = work / "repositories" / re.sub(r"\W+", "-", f"{url}-{revision}")
        try:
            if not directory.is_dir():
                fetch(directory, url, revision, "--filter=blob:none")
            names = git(directory, "ls-tree", "-r", "--name-only", "FETCH_HEAD").splitlines()
        except Failure as error:
            errors.append(f"cannot fetch {url} at {revision}:\n{error}")
            continue
        above = {PurePosixPath(path), *PurePosixPath(path).parents}
        return [
            ("", f"{name} of {url} at {revision.removeprefix('refs/tags/')[:40]}", show(directory, name))
            for name in map(PurePosixPath, names)
            if is_license_path(name, above)
        ]
    print(*errors, sep="\n", file=sys.stderr)
    return []


def crate_files(directory, manifest):
    """The license files and notices of a crate, and the files that can have a
    notice of their own: the source, and the protobuf definitions that code is
    generated from."""
    files = set(licenses.license_files(directory))
    named = manifest["package"].get("license-file")
    if named:
        if not (directory / named).resolve().is_relative_to(directory.resolve()):
            raise Failure(f"{directory.name}: license-file {named!r} is outside the crate")
        files.add(directory / named)
    for folder, _, _ in os.walk(directory / "src"):
        files.update(licenses.license_files(Path(folder)))
    files.update((directory / "LICENSES").glob("*.txt"))
    sources = [*directory.glob("src/**/*.rs"), *directory.glob("**/*.proto")]
    listed = []
    for path in sorted(files):
        title = path.relative_to(directory).as_posix()
        folder = PurePosixPath(title).parent.as_posix()
        listed.append(("" if folder == "." else folder, title, read(path)))
    return listed, sources


def crate(work, directory, name, version):
    """The component of a crate from crates.io, and the licenses without a text."""
    import tomllib  # Python 3.11; the rest of this module does without.

    manifest = tomllib.loads(read(directory / "Cargo.toml"))
    package = manifest["package"]
    expression = package.get("license")
    if not expression:
        raise Failure(f"{name} {version}: Cargo.toml names no license")
    repository = package.get("repository", "")
    authors = ", ".join(package.get("authors", [])) or "not named"
    about = f'Cargo.toml: license = "{expression}"\nAuthors: {authors}\nRepository: {repository or "not named"}'

    def repository_files():
        info = directory / ".cargo_vcs_info.json"
        if not repository or not info.is_file():
            return []
        info = json.loads(read(info))
        # A repository can have rewritten its history since the release.
        tags = [f"refs/tags/{prefix}{version}" for prefix in ("v", "", f"{name}-v", f"{name}-")]
        revisions = [info["git"]["sha1"], *tags]
        return files_of_repository(work, repository, revisions, info.get("path_in_vcs") or ".")

    component = Component(name, version, f"https://crates.io/crates/{name}/{version}")
    component.notes.append(NOTE)
    files, sources = crate_files(directory, manifest)
    missing = add_crate(component, expression, files, repository_files)
    component.add_notices(sources, directory)
    return component, state_missing(component, missing, about)


# Cargo.


def toolchain(source):
    """The installed toolchain that EasyTier is built with."""
    if os.environ.get("RUSTUP_TOOLCHAIN"):
        return os.environ["RUSTUP_TOOLCHAIN"]
    channel = re.search(r'^channel = "([\d.]+)"$', read(source / "rust-toolchain.toml"), re.M)
    if not channel:
        raise Failure("rust-toolchain.toml of EasyTier names no version")
    for line in run(["rustup", "toolchain", "list"], source.parent).splitlines():
        name = line.split()[0]
        if re.match(re.escape(channel.group(1)) + r"[.-]", name):
            return name
    raise Failure(f"Rust {channel.group(1)} is not installed: rustup toolchain install {channel.group(1)}")


def cargo_tree(work, env, manifest, arguments, edges="normal,no-proc-macro"):
    """The packages that are compiled for the target: (name, version) to (source,
    license expression), with no source for one of crates.io."""
    command = ["cargo", "tree", "--manifest-path", str(manifest), "--locked", "--target", TARGET]
    command += ["--edges", edges, "--prefix", "none", "--format", "{p}|{l}", *arguments]
    packages = {}
    # Not run in the source, so that nothing there configures cargo.
    for line in run(command, work, env).splitlines():
        found = re.fullmatch(r"(\S+) v(\S+)(?: \((.+)\))?\|(.*)", line.removesuffix(" (*)"))
        if not found:
            raise Failure(f"cargo tree printed an unexpected line: {line!r}")
        name, version, source, expression = found.groups()
        packages[name, version] = (source, expression)
    return packages


def build_of_core(source):
    """The arguments of cargo that choose what EasyTier's build compiles."""
    script = read(source / "script" / "build-wasi-core.sh")
    features = re.search(r'^readonly core_features="([\w,-]+)"$', script, re.M)
    command = (
        r"cargo build --release --target wasm32-wasip1 -p easytier-core \\\n"
        r' +--no-default-features \\\n +--features "\$core_features"$'
    )
    if not features or not re.search(command, script, re.M):
        raise Failure("script/build-wasi-core.sh of EasyTier builds in another way than this script knows")
    return ["-p", "easytier-core", "--no-default-features", "--features", features.group(1)]


# The components.


def registry_crate(cargo_home, name, version):
    found = list(cargo_home.glob(f"registry/src/*/{name}-{version}"))
    if len(found) != 1:
        raise Failure(f"cargo has not downloaded {name} {version}")
    return found[0]


def easytier_crates(work, env, source):
    build = build_of_core(source)
    manifest = source / "Cargo.toml"
    compiled = sorted(
        {name for name, _ in cargo_tree(work, env, manifest, build, "normal,build,no-proc-macro")} & C_BUILDERS
    )
    if compiled:
        raise Failure(f"the build of EasyTier now compiles code that is not Rust, with {', '.join(compiled)}")
    crates = []
    for (name, version), (origin, _) in cargo_tree(work, env, manifest, build).items():
        if origin is None:
            crates.append((name, version))
        # EasyTier's own, which easytier-go's entry covers.
        elif not (name.startswith("easytier-") and Path(origin).resolve().is_relative_to(source.resolve())):
            raise Failure(f"{name} {version} is not from crates.io but from {origin}")
    return crates


def rust_library(work, env, compiler):
    """The components of the standard library of the compiler, and its crates."""
    source = fetch(work / "rust", RUST_SOURCE, compiler, "--filter=blob:none")
    git(source, "sparse-checkout", "set", "--cone", "library")
    git(source, "checkout", "--quiet", "FETCH_HEAD")
    library = source.resolve() / "library"
    version = show(source, "src/version")

    standard = Component("Rust standard library", version, f"{RUST_SOURCE}/tree/{compiler}")
    standard.notes.append(NOTE)
    standard.add("LICENSE-MIT", show(source, "LICENSE-MIT"), "Rust")
    standard.sections.append(("COPYRIGHT", show(source, "COPYRIGHT")))
    unicode = show(source, "LICENSES/Unicode-3.0.txt")
    standard.add("LICENSES/Unicode-3.0.txt, for the tables in core::unicode", unicode, "Rust")
    components, crates, sources = [standard], [], []

    # The library uses unstable features of cargo.
    env = {**env, "RUSTC_BOOTSTRAP": "1"}
    packages = cargo_tree(work, env, library / "Cargo.toml", ["-p", "std"])
    for (name, crate_version), (origin, expression) in packages.items():
        if origin is None:
            crates.append((name, crate_version))
        elif name == "compiler_builtins":
            builtins = Component(name, crate_version, f"{RUST_SOURCE}/tree/{compiler}/library/compiler-builtins")
            builtins.notes.append(NOTE)
            text = show(source, "library/compiler-builtins/LICENSE.txt")
            add_crate(builtins, expression, [("", "LICENSE.txt", text)], lambda: [])
            builtins.add_notices(
                [*library.glob("compiler-builtins/compiler-builtins/src/**/*.rs"),
                 *library.glob("compiler-builtins/libm/src/**/*.rs")],
                library,
            )
            components.append(builtins)
        else:
            sources += Path(origin).glob("src/**/*.rs")
    standard.add_notices(sources, library)
    return components, crates


def wasi_libc(work, source):
    """The C library that Rust links into programs for WASI, of the wasi-sdk that
    Rust is built with."""
    dockerfile = show(source, "src/ci/docker/host-x86_64/dist-various-2/Dockerfile")
    sdk = re.search(r"wasi-sdk/releases/download/(wasi-sdk-\d+)/", dockerfile)
    if not sdk:
        raise Failure("cannot tell with which wasi-sdk Rust is built")
    tag = fetch(work / "sdk", SDK_SOURCE, f"refs/tags/{sdk.group(1)}", "--filter=tree:0")
    entry = re.match(r"160000 commit ([0-9a-f]{40})", git(tag, "ls-tree", "FETCH_HEAD", "src/wasi-libc"))
    if not entry:
        raise Failure(f"{sdk.group(1)} does not say which wasi-libc it has")
    revision = entry.group(1)
    libc = fetch(work / "libc", LIBC_SOURCE, revision, "--filter=blob:none")

    component = Component("wasi-libc", sdk.group(1), f"{LIBC_SOURCE}/tree/{revision}")
    component.notes.append(NOTE)
    component.notes.append("The C library under the Rust standard library. It does not use emmalloc or fts.")
    component.sections.append(("LICENSE", show(libc, "LICENSE")))
    for path in ("LICENSE-MIT", "libc-top-half/musl/COPYRIGHT", "libc-bottom-half/cloudlibc/LICENSE"):
        component.add(path, show(libc, path), "wasi-libc")
    notice = re.match(r"/\*\n(.*?)\n\n", show(libc, "dlmalloc/src/malloc.c"), re.S)
    if not notice:
        raise Failure("wasi-libc: dlmalloc does not start with its notice")
    component.add("From dlmalloc/src/malloc.c", notice.group(1), "wasi-libc")
    return component


def collect(work, commit, compiler):
    """The components, the crates among them, and the crates that lack a text."""
    source = fetch(work / "easytier", EASYTIER_SOURCE, commit)
    git(source, "checkout", "--quiet", "FETCH_HEAD")
    env = {
        **os.environ,
        "CARGO_HOME": str(work / "cargo"),
        "RUSTUP_AUTO_INSTALL": "0",
        "RUSTUP_TOOLCHAIN": toolchain(source),
    }
    crates = set(easytier_crates(work, env, source))
    components, library_crates = rust_library(work, env, compiler)
    components.append(wasi_libc(work, work / "rust"))
    crates.update(library_crates)
    lacking = []
    for name, version in sorted(crates):
        component, missing = crate(work, registry_crate(work / "cargo", name, version), name, version)
        components.append(component)
        if any(title == "No license file" or " of https://" in title for title, _ in component.sections):
            lacking.append((name, version, sorted(missing)))
    return components, crates, lacking


def main():
    module = run(["go", "list", "-m", "-f", "{{.Dir}}", licenses.EASYTIER], licenses.ROOT, licenses.go_env())
    module = Path(module.strip())
    commit = licenses.easytier_commit(module)
    compiler, named = wasm_sources((module / "internal" / "artifact" / "easytier_core.wasm").read_bytes())
    with tempfile.TemporaryDirectory(prefix="easytier-licenses-") as work:
        components, crates, lacking = collect(Path(work).resolve(), commit, compiler)
    check_program(named, crates)
    header = [
        "Libraries in the EasyTier core, easytier_core.wasm.",
        f"EasyTier commit {commit}",
        "Generated by scripts/easytier_licenses.py; do not edit.",
    ]
    licenses.EASYTIER_CORE.write_text(licenses.document(header, components), encoding="utf-8", newline="\n")
    print(f"wrote licenses/easytier-core.txt: {len(components)} libraries, {len(crates)} of them crates;")
    print(f"the program names {len(named)} of the crates, all of them in the list.")
    for name, version, missing in lacking:
        where = f"no text of {', '.join(missing)} anywhere" if missing else "text from its repository"
        print(f"no license file in {name} {version}: {where}")


if __name__ == "__main__":
    try:
        main()
    except Failure as error:
        print(f"licenses/easytier-core.txt: {error}", file=sys.stderr)
        sys.exit(1)
