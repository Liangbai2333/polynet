#!/usr/bin/env python3
"""Generate each platform's localized strings from the tables in this directory.

    python3 apps/locales/generate.py [--check]

en.json and zh-Hans.json are ARB files: messages in ICU MessageFormat, and
"@key" entries in en.json that explain a message to translators. Only these are
edited by hand. With --check nothing is written, and the exit code says whether
the generated files are up to date.

Of ICU MessageFormat, {name}, {count, plural, one {...} other {...}} and # are
supported. A placeholder may not be inside a plural: Apple's catalogs cannot
express that reliably.

The table is written for the Mac. On Windows a message says what "<key>Windows"
says, if there is such a key, and otherwise the same with the words in PC instead
of the Mac's.
"""

import json
import re
import subprocess
import sys
from pathlib import Path

HERE = Path(__file__).resolve().parent
MACOS = HERE.parent / "macos" / "Sources" / "PolynetUI"
ADMINISTRATOR = HERE.parent / "macos" / "Sources" / "PolynetAdministrator"
DESKTOP = HERE.parent / "desktop" / "internal" / "text"

SOURCE = "en"
# The plural categories that each language needs (CLDR, whole numbers).
LANGUAGES = {"en": {"one", "other"}, "zh-Hans": {"other"}}

# What the system's dialog for an administrator's password says on the Mac. These
# are a part of the program that shows it, which has no files of its own.
ASK = re.compile(r"ask[A-Z]")

# What is only for Windows, and what the Mac is called there, the longest first.
WINDOWS = "Windows"
PC = {"en": [("Mac", "PC")], "zh-Hans": [("这台 Mac ", "这台电脑"), ("这台 Mac", "这台电脑"), (" Mac ", "电脑")]}
# Words that nobody knows on Windows.
FOREIGN = re.compile(r"\bMac\b|Finder|Terminal|Trash|menu bar|System Settings|访达|废纸篓|菜单栏|系统设置")


class Invalid(Exception):
    pass


def parse(text):
    """Return a list of str, ("arg", name) and ("plural", name, {category: str})."""
    parts, pos = message(text, 0, None)
    if pos != len(text):
        raise Invalid("unexpected }")
    return parts


def message(text, pos, plural):
    parts, literal = [], ""
    while pos < len(text) and text[pos] != "}":
        char = text[pos]
        if char == "'":
            if text[pos + 1 : pos + 2] == "'":
                literal, pos = literal + "'", pos + 2
            elif text[pos + 1 : pos + 2] in ("{", "}", "#"):
                end = text.find("'", pos + 1)
                if end < 0:
                    raise Invalid("a quote is not closed")
                literal, pos = literal + text[pos + 1 : end], end + 1
            else:
                literal, pos = literal + "'", pos + 1
        elif char == "#" and plural:
            parts += [literal, ("count",)]
            literal, pos = "", pos + 1
        elif char == "{":
            if plural:
                raise Invalid(f"a placeholder inside the plural of {plural}")
            part, pos = placeholder(text, pos)
            parts += [literal, part]
            literal = ""
        else:
            literal, pos = literal + char, pos + 1
    return [p for p in parts + [literal] if p], pos


def placeholder(text, pos):
    match = re.compile(r"\{\s*([a-z][A-Za-z0-9]*)\s*(\}|,\s*plural\s*,)").match(text, pos)
    if not match:
        raise Invalid(f"cannot read the placeholder at {text[pos:pos + 20]!r}")
    name, pos = match[1], match.end()
    if match[2] == "}":
        return ("arg", name), pos
    forms = {}
    while True:
        match = re.compile(r"\s*(?:(\})|(zero|one|two|few|many|other)\s*\{)").match(text, pos)
        if not match:
            raise Invalid(f"cannot read the plural of {name}")
        pos = match.end()
        if match[1]:
            break
        forms[match[2]], pos = message(text, pos, name)
        if text[pos : pos + 1] != "}":
            raise Invalid(f"the plural of {name} is not closed")
        pos += 1
    return ("plural", name, forms), pos


def arguments(parts):
    """Return {name: Swift type} in the order in which the names first appear."""
    found = {}
    for part in parts:
        if isinstance(part, tuple):
            kind = "Int" if part[0] == "plural" else "String"
            if found.setdefault(part[1], kind) != kind:
                raise Invalid(f"{part[1]} is used as a number and as text")
    return found


def load():
    tables = {}
    for language in LANGUAGES:
        path = HERE / f"{language}.json"
        table = json.loads(path.read_text(encoding="utf-8"), object_pairs_hook=unique)
        if table.get("@@locale") != language:
            raise Invalid(f"{path.name}: @@locale is not {language}")
        tables[language] = table
    return tables


def unique(pairs):
    seen = {}
    for key, value in pairs:
        if key in seen:
            raise Invalid(f"{key} is there twice")
        seen[key] = value
    return seen


