# Rust Quality Gates — поведение и доказательства

> `RUST-QG-*` — локальные acceptance gates этого навыка, не существующие Clippy/Roslyn
> analyzers. Номера в последней колонке показывают семантическое соответствие edm-net,
> а не наличие автоматического analyzer. Каждый PASS требует фактической проверки на
> текущем SHA; тип, derive или workflow file сами по себе не доказывают runtime behavior.

## 1. Каталог

| Gate | Требование / Rust-эталон | Минимальное доказательство | edm-net |
|---|---|---|---|
| RUST-QG-001 | Все и только операции/запросы канвасов трассируются до кода и DTO | Canvas → route → application → aggregate → event/VO → MV → query → named tests | QG-601/704 |
| RUST-QG-002 | Domain изолирован от инфраструктуры | `cargo metadata`/manifest review + dependency review: нет Axum/Tokio/sqlx/storage/concrete bus | границы слоёв |
| RUST-QG-003 | BoundedContext/VO/AnemicModel/ReadModel используют штатные derives и точные attributes | Compile + derive behavior tests: description, VO keys, empty guard, clone/downcast/JSON roundtrip | QG-311 |
| RUST-QG-004 | `AggregateOperation` соблюдает command→state и explicit terminal | Builder matrix: once/order, state skip after command Exception, warnings, no discarded rules, intentional panic cases | QG-017/018/023/025 |
| RUST-QG-005 | Exception не публикуется; Success/WithWarnings публикуемы | `try_event` positive/negative; BusAdapter fault/spy tests; ноль событий на Exception | QG-021/112 |
| RUST-QG-006 | Notifier pass-through, BusAdapter не пишет БД | Decorator test: тот же результат/один observer call; DB access только в Durable handler | QG-103/104 |
| RUST-QG-007 | Команда ждёт per-operation durable completion | Blocking/fault-injection durable test: response не раньше append; ошибка не даёт ложный success | QG-110 |
| RUST-QG-008 | Application handler не собирает доменную candidate model | Code review + operation tests: handler передаёт input/command, aggregate строит candidate | QG-213 |
| RUST-QG-009 | Query читает только Read Store | Query fixture без Event Store; dependency review; found/empty/not-found tests | QG-306/706 |
| RUST-QG-010 | acted-on и resulting versions не смешаны; append атомарен | Различимые values + concurrent real-PG race: один success, один `RepositoryError::Concurrency` | QG-705 |
| RUST-QG-011 | Каждая проекция versioned/idempotent | Duplicate/stale/same-version/newer sequence и deep snapshots всех MV/secondary state | QG-305/306/707 |
| RUST-QG-012 | **Incremental == clean Rebuild** | Общие mapping functions, несколько batches, deep equality, повторный Rebuild и ошибки reset/project | QG-307/707 |
| RUST-QG-013 | Typed VO registry — persistence contract | Все aliases/keys; Unicode/NULL/int64 golden roundtrip; unknown alias/key и malformed payload rejected | QG-311 |
| RUST-QG-014 | Нет sync-over-async и потери durable errors | Review запрещает `block_on`/blocking waits; Tokio fault tests; returned errors сохраняются | QG-612 |
| RUST-QG-015 | Каждая операция/invariant/transition имеет behavioral test | Canvas→test matrix + exact test run; optional CoverageManifest не заменяет сценарии | QG-701/702 |
| RUST-QG-016 | Self-hosted API соответствует фактическому контракту | Axum Router tests каждого command/query endpoint, happy+negative, malformed transport и health | QG-614/706 |
| RUST-QG-017 | При выбранной authorization actor/ownership берутся из verified context | 401/403 каждого protected route, spoofed body actor игнорируется, чужие данные недоступны | QG-209 |
| RUST-QG-018 | Поддерживаемый профиль запускается end-to-end | Single-PostgreSQL: чистая БД, migrations, durable row, replay, projections, Rebuild, `/health` | QG-704/706/707 |

RUST-QG-017 неприменим, только если authorization действительно не выбрана; это не
PASS. `CHAT_ALLOW_ANONYMOUS=true` и доверие actor из Request DTO не закрывают gate.
Health route из фактического контракта; наличие строки `/health` без работающего
composed endpoint недостаточно.

## 2. Обязательные команды

```bash
{{fmt_command}}
{{clippy_command}}
{{build_command}}
{{test_command}}
```

