#!/usr/bin/env python3
"""check_structure.py — структурная проверка Go-микросервиса (QG-618).

Проверяет по structure.yaml:
  * schema: 1 и корректность плоского YAML;
  * обязательные Go-пакеты: в каждом есть production .go файл;
  * обязательные test-пакеты: в каждом есть хотя бы один _test.go;
  * обязательные файлы (например test-manifest*.json);
  * один микросервис = ровно один bounded context.

Запуск:
    python check_structure.py
    python check_structure.py --root <каталог сервиса>
    python check_structure.py --schema <structure.yaml> --root <каталог сервиса>
    python check_structure.py --selftest

Без --schema structure.yaml ищется рядом со скриптом, затем в текущем каталоге.
Коды возврата: 0 — OK; 1 — нарушение структуры; 2 — схема не найдена/невалидна.
Требуется только Python 3.10+; PyYAML и другие пакеты не нужны.
"""

from __future__ import annotations

import argparse
import os
import re
import sys
from pathlib import Path

SCHEMA_NAME = "structure.yaml"
SCHEMA_VERSION = "1"

EXIT_OK = 0
EXIT_VIOLATION = 1
EXIT_SCHEMA = 2

# Каталоги, которые Go-инструменты не считают частью сборки/сервиса.
_EXCLUDED_DIRS = {"vendor", "testdata"}

# Стандартный маркер сгенерированного Go-файла (см. go generate / go/ast).
_GENERATED_RE = re.compile(r"^// Code generated .* DO NOT EDIT\.[ \t\r]*$", re.MULTILINE)

_HEX_DIGITS = frozenset("0123456789abcdefABCDEF")

_GO_SIMPLE_ESCAPES = {
    "a": "\a",
    "b": "\b",
    "f": "\f",
    "n": "\n",
    "r": "\r",
    "t": "\t",
    "v": "\v",
    "\\": "\\",
    '"': '"',
    "'": "'",
}


class SchemaError(Exception):
    """Схема не найдена или невалидна (код возврата 2)."""


# --------------------------------------------------------------------------
# Мини-парсер плоского YAML (без PyYAML, как в C#-шаблоне edm-skills).
# --------------------------------------------------------------------------

def _strip_comment(line: str) -> str:
    quote = None
    i = 0
    while i < len(line):
        ch = line[i]
        if quote is not None:
            if quote == '"' and ch == "\\":
                i += 2
                continue
            if ch == quote:
                quote = None
        elif ch in "\"'":
            quote = ch
        elif ch == "#":
            return line[:i]
        i += 1
    return line


def _parse_scalar(raw: str, where: str) -> str:
    value = raw.strip()
    if not value:
        raise SchemaError(f"{where}: пустое значение")
    if value[0] in "\"'":
        quote = value[0]
        if len(value) < 2 or value[-1] != quote:
            raise SchemaError(f"{where}: незакрытая кавычка в {value!r}")
        return value[1:-1]
    return value


def _parse_inline_list(body: str, where: str) -> list[str]:
    if not body.strip():
        return []
    items: list[str] = []
    buf: list[str] = []
    quote = None
    i = 0
    while i < len(body):
        ch = body[i]
        if quote is not None:
            buf.append(ch)
            if quote == '"' and ch == "\\" and i + 1 < len(body):
                buf.append(body[i + 1])
                i += 2
                continue
            if ch == quote:
                quote = None
        elif ch in "\"'":
            quote = ch
            buf.append(ch)
        elif ch == ",":
            item = "".join(buf).strip()
            if not item:
                raise SchemaError(f"{where}: пустой элемент списка")
            items.append(_parse_scalar(item, where))
            buf = []
        else:
            buf.append(ch)
        i += 1
    if quote is not None:
        raise SchemaError(f"{where}: незакрытая кавычка в списке")
    item = "".join(buf).strip()
    if not item:
        raise SchemaError(f"{where}: пустой элемент списка")
    items.append(_parse_scalar(item, where))
    return items


