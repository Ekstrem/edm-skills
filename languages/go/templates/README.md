# Go: структура сервиса и QG-618

`check_structure.py` + `structure.yaml` — исполняемая структурная проверка
Go-микросервиса. Это Go-адаптация .NET QG-618: один микросервис = ровно один
bounded context, плюс обязательные пакеты слоёв и файлы. Скрипт не заменяет
поведенческие gates, проверку manifest-содержимого и семантический QG-619
analyzer (`contextidentity`).

## Установка и запуск

Скопируйте `check_structure.py` и `structure.yaml` рядом в корень Go-сервиса.
Нужен только Python 3.10+, PyYAML и другие пакеты не требуются.

```powershell
python check_structure.py                         # schema рядом со скриптом, root = .
python check_structure.py --root <сервис>
python check_structure.py --schema <structure.yaml> --root <сервис>
python check_structure.py --selftest
```

Без `--schema` файл `structure.yaml` ищется сначала рядом со скриптом, затем в
текущем каталоге. Все пути в схеме считаются от `root`, а сам `root`
присоединяется к каталогу из `--root`.

Коды возврата:

| Код | Значение |
|---|---|
| 0 | структура соответствует схеме |
| 1 | найдено нарушение структуры (печатаются все нарушения) |
| 2 | `structure.yaml` не найден, невалиден (версия, типы, синтаксис) |

Отсутствие каталога, на который указывает `root`, — нарушение структуры (код 1),
а отсутствие/невалидность самого файла схемы — код 2.

В шаблоне `expected_context: ""` — необязательное поле; пустое значение означает
проверку только единственности контекста. Если оно непустое, имя должно точно
совпасть. Схема — плоский YAML (`ключ: значение`, `[a, b]` или блок `- ...`);
вложенные словари не поддерживаются. Ключи `root`, `required_packages`,
`required_test_packages`, `required_files` обязательны.

## Что проверяется и как это соотносится с .NET

- Каждый пакет из `required_packages` существует и содержит хотя бы один
  production `.go` файл (не `_test.go` и не файл с маркером
  `// Code generated ... DO NOT EDIT.`).
- Каждый пакет из `required_test_packages` содержит хотя бы один `_test.go`.
  В Go unit/integration-тесты co-located рядом с кодом; отдельных проектов
  `.NET Domain.Tests`/`IntegrationTests` нет. Их дополняют `required_files`
  (в шаблоне — `test-manifest.json` и `test-manifest.integration.json`).
- Каждый файл из `required_files` существует. Содержимое manifest проверяет
  `scripts/verify_go_tests.py`/CI, а не этот скрипт.
- `.NET DomainServices` не имеет отдельного пакета: его роль выполняют доменные
  операции и колбэки внутри `internal/domain`.
- Канонические Go-пакеты навыка: `internal/domain`,
  `internal/application/commands`, `internal/application/queries`,
  `internal/storage`, `internal/readmodel`, `internal/api`. Имена проектов вида
  `{Context}.Api`/`{Context}.Domain` не копируются.

Сопоставление слоёв: `Domain` + `DomainServices` → `internal/domain`;
`Application` → `internal/application/commands` и `internal/application/queries`;
`Storage` → `internal/storage`; `ReadModel` → `internal/readmodel`;
`Api` → `internal/api`; тестовые проекты → co-located `_test.go` + manifests.

## Bounded context: что считается контекстом

Скрипт рекурсивно сканирует production `.go` файлы под `root`, пропуская
`vendor`, `testdata`, скрытые каталоги (включая `.git`), каталоги/файлы,
которые Go-инструменты игнорируют по ведущим `.`/`_`, а также `_test.go` и
generated-файлы. Имена контекстов извлекаются только из прямых строковых
литералов в двух формах:

```go
definition.NewBoundedContextDescription("Orders", 1)
definition.BoundedContextDescription{ContextName: "Orders", MicroserviceVersion: 1}
```

Префикс пакета перед именем допустим; поддерживаются обычные и raw (`` ` ``)
строки. Содержимое комментариев и других строковых литералов не учитывается.
Должно найтись ровно одно различное имя контекста: ноль или несколько — нарушение.
При непустом `expected_context` требуется точное совпадение.

Границы: разрешения констант, переменных, конкатенации строк, алиасов типов и
других косвенных значений нет — это сознательно структурная проверка, а не
`go/types`. Например, вызов с константой вместо литерала даст «контекст не
найден». Build tags/GOOS не вычисляются; синтаксически некорректный Go может
сканироваться непредсказуемо. Семантическую привязку идентификатора контекста
к Go module проверяет отдельный analyzer QG-619 `contextidentity`, а не этот
скрипт.

## CI

Если файлы находятся в корне сервиса, добавьте обязательный шаг (без
`continue-on-error`):

```yaml
- name: QG-618 Go structure
  run: python check_structure.py --root .
```

Запуск из checkout `edm-skills` без копирования:

```powershell
python languages/go/templates/check_structure.py `
  --schema languages/go/templates/structure.yaml --root <сервис>
```

Встроенный selftest (`--selftest`) создаёт временные сервисы и проверяет
принятие валидной структуры, отсутствие пакета/test-пакета/файла, два контекста,
ноль контекстов, несовпадение `expected_context`, игнорирование комментариев,
строк, тестов, `vendor`/`testdata`/скрытых каталогов и коды возврата CLI.