Порядок и назначение:

- **fmt** — только формат; запускай `cargo fmt --all` для исправления, затем check.
- **clippy** — `--all-targets`, чтобы проверялись tests/examples, и `-D warnings`.
  Это не заменяет RUST-QG-004…018.
- **build** — компилирует targets с lockfile, но не доказывает выполненные tests.
- **test** — выполняет non-ignored unit/InMemory scenarios. Строка `ignored` в summary
  не является FAIL, но и не является PostgreSQL PASS.

Для библиотечного crate вне root workspace используй его `--manifest-path`; для
consumer workspace — `-p {package}`/`--workspace` по фактической структуре. Команда
должна соответствовать реально существующим targets.

## 3. Durable/concurrency evidence

Минимальный fault matrix:

1. Заблокированный Durable handler: completion и HTTP response pending, projection не
   запущена. После release append завершён, затем projection разрешена.
2. Durable error: последующие durable/projection handlers не вызваны; command получает
   ошибку, если correlation recovery не нашёл уже сохранённое событие.
3. Exact retry: тот же correlation/id/resulting version не создаёт вторую запись.
4. Два writers на real PostgreSQL с одинаковым acted-on version: один успешен, другой
   получает typed Concurrency; неуспешная транзакция не оставляет lock/row.
5. Projection error после durable commit не выдаётся за rollback; наблюдаемость и
   последующий Rebuild проверены отдельно.

InMemory unit fault tests доказывают dispatch semantics, но optimistic SQL/advisory
lock/rollback обязательно проверяются на PostgreSQL.

## 4. Projection/Rebuild evidence

Для каждой MV зафиксируй deep snapshot до/после:

```text
new → duplicate → stale → same-version conflict → newer
         → clean Rebuild → duplicate Rebuild
```

Сравнивай поля, JSON contents, audit timestamps и secondary state, а не counts.
Rebuild с маленьким batch size проходит >1 страницу. Ошибка projector останавливает
rebuild; partial result нельзя назвать successful. Базовый `PostgresRebuildService`
не reset-ит и не координирует live writes — это application-owned gate, не скрытое
свойство библиотеки.

`dtf-testing` содержит `verify_rebuild_equivalence` и
`verify_projection_idempotency`, но testing tooling пока не отмечен ready. Можно
использовать существующие future-based helpers как assertions, но обязательны реальные
store/projector calls и deep typed snapshots; сравнение двух констант не является PASS.

## 5. Serialization и derive review

- Все persisted VO зарегистрированы с стабильными alias; raw dictionary требует
  `with_at` для каждого разрешённого outer key.
- Envelope keys сохраняют exact case, payload/envelope fields — camelCase по контракту.
- `#[anemic_model(empty = "...")]` указывает на bool и возвращает пустую map только
  для provider-empty state; обычный candidate не empty.
- Duplicate `#[vo(key = "...")]` и потерянные поля проверяются review/behavior test;
  derive не заменяет эту проверку.
- `.NET Event Store` mapping теряет acted-on version/reason. Tests обязаны ожидать
  documented restored values, а не подгонять mapper под несуществующие columns.
- Не используй arbitrary type deserialization или untyped `HashMap<String, Value>` как
  доказательство typed roundtrip.

## 6. API/domain coverage evidence

Веди таблицу с exact Rust test names. Рекомендуемые имена читаемы как
`method_scenario_expected`; механически копировать `Method_When_Should` analyzer не
требуется. Для каждого command endpoint — happy и domain/transport negative; для каждого
query — happy/empty/not-found по контракту; health — фактический response.

Domain-only green run не доказывает durable path. Self-hosted Single с InMemory store
не доказывает PG. PG integration с прямым `project()` вместо bus не доказывает durable
ordering. В отчёте разделяй compile-only, unit, real-PG, live-transport и hosted CI.

## 7. Experimental profiles не наследуют Core PASS

Postgres Outbox adapter может иметь собственные зелёные PG tests, но это не PASS для
сгенерированного Cqrs host. Kafka per-partition fetch не доказывает consumer group;
Redis/Scylla/Mongo unit checks не доказывают live integration. Каждый профиль получает
свой RUST-QG-018 evidence и явный статус. SnapshotAfterN/StateOnly не реализованы —
их нельзя отметить PASS или предложить config-only workaround.
