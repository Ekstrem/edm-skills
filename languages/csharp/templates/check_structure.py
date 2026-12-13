#!/usr/bin/env python3
"""check_structure.py — валидатор схемы каталога микросервиса (structure.yaml).

Превращает структуру каталога из текста в проверяемое условие. Главное правило
схемы — «один микросервис = один ограниченный контекст»: все проекты в `src/`
обязаны иметь один и тот же префикс контекста. Два разных префикса
(например `Journal.*` и `Catalog.*` в одном `src/`) — нарушение.

УСТАНОВКА В СЕРВИС (QG-618): скопируйте `structure.yaml` и `check_structure.py`
в корень микросервиса рядом (оба файла, соседями). Тогда запуск без --schema
находит схему автоматически. Файл структуры — исполняемая копия нормы; сама
норма QG-618 описана в каталоге QG (quality-gates.md).

Запуск:
    python check_structure.py                      # сканирует текущий каталог
    python check_structure.py --root <микросервис>
    python check_structure.py --schema <schema.yaml> --root <микросервис>
    python check_structure.py --selftest           # 6/6

Код возврата: 0 — схема соблюдена; 1 — нарушение; 2 — нет structure.yaml.
"""

import argparse
import re
import sys
from pathlib import Path

SCHEMA_NAME = "structure.yaml"


class StructureError(Exception):
    """Ошибка валидатора: печатается без трейсбека, код возврата 1."""


# --------------------------------------------------------------------------
# Мини-парсер плоского YAML (как в edm-skills/scripts/build.py, без PyYAML).
# --------------------------------------------------------------------------

def _strip_comment(line: str) -> str:
    quote = None
    for i, ch in enumerate(line):
        if quote is not None:
            if ch == quote:
                quote = None
        elif ch in "\"'":
            quote = ch
        elif ch == "#":
            return line[:i]
    return line


def load_flat_yaml(path: Path) -> dict:
    data = {}
    current_key = None
    for lineno, raw in enumerate(path.read_text(encoding="utf-8-sig").splitlines(), 1):
        line = _strip_comment(raw).rstrip()
        if not line.strip() or line.strip() == "---":
            continue
        where = f"{path}:{lineno}"
        stripped = line.strip()
        if stripped.startswith("- "):
            if current_key is None or not isinstance(data.get(current_key), list):
                raise StructureError(f"{where}: элемент списка без ключа")
            data[current_key].append(stripped[2:].strip())
            continue
        if ":" not in stripped:
            raise StructureError(f"{where}: ожидалось 'ключ: значение'")
        key, _, rest = stripped.partition(":")
        key = key.strip()
        rest = rest.strip()
        if not key:
            raise StructureError(f"{where}: пустой ключ")
        if key in data:
            raise StructureError(f"{where}: повторяющийся ключ '{key}'")
        if not rest:
            data[key] = []
        elif rest.startswith("["):
            body = rest[1:-1].strip()
            data[key] = [x.strip() for x in body.split(",")] if body else []
        else:
            data[key] = _parse_scalar(rest, where)
        current_key = key
    return data


def _parse_scalar(raw: str, where: str) -> str:
    value = raw.strip()
    if not value:
        raise StructureError(f"{where}: пустое значение")
    if value[0] in "\"'":
        if len(value) < 2 or value[-1] != value[0]:
            raise StructureError(f"{where}: незакрытая кавычка в {value!r}")
        return value[1:-1]
    return value


# --------------------------------------------------------------------------
# Логика проверки.
# --------------------------------------------------------------------------

def load_schema(path: Path) -> dict:
    if not path.is_file():
        raise StructureError(f"не найден файл схемы: {path}")
    schema = load_flat_yaml(path)
    if str(schema.get("schema")) != "1":
        raise StructureError(
            f"{path}: неизвестная версия схемы '{schema.get('schema')}' — ожидалась 1"
        )
    for key in ("root", "context_prefix_re", "required_layers"):
        if key not in schema:
            raise StructureError(f"{path}: в схеме нет ключа '{key}'")
    # Плоский YAML не различает типы: 'true'/'false' приходят строкой.
    sc = schema.get("single_context")
    if isinstance(sc, str):
        if sc.lower() == "true":
            schema["single_context"] = True
        elif sc.lower() == "false":
            schema["single_context"] = False
        else:
            raise StructureError(f"{path}: single_context должен быть true или false, получено '{sc}'")
    return schema