def load_flat_yaml(path: Path) -> dict:
    try:
        text = path.read_text(encoding="utf-8-sig")
    except OSError as exc:
        raise SchemaError(f"не удалось прочитать {path}: {exc}") from exc
    except UnicodeDecodeError as exc:
        raise SchemaError(f"{path}: файл не является корректным UTF-8: {exc}") from exc

    data: dict = {}
    current_key = None
    for lineno, raw in enumerate(text.splitlines(), 1):
        line = _strip_comment(raw).rstrip()
        stripped = line.strip()
        if not stripped or stripped == "---":
            continue
        where = f"{path}:{lineno}"
        if stripped == "-" or stripped.startswith("- "):
            if current_key is None or not isinstance(data.get(current_key), list):
                raise SchemaError(f"{where}: элемент списка без ключа-списка")
            item = stripped[2:].strip() if stripped.startswith("- ") else ""
            if not item:
                raise SchemaError(f"{where}: пустой элемент списка")
            data[current_key].append(_parse_scalar(item, where))
            continue
        if ":" not in stripped:
            raise SchemaError(f"{where}: ожидалось 'ключ: значение'")
        key, _, rest = stripped.partition(":")
        key = key.strip()
        rest = rest.strip()
        if not key:
            raise SchemaError(f"{where}: пустой ключ")
        if key in data:
            raise SchemaError(f"{where}: повторяющийся ключ '{key}'")
        if not rest:
            data[key] = []
        elif rest.startswith("["):
            if not rest.endswith("]"):
                raise SchemaError(f"{where}: незакрытый список")
            data[key] = _parse_inline_list(rest[1:-1], where)
        else:
            data[key] = _parse_scalar(rest, where)
        current_key = key
    return data


def load_schema(path: Path) -> dict:
    if not path.is_file():
        raise SchemaError(f"не найден файл схемы: {path}")
    data = load_flat_yaml(path)

    version = data.get("schema")
    if not isinstance(version, str) or version != SCHEMA_VERSION:
        given = "<нет>" if version is None else repr(version)
        raise SchemaError(
            f"{path}: неподдерживаемая версия схемы {given}; ожидалось schema: 1"
        )

    for key in (
        "root",
        "required_packages",
        "required_test_packages",
        "required_files",
    ):
        if key not in data:
            raise SchemaError(f"{path}: в схеме нет обязательного ключа '{key}'")

    root = data["root"]
    if not isinstance(root, str) or not root.strip():
        raise SchemaError(f"{path}: root должен быть непустой строкой")

    lists: dict[str, list[str]] = {}
    for key in (
        "required_packages",
        "required_test_packages",
        "required_files",
    ):
        value = data[key]
        if not isinstance(value, list):
            raise SchemaError(
                f"{path}: {key} должен быть списком (блок '- ...' или [a, b])"
            )
        cleaned: list[str] = []
        for item in value:
            if not isinstance(item, str) or not item.strip():
                raise SchemaError(
                    f"{path}: {key} содержит пустой или нестроковый элемент"
                )
            cleaned.append(item)
        lists[key] = cleaned

    expected = data.get("expected_context", "")
    if not isinstance(expected, str):
        raise SchemaError(
            f'{path}: expected_context должен быть строкой; '
            f'пустое значение задайте как expected_context: ""'
        )

    schema = {
        "schema": SCHEMA_VERSION,
        "root": root,
        "expected_context": expected,
    }
    schema.update(lists)
    return schema


# --------------------------------------------------------------------------
# Лёгкий Go-сканер: комментарии и строки не создают ложных совпадений.
# --------------------------------------------------------------------------