def compile_tables(tables):
    """Check the tables and return {key: (arguments, {language: parts}, comment)}."""
    errors, messages = [], {}
    keys = {l: [k for k in t if not k.startswith("@")] for l, t in tables.items()}
    for language in LANGUAGES:
        for key in sorted(set(keys[SOURCE]) - set(keys[language])):
            errors.append(f"{language}: {key} is missing")
        for key in sorted(set(keys[language]) - set(keys[SOURCE])):
            errors.append(f"{language}: {key} is not in {SOURCE}")
        if keys[language] != sorted(keys[language], key=str.lower):
            errors.append(f"{language}: the keys are not sorted")
        for key in tables[language]:
            if key.startswith("@") and key != "@@locale" and (language != SOURCE or key[1:] not in tables[SOURCE]):
                errors.append(f"{language}: {key} does not belong to a message in {SOURCE}")
    for key in keys[SOURCE]:
        if not re.fullmatch(r"[a-z][A-Za-z0-9_]*", key):
            errors.append(f"{key}: a key has only letters, digits and _, and starts with a small letter")
        parts, args = {}, None
        for language, categories in LANGUAGES.items():
            if key not in tables[language]:
                continue
            try:
                parts[language] = parse(tables[language][key])
                found = arguments(parts[language])
            except Invalid as error:
                errors.append(f"{language}: {key}: {error}")
                continue
            for part in parts[language]:
                if part[0] == "plural" and isinstance(part, tuple) and set(part[2]) != categories:
                    errors.append(f"{language}: {key}: the plural needs exactly {', '.join(sorted(categories))}")
            if args is None:
                args = found
            elif args != found:
                errors.append(f"{language}: {key}: placeholders {found} instead of {args}")
        messages[key] = (args or {}, parts, tables[SOURCE].get("@" + key, {}).get("description", ""))
    if errors:
        raise Invalid("\n".join(errors))
    return messages


def catalog(messages):
    """Return an Xcode string catalog."""
    strings = {}
    for key, (args, languages, comment) in messages.items():
        numbers = {name: i + 1 for i, name in enumerate(args)}
        entry = {"extractionState": "manual", "localizations": {}}
        if comment:
            entry["comment"] = comment
        for language, parts in languages.items():
            text, substitutions = "", {}
            for part in parts:
                if isinstance(part, str):
                    text += part.replace("%", "%%")
                elif part[0] == "arg":
                    text += f"%{numbers[part[1]]}$@"
                else:
                    text += f"%#@{part[1]}@"
                    substitutions[part[1]] = {
                        "argNum": numbers[part[1]],
                        "formatSpecifier": "lld",
                        "variations": {
                            "plural": {
                                category: unit("".join("%arg" if isinstance(p, tuple) else p.replace("%", "%%") for p in form))
                                for category, form in sorted(part[2].items())
                            }
                        },
                    }
            localization = unit(text)
            if substitutions:
                localization["substitutions"] = substitutions
            entry["localizations"][language] = localization
        strings[key] = entry
    table = {"sourceLanguage": SOURCE, "strings": strings, "version": "1.0"}
    return json.dumps(table, ensure_ascii=False, indent=2, sort_keys=True) + "\n"


def unit(value):
    return {"stringUnit": {"state": "translated", "value": value}}


def swift(messages, tables):
    """Return the Swift functions that give the messages their arguments."""
    lines = [
        "// Generated from apps/locales by generate.py. Do not edit.",
        "",
        "import Foundation",
        "",
        "/// Every text of the app, in the user's language.",
        "public enum L10n {",
        "  private static let bundle = LocalizedStringResource.BundleDescription.atURL(Bundle.module.bundleURL)",
        "",
        "  // For tests.",
        "  static var resources: Bundle { .module }",
        "  static let keys = [",
        *(f'    "{key}",' for key in messages),
        "  ]",
    ]
    for key, (args, _, _) in messages.items():
        lines += ["", f"  /// {tables[SOURCE][key]}"]
        values = "".join(f"\\({name})" for name in args)
        resource = f'LocalizedStringResource("{key}", defaultValue: "{values}", bundle: bundle)'
        if args:
            parameters = ", ".join(f"{name}: {kind}" for name, kind in args.items())
            lines.append(f"  public static func {key}({parameters}) -> LocalizedStringResource {{")
        else:
            lines.append(f"  public static var {key}: LocalizedStringResource {{")
        lines += [f"    {resource}", "  }"]
    return "\n".join(lines + ["}", ""])


def swift_ask(messages):
    """Return the texts for the system's dialog as Swift constants."""
    lines = [
        "// Generated from apps/locales by generate.py. Do not edit.",
        "",
        "/// Why the system asks for the password of an administrator, by language.",
        "enum AskTexts {",
        "  /// The first one is for everybody who has none of them.",
        f"  static let languages = [{', '.join(go_string(language) for language in LANGUAGES)}]",
    ]
    for key, (args, languages, _) in messages.items():
        if args:
            raise Invalid(f"{key}: it may not have placeholders")
        lines += ["", f"  static let {key} = ["]
        lines += [f"    {go_string(language)}: {go_string(''.join(parts))}," for language, parts in languages.items()]
        lines += ["  ]"]
    return "\n".join(lines + ["}", ""])