def analyze(root: Path, schema: dict) -> list[str]:
    """Возвращает список нарушений (пустой = схема соблюдена)."""
    problems = []
    scan = root / str(schema["root"])
    if not scan.is_dir():
        return [f"нет каталога {scan} — нечего проверять"]

    try:
        prefix_re = re.compile(str(schema["context_prefix_re"]))
    except re.error as exc:
        return [f"невалидный context_prefix_re в схеме: {exc}"]

    contexts: set[str] = set()
    layers_found: set[str] = set()

    for entry in sorted(scan.iterdir()):
        if not entry.is_dir():
            continue
        # Проект слоя = каталог с хотя бы одним .csproj. Это отсекает файлы
        # вроде nuget.config и служебные папки без проектов.
        if not any(entry.glob("*.csproj")):
            continue
        m = prefix_re.match(entry.name)
        if not m:
            continue
        contexts.add(m.group(1))
        layers_found.add(entry.name[m.end():])

    if not contexts:
        return [f"в {scan} не найдено ни одного проекта с префиксом контекста"]

    if schema.get("single_context") is True and len(contexts) > 1:
        problems.append(
            "несколько ограниченных контекстов в одном микросервисе: "
            + ", ".join(sorted(contexts))
            + " (должен быть ровно один)"
        )

    context = sorted(contexts)[0]
    for suffix in schema["required_layers"]:
        if suffix not in layers_found:
            problems.append(f"нет обязательного слоя {context}.{suffix}")

    return problems


# --------------------------------------------------------------------------
# Selftest.
# --------------------------------------------------------------------------

def selftest() -> int:
    import tempfile

    ok = total = 0

    def case(label, expect_bad, tree, schema_override=None):
        nonlocal ok, total
        total += 1
        with tempfile.TemporaryDirectory() as tmp:
            base = Path(tmp)
            (base / "src").mkdir(parents=True)
            for name in tree:
                # "nuget.config" в тесте — файл, а не каталог; его создаём отдельно.
                if name == "nuget.config":
                    continue
                d = base / "src" / name
                d.mkdir()
                (d / f"{name}.csproj").write_text("<Project/>")
            if "nuget.config" in tree:
                (base / "src" / "nuget.config").write_text("")
            schema = {
                "schema": "1",
                "root": "src",
                "context_prefix_re": r"^([A-Za-z][A-Za-z0-9_]*)\.",
                "single_context": True,
                "required_layers": ["Api", "Domain", "Domain.Tests"],
            }
            if schema_override:
                schema.update(schema_override)
            got = analyze(base, schema)
            bad = bool(got)
            if bad == expect_bad:
                ok += 1
            else:
                print(f"  [FAIL] {label}: bad={bad} want={expect_bad} {got}")

    case("один контекст, все слои", False,
         ["Journal.Api", "Journal.Domain", "Journal.Domain.Tests"])
    case("два контекста", True,
         ["Journal.Api", "Journal.Domain", "Catalog.Api", "Catalog.Domain"])
    case("не хватает слоя", True,
         ["Journal.Api", "Journal.Domain"])
    case("нет проектов", True, [])
    case("single_context выключен — два префикса не нарушение", False,
         ["Journal.Api", "Catalog.Api"], {"single_context": False, "required_layers": []})
    case("непроектный каталог без префикса игнорируется", False,
         ["Journal.Api", "Journal.Domain", "Journal.Domain.Tests", "nuget.config"])

    print(f"check_structure --selftest: {ok}/{total}")
    return 0 if ok == total else 1


def main(argv=None) -> int:
    if hasattr(sys.stdout, "reconfigure"):
        sys.stdout.reconfigure(encoding="utf-8", errors="replace")

    parser = argparse.ArgumentParser(
        prog="check_structure.py",
        description="Валидатор схемы каталога микросервиса (structure.yaml).",
    )
    parser.add_argument("--root", default=".", help="корень микросервиса")
    parser.add_argument("--schema", default=None, help="путь к structure.yaml")
    parser.add_argument("--selftest", action="store_true")
    args = parser.parse_args(argv)

    if args.selftest:
        return selftest()

    root = Path(args.root).resolve()
    # Default: схема лежит рядом со скриптом (templates/structure.yaml). При
    # копировании в корень сервиса оба файла кладутся вместе — ищется соседом.
    schema_path = (
        Path(args.schema).resolve()
        if args.schema
        else Path(__file__).resolve().with_name(SCHEMA_NAME)
    )
    if not schema_path.is_file():
        print(f"::error::check_structure: нет {schema_path}")
        return 2

    try:
        schema = load_schema(schema_path)
        problems = analyze(root, schema)
    except StructureError as exc:
        print(f"::error::check_structure: {exc}")
        return 1

    if problems:
        for p in problems:
            print(f"::error::check_structure: {p}")
        print(f"проверено: {root} | нарушений: {len(problems)}")
        return 1

    print(f"структура в порядке: {root} (один контекст, слои на месте)")
    return 0


if __name__ == "__main__":
    sys.exit(main())