def _decode_go_string(content: str) -> str | None:
    """Декодирует Go-escapes внутри interpreted string; None — если литерал плох."""
    if "\\" not in content:
        return content
    out: list[str] = []
    i = 0
    n = len(content)
    while i < n:
        ch = content[i]
        if ch != "\\":
            out.append(ch)
            i += 1
            continue
        i += 1
        if i >= n:
            return None
        esc = content[i]
        i += 1
        if esc in _GO_SIMPLE_ESCAPES:
            out.append(_GO_SIMPLE_ESCAPES[esc])
        elif esc in "01234567":
            digits = esc
            for _ in range(2):
                if i < n and content[i] in "01234567":
                    digits += content[i]
                    i += 1
                else:
                    break
            out.append(chr(int(digits, 8)))
        elif esc == "x":
            digits = content[i : i + 2]
            if len(digits) != 2 or any(c not in _HEX_DIGITS for c in digits):
                return None
            out.append(chr(int(digits, 16)))
            i += 2
        elif esc == "u":
            digits = content[i : i + 4]
            if len(digits) != 4 or any(c not in _HEX_DIGITS for c in digits):
                return None
            out.append(chr(int(digits, 16)))
            i += 4
        elif esc == "U":
            digits = content[i : i + 8]
            if len(digits) != 8 or any(c not in _HEX_DIGITS for c in digits):
                return None
            value = int(digits, 16)
            if value > 0x10FFFF:
                return None
            out.append(chr(value))
            i += 8
        else:
            return None
    return "".join(out)


def _scan_go_tokens(source: str) -> list[tuple[str, str | None]]:
    """Токены Go: ident, string (значение), punct. Комментарии отбрасываются."""
    tokens: list[tuple[str, str | None]] = []
    i = 0
    n = len(source)
    while i < n:
        ch = source[i]
        if ch in " \t\r\n":
            i += 1
            continue
        if ch == "/" and i + 1 < n and source[i + 1] == "/":
            end = source.find("\n", i + 2)
            i = n if end < 0 else end + 1
            continue
        if ch == "/" and i + 1 < n and source[i + 1] == "*":
            end = source.find("*/", i + 2)
            i = n if end < 0 else end + 2
            continue
        if ch == '"':
            j = i + 1
            chars: list[str] = []
            closed = False
            while j < n:
                cj = source[j]
                if cj == "\\":
                    if j + 1 < n:
                        chars.append(cj)
                        chars.append(source[j + 1])
                        j += 2
                    else:
                        j += 1
                    continue
                if cj == '"':
                    closed = True
                    j += 1
                    break
                if cj == "\n":
                    break
                chars.append(cj)
                j += 1
            if closed:
                tokens.append(("string", _decode_go_string("".join(chars))))
            i = j
            continue
        if ch == "`":
            end = source.find("`", i + 1)
            if end < 0:
                i = n
                continue
            raw_value = source[i + 1 : end].replace("\r", "")
            tokens.append(("string", raw_value))
            i = end + 1
            continue
        if ch == "'":
            j = i + 1
            while j < n:
                cj = source[j]
                if cj == "\\":
                    j += 2
                    continue
                if cj == "'":
                    j += 1
                    break
                if cj == "\n":
                    break
                j += 1
            i = j
            continue
        if ch == "_" or ch.isalpha():
            j = i + 1
            while j < n and (source[j] == "_" or source[j].isalnum()):
                j += 1
            tokens.append(("ident", source[i:j]))
            i = j
            continue
        tokens.append(("punct", ch))
        i += 1
    return tokens


def _context_name_in_literal(
    tokens: list[tuple[str, str | None]], start: int
) -> str | None:
    """Ищет ContextName: "<name>" на верхнем уровне composite literal."""
    depth = 1
    j = start
    n = len(tokens)
    while j < n and depth > 0:
        kind, value = tokens[j]
        if kind == "punct":
            if value in "{[(":
                depth += 1
            elif value in "}])":
                depth -= 1
                if depth == 0:
                    break
        elif depth == 1 and kind == "ident" and value == "ContextName":
            if (
                j + 2 < n
                and tokens[j + 1] == ("punct", ":")
                and tokens[j + 2][0] == "string"
                and tokens[j + 2][1] is not None
            ):
                return tokens[j + 2][1]
        j += 1
    return None


def _find_context_names(source: str) -> list[str]:
    tokens = _scan_go_tokens(source)
    found: list[str] = []
    n = len(tokens)
    for i, (kind, value) in enumerate(tokens):
        if kind != "ident":
            continue
        if value == "NewBoundedContextDescription":
            if (
                i + 2 < n
                and tokens[i + 1] == ("punct", "(")
                and tokens[i + 2][0] == "string"
                and tokens[i + 2][1] is not None
            ):
                found.append(tokens[i + 2][1])
        elif value == "BoundedContextDescription":
            if i + 1 < n and tokens[i + 1] == ("punct", "{"):
                name = _context_name_in_literal(tokens, i + 2)
                if name is not None:
                    found.append(name)
    return found