def windows(messages):
    """Return the messages in the words of Windows."""
    out, errors = {}, []
    for key, (args, languages, comment) in messages.items():
        if key.endswith(WINDOWS):
            base = messages.get(key.removesuffix(WINDOWS))
            if base is None or not set(args.items()) <= set(base[0].items()):
                errors.append(f"{key}: it does not belong to a message with the same placeholders")
            continue
        own = messages.get(key + WINDOWS)
        parts = own[1] if own else {l: [in_pc(l, p) for p in ps] for l, ps in languages.items()}
        out[key] = (args, parts, comment)
        for language, text in parts.items():
            if found := FOREIGN.search(json.dumps(text, ensure_ascii=False)):
                NOT_FOR_WINDOWS.setdefault(key, f"{language}: {found[0]!r}")
    if errors:
        raise Invalid("\n".join(errors))
    return out


# Messages that still have words of the Mac, as "language: word". Their Go
# functions say so, and staticcheck finds who uses them.
NOT_FOR_WINDOWS = {}


def in_pc(language, part):
    if isinstance(part, str):
        for mac, pc in PC[language]:
            part = re.sub(rf"(?<![A-Za-z]){mac}(?![A-Za-z])", pc, part)
        return part
    if part[0] == "plural":
        return ("plural", part[1], {c: [in_pc(language, p) for p in form] for c, form in part[2].items()})
    return part


GO_KEYWORDS = {"range", "type", "map", "func", "interface"}


def go(messages, tables):
    """Return the Go functions that say the messages."""
    lines = [
        "// Code generated from apps/locales by generate.py. DO NOT EDIT.",
        "",
        "package text",
    ]
    for key, (args, languages, _) in sorted(messages.items(), key=lambda m: m[0].lower()):
        name = key[0].upper() + key[1:]
        kinds = {n: "int" if k == "Int" else "string" for n, k in args.items()}
        # Two of the same type could be given in the wrong order.
        named = len(set(kinds.values())) < len(kinds)
        lines += ["", f"// {name} says {go_string(in_pc(SOURCE, tables[SOURCE].get(key + WINDOWS, tables[SOURCE][key])))}."]
        if key in NOT_FOR_WINDOWS:
            lines += ["//", f"// Deprecated: it has words of the Mac ({NOT_FOR_WINDOWS[key]}). Add {key}{WINDOWS}."]
        if named:
            fields = "; ".join(f"{field(n)} {k}" for n, k in kinds.items())
            lines += [f"type {name} struct {{ {fields} }}", "", f"func (m {name}) String() string {{"]
            value = {n: f"m.{field(n)}" for n in kinds}
        else:
            value = {n: n + "Text" if n in GO_KEYWORDS else n for n in kinds}
            lines.append(f"func {name}({', '.join(f'{value[n]} {k}' for n, k in kinds.items())}) string {{")
        expressions = {l: go_expression(parts, value) for l, parts in languages.items()}
        for language in LANGUAGES:
            if language != SOURCE:
                lines += [f"\tif language() == {go_string(language)} {{", f"\t\treturn {expressions[language]}", "\t}"]
        lines += [f"\treturn {expressions[SOURCE]}", "}"]
    return "\n".join(lines + [""])


def field(name):
    return name[0].upper() + name[1:]


def go_string(value):
    return json.dumps(value, ensure_ascii=False)


def go_expression(parts, value):
    out = []
    for part in parts:
        if isinstance(part, str):
            out.append(go_string(part))
        elif part[0] == "arg":
            out.append(value[part[1]])
        else:
            count, forms = value[part[1]], part[2]
            texts = {c: " + ".join(f"number({count})" if isinstance(p, tuple) else go_string(p) for p in form) for c, form in forms.items()}
            out.append(f"plural({count}, {texts['one']}, {texts['other']})" if len(texts) > 1 else texts["other"])
    return " + ".join(out) or '""'


def gofmt(source):
    return subprocess.run(["gofmt"], input=source, capture_output=True, text=True, check=True).stdout


def main():
    tables = load()
    messages = compile_tables(tables)
    pc = windows(messages)
    mac = {key: message for key, message in messages.items() if not key.endswith(WINDOWS)}
    ask = {key: mac.pop(key) for key in list(mac) if ASK.match(key)}
    outputs = {
        MACOS / "Resources" / "Localizable.xcstrings": catalog(mac),
        MACOS / "Generated" / "L10n.swift": swift(mac, tables),
        ADMINISTRATOR / "Generated" / "AskTexts.swift": swift_ask(ask),
        DESKTOP / "text_gen.go": gofmt(go(pc, tables)),
    }
    stale = [p for p, text in outputs.items() if not p.exists() or p.read_text(encoding="utf-8") != text]
    if "--check" in sys.argv[1:]:
        for path in stale:
            print(f"{path} is not up to date; run apps/locales/generate.py", file=sys.stderr)
        return 1 if stale else 0
    for path in stale:
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(outputs[path], encoding="utf-8")
    return 0


if __name__ == "__main__":
    try:
        sys.exit(main())
    except Invalid as error:
        sys.exit(str(error))