# --------------------------------------------------------------------------
# Логика проверки.
# --------------------------------------------------------------------------

def _read_source(path: Path) -> str:
    return path.read_text(encoding="utf-8-sig", errors="replace")


def _has_generated_marker(source: str) -> bool:
    return _GENERATED_RE.search(source) is not None


def _display(path: Path, base: Path) -> str:
    try:
        return path.relative_to(base).as_posix()
    except ValueError:
        return str(path)


def _iter_production_go_files(scan: Path):
    """Production .go файлы под scan; как go tool, пропускает vendor/testdata/hidden."""
    for dirpath, dirnames, filenames in os.walk(scan):
        dirnames[:] = sorted(
            name
            for name in dirnames
            if name not in _EXCLUDED_DIRS and not name.startswith((".", "_"))
        )
        for filename in sorted(filenames):
            if filename.startswith((".", "_")):
                continue
            if not filename.endswith(".go") or filename.endswith("_test.go"):
                continue
            yield Path(dirpath) / filename


def _package_problem(package: str, pkg_dir: Path, *, test: bool) -> str | None:
    try:
        entries = sorted(pkg_dir.iterdir())
    except OSError as exc:
        return f"не удалось прочитать пакет {package!r} ({pkg_dir}): {exc}"

    for entry in entries:
        name = entry.name
        if not entry.is_file() or name.startswith((".", "_")):
            continue
        if test:
            if name.endswith("_test.go"):
                return None
            continue
        if not name.endswith(".go") or name.endswith("_test.go"):
            continue
        try:
            source = _read_source(entry)
        except OSError:
            # Файл есть; ошибку чтения всё равно сообщит скан контекстов.
            return None
        if not _has_generated_marker(source):
            return None

    if test:
        return f"в test-пакете {package!r} нет ни одного _test.go: {pkg_dir}"
    return (
        f"в пакете {package!r} нет production .go файла "
        f"(не _test.go и не generated): {pkg_dir}"
    )


def _collect_contexts(scan: Path, problems: list[str]) -> dict[str, list[str]]:
    contexts: dict[str, list[str]] = {}
    for path in _iter_production_go_files(scan):
        try:
            source = _read_source(path)
        except OSError as exc:
            problems.append(f"не удалось прочитать {path}: {exc}")
            continue
        if _has_generated_marker(source):
            continue
        names = _find_context_names(source)
        if not names:
            continue
        rel = _display(path, scan)
        for name in names:
            files = contexts.setdefault(name, [])
            if rel not in files:
                files.append(rel)
    return contexts


def analyze(root: Path, schema: dict) -> list[str]:
    """Возвращает список нарушений (пустой список = структура в порядке)."""
    problems: list[str] = []
    scan = root / str(schema["root"])
    if not scan.is_dir():
        return [f"корень схемы не найден или не является каталогом: {scan}"]

    for package in schema["required_packages"]:
        pkg_dir = scan / package
        if not pkg_dir.is_dir():
            problems.append(f"нет обязательного пакета {package!r}: {pkg_dir}")
            continue
        problem = _package_problem(package, pkg_dir, test=False)
        if problem:
            problems.append(problem)

    for package in schema["required_test_packages"]:
        pkg_dir = scan / package
        if not pkg_dir.is_dir():
            problems.append(f"нет обязательного test-пакета {package!r}: {pkg_dir}")
            continue
        problem = _package_problem(package, pkg_dir, test=True)
        if problem:
            problems.append(problem)

    for filename in schema["required_files"]:
        file_path = scan / filename
        if not file_path.is_file():
            problems.append(f"нет обязательного файла {filename!r}: {file_path}")

    contexts = _collect_contexts(scan, problems)
    if not contexts:
        problems.append(
            "не найден bounded context: ожидается ровно один прямой строковый литерал "
            'в NewBoundedContextDescription("<name>", ...) или '
            'BoundedContextDescription{ContextName: "<name>"} в production .go; '
            "константы и косвенные значения не разрешаются"
        )
    elif len(contexts) > 1:
        details = ", ".join(
            f"{name!r} ({', '.join(contexts[name])})" for name in sorted(contexts)
        )
        problems.append(
            "найдено несколько bounded context в одном микросервисе: "
            f"{details}; должен быть ровно один"
        )
    else:
        actual = next(iter(contexts))
        expected = schema.get("expected_context", "")
        if expected and actual != expected:
            problems.append(
                f"bounded context {actual!r} не совпадает с expected_context "
                f"{expected!r}; требуется точное совпадение"
            )

    return problems


# --------------------------------------------------------------------------
# Selftest.
# --------------------------------------------------------------------------

def selftest() -> int:
    import contextlib
    import io
    import shutil
    import tempfile

    required_packages = [
        "internal/domain",
        "internal/application/commands",
        "internal/application/queries",
        "internal/storage",
        "internal/readmodel",
        "internal/api",
    ]
    required_test_packages = ["internal/domain"]
    required_files = ["test-manifest.json", "test-manifest.integration.json"]

    passed = 0
    total = 0

    def fresh_schema(**overrides):
        schema = {
            "schema": "1",
            "root": ".",
            "expected_context": "",
            "required_packages": list(required_packages),
            "required_test_packages": list(required_test_packages),
            "required_files": list(required_files),
        }
        schema.update(overrides)
        return schema

    def make_valid(base: Path) -> None:
        for package in required_packages:
            package_dir = base / package
            package_dir.mkdir(parents=True, exist_ok=True)
            package_name = package.rsplit("/", 1)[-1]
            (package_dir / "stub.go").write_text(
                f"package {package_name}\n", encoding="utf-8"
            )
        domain = base / "internal" / "domain"
        (domain / "context.go").write_text(
            "package domain\n\n"
            'import "github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/definition"\n\n'
            'var OrdersBoundedContext = definition.NewBoundedContextDescription("Orders", 1)\n',
            encoding="utf-8",
        )
        (domain / "context_test.go").write_text(
            'package domain\n\nimport "testing"\n\n'
            "func TestContext(t *testing.T) {}\n",
            encoding="utf-8",
        )
        for filename in required_files:
            (base / filename).write_text("{}\n", encoding="utf-8")

    def analyze_case(label, expect_ok, builder=None, schema_overrides=None):
        nonlocal passed, total
        total += 1
        with tempfile.TemporaryDirectory() as tmp:
            base = Path(tmp)
            make_valid(base)
            if builder is not None:
                builder(base)
            problems = analyze(base, fresh_schema(**(schema_overrides or {})))
            if (not problems) == expect_ok:
                passed += 1
            else:
                outcome = "принят" if not problems else f"отклонён: {problems}"
                wanted = "принять" if expect_ok else "отклонить"
                print(f"  [FAIL] {label}: ожидалось {wanted}, получено {outcome}")

    def remove_required_package(base: Path) -> None:
        shutil.rmtree(base / "internal" / "storage")

    def package_without_production(base: Path) -> None:
        storage = base / "internal" / "storage"
        (storage / "stub.go").unlink()
        (storage / "stub_test.go").write_text("package storage\n", encoding="utf-8")

    def missing_test_file(base: Path) -> None:
        (base / "internal" / "domain" / "context_test.go").unlink()

    def missing_required_file(base: Path) -> None:
        (base / "test-manifest.integration.json").unlink()

    def two_contexts(base: Path) -> None:
        (base / "internal" / "api" / "other.go").write_text(
            'package api\n\nimport "example.com/service/seedworks/definition"\n\n'
            'var Catalog = definition.NewBoundedContextDescription("Catalog", 1)\n',
            encoding="utf-8",
        )

    def zero_contexts(base: Path) -> None:
        (base / "internal" / "domain" / "context.go").write_text(
            'package domain\n\nvar ContextName = "Orders"\n', encoding="utf-8"
        )

    def raw_string_context(base: Path) -> None:
        (base / "internal" / "domain" / "context.go").write_text(
            "package domain\n\n"
            "var OrdersBoundedContext = definition.BoundedContextDescription"
            '{ContextName: `Orders`, MicroserviceVersion: 1}\n',
            encoding="utf-8",
        )

    def generated_only_package(base: Path) -> None:
        api = base / "internal" / "api"
        (api / "stub.go").unlink()
        (api / "generated.go").write_text(
            "// Code generated by selftest. DO NOT EDIT.\npackage api\n\nvar X = 1\n",
            encoding="utf-8",
        )

    def add_non_code_contexts(base: Path) -> None:
        domain = base / "internal" / "domain"
        with (domain / "context.go").open("a", encoding="utf-8") as handle:
            handle.write(
                '\n// var CommentOnly = '
                'definition.NewBoundedContextDescription("CommentOnly", 1)\n'
            )
            handle.write(
                '/* var BlockOnly = '
                'definition.NewBoundedContextDescription("BlockOnly", 1) */\n'
            )
            handle.write(
                'var Embedded = "NewBoundedContextDescription(\\"StringOnly\\", 1)"\n'
            )
        with (domain / "context_test.go").open("a", encoding="utf-8") as handle:
            handle.write(
                '\nvar TestOnly = '
                'definition.NewBoundedContextDescription("TestOnly", 1)\n'
            )
        (domain / ".hidden.go").write_text(
            'package domain\n\nvar HiddenFileOnly = '
            'definition.NewBoundedContextDescription("HiddenFileOnly", 1)\n',
            encoding="utf-8",
        )
        for directory, package_name, context_name in (
            ("vendor/vendored", "vendored", "VendorOnly"),
            ("testdata", "testdata", "TestdataOnly"),
            (".hidden", "hidden", "HiddenOnly"),
            ("_ignored", "ignored", "IgnoredOnly"),
        ):
            path = base / directory
            path.mkdir(parents=True, exist_ok=True)
            (path / "context.go").write_text(
                f"package {package_name}\n\nvar BC = "
                f'definition.NewBoundedContextDescription("{context_name}", 1)\n',
                encoding="utf-8",
            )
        (base / "internal" / "api" / "generated.go").write_text(
            "// Code generated by selftest. DO NOT EDIT.\npackage api\n\n"
            "var GeneratedOnly = definition.BoundedContextDescription"
            '{ContextName: "GeneratedOnly"}\n',
            encoding="utf-8",
        )

    def only_fake_contexts(base: Path) -> None:
        (base / "internal" / "domain" / "context.go").write_text(
            'package domain\n\nconst BoundedContextName = "Orders"\n'
            "var OrdersBoundedContext = definition.NewBoundedContextDescription"
            "(BoundedContextName, 1)\n",
            encoding="utf-8",
        )
        add_non_code_contexts(base)

    analyze_case("валидный канонический сервис", True)
    analyze_case(
        "expected_context совпадает",
        True,
        schema_overrides={"expected_context": "Orders"},
    )
    analyze_case("raw string в composite literal", True, builder=raw_string_context)
    analyze_case("нет обязательного пакета", False, builder=remove_required_package)
    analyze_case(
        "в обязательном пакете только _test.go",
        False,
        builder=package_without_production,
    )
    analyze_case("нет _test.go в test-пакете", False, builder=missing_test_file)
    analyze_case("нет обязательного файла", False, builder=missing_required_file)
    analyze_case("два разных bounded context", False, builder=two_contexts)
    analyze_case("нет bounded context", False, builder=zero_contexts)
    analyze_case(
        "expected_context не совпадает",
        False,
        schema_overrides={"expected_context": "Billing"},
    )
    analyze_case(
        "комментарии, строки, тесты и исключённые каталоги не считаются",
        True,
        builder=add_non_code_contexts,
    )
    analyze_case(
        "константа и косвенные значения не дают контекст",
        False,
        builder=only_fake_contexts,
    )
    analyze_case(
        "в пакете только generated .go",
        False,
        builder=generated_only_package,
    )

    def write_schema_file(path: Path, schema: dict) -> None:
        lines = [
            "schema: 1",
            f'root: "{schema["root"]}"',
            f'expected_context: "{schema["expected_context"]}"',
            "required_packages:",
        ]
        lines += [f"  - {package}" for package in schema["required_packages"]]
        lines.append("required_test_packages:")
        lines += [f"  - {package}" for package in schema["required_test_packages"]]
        lines.append("required_files:")
        lines += [f"  - {filename}" for filename in schema["required_files"]]
        path.write_text("\n".join(lines) + "\n", encoding="utf-8")

    def cli_case(label, expected_code, builder=None, schema_mode="valid"):
        nonlocal passed, total
        total += 1
        with tempfile.TemporaryDirectory() as tmp:
            base = Path(tmp)
            make_valid(base)
            if builder is not None:
                builder(base)
            schema_path = base / "structure.yaml"
            if schema_mode == "valid":
                write_schema_file(schema_path, fresh_schema())
                args = ["--root", str(base), "--schema", str(schema_path)]
            elif schema_mode == "missing":
                args = [
                    "--root",
                    str(base),
                    "--schema",
                    str(base / "missing-structure.yaml"),
                ]
            elif schema_mode == "bad-version":
                schema_path.write_text(
                    "schema: 2\n"
                    'root: "."\n'
                    "required_packages: []\n"
                    "required_test_packages: []\n"
                    "required_files: []\n",
                    encoding="utf-8",
                )
                args = ["--root", str(base), "--schema", str(schema_path)]
            elif schema_mode == "not-list":
                schema_path.write_text(
                    "schema: 1\n"
                    'root: "."\n'
                    "required_packages: internal/domain\n"
                    "required_test_packages: []\n"
                    "required_files: []\n",
                    encoding="utf-8",
                )
                args = ["--root", str(base), "--schema", str(schema_path)]
            else:
                raise AssertionError(f"unknown schema_mode: {schema_mode}")
            with contextlib.redirect_stdout(io.StringIO()):
                rc = main(args)
            if rc == expected_code:
                passed += 1
            else:
                print(
                    f"  [FAIL] {label}: код возврата {rc}, ожидался {expected_code}"
                )

    cli_case("CLI: валидный сервис", 0)
    cli_case("CLI: нарушение", 1, builder=missing_required_file)
    cli_case("CLI: нет схемы", 2, schema_mode="missing")
    cli_case("CLI: неверная версия схемы", 2, schema_mode="bad-version")
    cli_case("CLI: обязательное поле не список", 2, schema_mode="not-list")

    print(f"check_structure.py --selftest: {passed}/{total}")
    return EXIT_OK if passed == total else EXIT_VIOLATION


# --------------------------------------------------------------------------
# CLI.
# --------------------------------------------------------------------------

def _default_schema_path() -> Path:
    beside_script = Path(__file__).resolve().with_name(SCHEMA_NAME)
    if beside_script.is_file():
        return beside_script
    return Path.cwd() / SCHEMA_NAME


def main(argv=None) -> int:
    if hasattr(sys.stdout, "reconfigure"):
        sys.stdout.reconfigure(encoding="utf-8", errors="replace")

    parser = argparse.ArgumentParser(
        prog="check_structure.py",
        description="Структурная проверка Go-микросервиса по structure.yaml (QG-618).",
    )
    parser.add_argument("--root", default=".", help="корень микросервиса")
    parser.add_argument("--schema", default=None, help="путь к structure.yaml")
    parser.add_argument(
        "--selftest",
        action="store_true",
        help="прогнать встроенные проверки на временных каталогах",
    )
    args = parser.parse_args(argv)

    if args.selftest:
        return selftest()

    root = Path(args.root).resolve()
    schema_path = (
        Path(args.schema).resolve() if args.schema else _default_schema_path()
    )
    if not schema_path.is_file():
        print(f"::error::check_structure: не найден файл схемы {schema_path}")
        return EXIT_SCHEMA

    try:
        schema = load_schema(schema_path)
    except SchemaError as exc:
        print(f"::error::check_structure: {exc}")
        return EXIT_SCHEMA

    problems = analyze(root, schema)
    if problems:
        for problem in problems:
            print(f"::error::check_structure: {problem}")
        print(f"проверено: {root} | нарушений: {len(problems)}")
        return EXIT_VIOLATION

    print(
        f"структура в порядке: {root} "
        "(один bounded context, обязательные пакеты и файлы на месте)"
    )
    return EXIT_OK


if __name__ == "__main__":
    sys.exit(main())
